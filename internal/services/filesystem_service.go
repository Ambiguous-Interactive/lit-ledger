// Package services implements the business logic layer for lit-ledger.
//
// filesystem_service.go exposes a sandboxed view of the host filesystem to the
// web UI's directory picker. Every path input is required to be absolute,
// canonicalized, and validated against an allowlist of roots; traversal and
// symlink-escape attacks are rejected before any stat/read operation.
package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/pathutil"
)

// FSEntry describes a single filesystem entry (file, directory, or symlink)
// returned by the filesystem browser API.
type FSEntry struct {
	Name          string   `json:"name"`
	Path          string   `json:"path"`
	IsDir         bool     `json:"isDir"`
	IsSymlink     bool     `json:"isSymlink"`
	SymlinkTarget string   `json:"symlinkTarget,omitempty"`
	Size          int64    `json:"size"`
	ModTime       string   `json:"modTime"`
	Readable      bool     `json:"readable"`
	Writable      bool     `json:"writable"`
	Hints         []string `json:"hints,omitempty"`
}

// BrowseResponse is the payload for a directory listing.
type BrowseResponse struct {
	Path      string    `json:"path"`
	Parent    string    `json:"parent"`
	Entries   []FSEntry `json:"entries"`
	RootLabel string    `json:"rootLabel,omitempty"`
	Truncated bool      `json:"truncated"`
}

// RootEntry describes a single allowlisted root directory.
type RootEntry struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

// MaxFSPathBytes caps the raw byte length of user-supplied paths to keep the
// validator's working set bounded.
const MaxFSPathBytes = 4096

// MaxFSEntriesPerDir caps the number of entries returned in a single directory
// listing. Callers see Truncated=true when the cap is hit.
const MaxFSEntriesPerDir = 5000

// RedactedSymlinkTarget is the sentinel returned for symlinks that point
// outside the allowlist. We deliberately do not expose the real target so
// the response does not reveal host-filesystem layout to the caller.
const RedactedSymlinkTarget = ""

// defaultMkdirMode is the mode applied to directories created via the API.
const defaultMkdirMode = 0o755

// hiddenOSFiles is a case-insensitive blocklist of OS detritus that is always
// filtered from directory listings regardless of showHidden.
var hiddenOSFiles = map[string]struct{}{
	".ds_store":    {},
	"thumbs.db":    {},
	"desktop.ini":  {},
	"$recycle.bin": {},
}

// CalibreValidator reports whether the given directory looks like a Calibre
// library. The filesystem service injects this rather than taking a dependency
// on the Calibre service package.
type CalibreValidator func(path string) error

// FSErrorKind classifies filesystem-level failures so HTTP handlers can map
// them to appropriate 4xx status codes without collapsing everything into 500.
type FSErrorKind int

const (
	// FSErrKindUnknown is the zero value.
	FSErrKindUnknown FSErrorKind = iota
	// FSErrKindPermission maps to 403 Forbidden.
	FSErrKindPermission
	// FSErrKindNoSpace maps to 507 Insufficient Storage (falls back to 400).
	FSErrKindNoSpace
	// FSErrKindReadOnly maps to 400 Bad Request (read-only filesystem).
	FSErrKindReadOnly
)

// FSError is a structured filesystem error that carries a classification hint
// for the HTTP layer. It is intentionally distinct from ValidationError so the
// handler can return 403/507 for permission/space failures.
type FSError struct {
	Kind    FSErrorKind
	Op      string
	Message string
	Err     error
}

// Error implements the error interface.
//
// Fallbacks intentionally avoid embedding e.Err.Error() because FSError is
// returned through handleError to unauthenticated HTTP clients, and raw
// syscall text (e.g. "open /etc/shadow: permission denied") would leak
// host-filesystem layout. Every construction site currently sets Message;
// the safe-default fallback below is defense-in-depth against a future
// caller that forgets.
func (e *FSError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return "filesystem operation failed"
}

// Unwrap allows errors.Is / errors.As traversal to the underlying cause.
func (e *FSError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// classifyFSError inspects err and returns an *FSError when the failure is a
// recognized permission/ENOSPC/EROFS class; otherwise it returns (nil, false).
func classifyFSError(op string, err error) (*FSError, bool) {
	if err == nil {
		return nil, false
	}
	if errors.Is(err, os.ErrPermission) {
		return &FSError{Kind: FSErrKindPermission, Op: op, Message: "permission denied", Err: err}, true
	}
	if errors.Is(err, syscall.ENOSPC) {
		return &FSError{Kind: FSErrKindNoSpace, Op: op, Message: "no space left on device", Err: err}, true
	}
	if errors.Is(err, syscall.EROFS) {
		return &FSError{Kind: FSErrKindReadOnly, Op: op, Message: "read-only filesystem", Err: err}, true
	}
	return nil, false
}

// FilesystemService answers filesystem browser API calls against a fixed
// allowlist of canonical root paths.
type FilesystemService struct {
	roots           []fsRoot
	calibreValidate CalibreValidator
}

type fsRoot struct {
	// original is what the caller configured (for human-readable labels).
	original string
	// canonical is the EvalSymlinks'd form used for prefix checks.
	canonical string
	label     string
}

// NewFilesystemService composes the allowlist from the supplied roots plus the
// process $HOME, the app's DATA_DIR, and platform-specific common roots. Roots
// that do not exist, are not directories, or cannot be canonicalized are
// pruned silently at startup.
//
// Ordering is deterministic and semantically meaningful:
//  1. $HOME (if resolvable)
//  2. $DATA_DIR (if distinct from $HOME)
//  3. configured FSBrowseRoots in the order provided
//  4. platform-common roots (/mnt, /media, /Volumes) in declaration order
//
// Duplicates (by canonical form) are removed, first-seen wins for label.
func NewFilesystemService(roots []string, dataDir string, calibreValidate CalibreValidator) *FilesystemService {
	ordered := make([]fsPendingRoot, 0, len(roots)+4)

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		ordered = append(ordered, fsPendingRoot{original: home, label: "$HOME"})
	}
	if dataDir != "" {
		ordered = append(ordered, fsPendingRoot{original: dataDir, label: "$DATA_DIR"})
	}
	for _, r := range roots {
		ordered = append(ordered, fsPendingRoot{original: r, label: ""})
	}
	for _, p := range platformCommonRoots() {
		ordered = append(ordered, fsPendingRoot{original: p, label: ""})
	}

	return newFilesystemServiceFromPending(ordered, calibreValidate)
}

// NewFilesystemServiceWithRoots composes the allowlist from ONLY the
// supplied roots — no implicit $HOME, $DATA_DIR, or platform-common
// roots. Use it for locked-down deployments and for tests that need a
// deterministic, isolated allowlist (t.TempDir() lives under $HOME on
// Windows, so the implicit $HOME root would otherwise make
// "outside-the-allowlist" negative tests pass spuriously).
func NewFilesystemServiceWithRoots(roots []string, calibreValidate CalibreValidator) *FilesystemService {
	ordered := make([]fsPendingRoot, 0, len(roots))
	for _, r := range roots {
		ordered = append(ordered, fsPendingRoot{original: r, label: ""})
	}
	return newFilesystemServiceFromPending(ordered, calibreValidate)
}

// fsPendingRoot is a configured-but-not-yet-canonicalized root: original is
// what the caller supplied (used for human-readable labels) and label is an
// optional override ("$HOME", "$DATA_DIR") shown instead of the canonical
// path.
type fsPendingRoot struct {
	original, label string
}

// newFilesystemServiceFromPending canonicalizes ordered (pruning entries that
// are empty, do not exist, are not directories, or cannot be canonicalized),
// removes duplicates by canonical form (first-seen wins for label), and
// returns the assembled service. Order is preserved.
func newFilesystemServiceFromPending(ordered []fsPendingRoot, calibreValidate CalibreValidator) *FilesystemService {
	canonical := make([]fsRoot, 0, len(ordered))
	seen := make(map[string]struct{}, len(ordered))
	for _, p := range ordered {
		if p.original == "" {
			continue
		}
		canon, ok := canonicalizeExistingDir(p.original)
		if !ok {
			continue
		}
		key := pathComparisonKey(canon)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		label := p.label
		if label == "" {
			label = canon
		}
		canonical = append(canonical, fsRoot{original: p.original, canonical: canon, label: label})
	}

	return &FilesystemService{roots: canonical, calibreValidate: calibreValidate}
}

// Roots returns the allowlisted root directories.
func (s *FilesystemService) Roots(_ context.Context) ([]RootEntry, error) {
	out := make([]RootEntry, 0, len(s.roots))
	for _, r := range s.roots {
		out = append(out, RootEntry{Path: r.canonical, Label: r.label})
	}
	return out, nil
}

// IsAllowed reports whether the supplied (already validated and canonicalized)
// path falls under at least one allowlisted root. It is safe to call with an
// arbitrary string; invalid inputs return false.
func (s *FilesystemService) IsAllowed(path string) bool {
	if err := validateUserPath(path); err != nil {
		return false
	}
	canon, ok := canonicalizePath(path)
	if !ok {
		return false
	}
	_, allowed := s.matchRoot(canon)
	return allowed
}

// Browse lists entries in the named directory. The path must be absolute,
// allowlisted, and refer to a directory. Hidden files are filtered unless
// showHidden is true; OS detritus is always filtered.
func (s *FilesystemService) Browse(ctx context.Context, path string, showHidden bool) (*BrowseResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateUserPath(path); err != nil {
		return nil, err
	}
	canon, ok := canonicalizePath(path)
	if !ok {
		return nil, &ValidationError{Field: "path", Message: "path does not exist or is not accessible"}
	}
	root, ok := s.matchRoot(canon)
	if !ok {
		return nil, &ValidationError{Field: "path", Message: "path is outside the allowed roots"}
	}

	info, err := os.Lstat(canon)
	if err != nil {
		if fsErr, ok := classifyFSError("stat", err); ok {
			return nil, fsErr
		}
		return nil, &ValidationError{Field: "path", Message: "path does not exist or is not accessible"}
	}
	if !info.IsDir() {
		return nil, &ValidationError{Field: "path", Message: "path is not a directory"}
	}

	// Use Open+Readdirnames with an explicit cap so a hostile directory
	// (/proc-like or attacker-planted) cannot exhaust memory before we
	// enforce MaxFSEntriesPerDir.
	//#nosec G304 -- canon is canonicalizePath-resolved and matched against the allowed FSBrowseRoots above; nothing outside the allowlist reaches this Open
	f, err := os.Open(canon)
	if err != nil {
		if fsErr, ok := classifyFSError("open", err); ok {
			return nil, fsErr
		}
		return nil, &ValidationError{Field: "path", Message: "path does not exist or is not accessible"}
	}
	names, readErr := f.Readdirnames(MaxFSEntriesPerDir + 1)
	closeErr := f.Close()
	// Readdirnames returns io.EOF when the caller asked for n>0 and the
	// directory ran out of entries before reaching n; that is not an error.
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		if fsErr, ok := classifyFSError("readdir", readErr); ok {
			return nil, fsErr
		}
		return nil, fmt.Errorf("reading directory %q: %w", canon, readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("closing directory %q: %w", canon, closeErr)
	}

	truncated := false
	if len(names) > MaxFSEntriesPerDir {
		names = names[:MaxFSEntriesPerDir]
		truncated = true
	}

	sort.Strings(names)

	listingIsSmall := len(names) <= ebookHintScanCap
	out := make([]FSEntry, 0, len(names))
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if _, skip := hiddenOSFiles[strings.ToLower(name)]; skip {
			continue
		}
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		entry, err := s.entryFor(ctx, filepath.Join(canon, name), listingIsSmall)
		if err != nil {
			continue
		}
		out = append(out, entry)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})

	parent := ""
	if canon != root.canonical {
		parent = filepath.Dir(canon)
	}

	return &BrowseResponse{
		Path:      canon,
		Parent:    parent,
		Entries:   out,
		RootLabel: root.label,
		Truncated: truncated,
	}, nil
}

// ebookHintScanCap bounds directory-hint side effects so hints never turn
// Browse into an O(n^2) syscall storm on large trees.
const ebookHintScanCap = 100

// Stat returns metadata for a single path.
func (s *FilesystemService) Stat(ctx context.Context, path string) (*FSEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateUserPath(path); err != nil {
		return nil, err
	}
	canon, ok := canonicalizePath(path)
	if !ok {
		return nil, &ValidationError{Field: "path", Message: "path does not exist or is not accessible"}
	}
	if _, ok := s.matchRoot(canon); !ok {
		return nil, &ValidationError{Field: "path", Message: "path is outside the allowed roots"}
	}

	entry, err := s.entryFor(ctx, canon, true)
	if err != nil {
		if fsErr, ok := classifyFSError("stat", err); ok {
			return nil, fsErr
		}
		return nil, &ValidationError{Field: "path", Message: "path does not exist or is not accessible"}
	}
	return &entry, nil
}

// Mkdir creates a subdirectory named `name` inside `parentPath`. Returns
// successfully if the directory already exists and is writable.
func (s *FilesystemService) Mkdir(ctx context.Context, parentPath, name string) (*FSEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateUserPath(parentPath); err != nil {
		return nil, err
	}
	if err := validateMkdirName(name); err != nil {
		return nil, err
	}

	canonParent, ok := canonicalizePath(parentPath)
	if !ok {
		return nil, &ValidationError{Field: "path", Message: "path does not exist or is not accessible"}
	}
	if _, ok := s.matchRoot(canonParent); !ok {
		return nil, &ValidationError{Field: "path", Message: "path is outside the allowed roots"}
	}

	parentInfo, err := os.Lstat(canonParent)
	if err != nil || !parentInfo.IsDir() {
		return nil, &ValidationError{Field: "path", Message: "parent path is not a directory"}
	}

	target := filepath.Join(canonParent, name)
	// Defense-in-depth: ensure we did not escape the canonical parent via a
	// trailing-slash or mixed-separator trick.
	if filepath.Dir(target) != canonParent {
		return nil, &ValidationError{Field: "name", Message: "is invalid"}
	}

	if err := os.Mkdir(target, defaultMkdirMode); err != nil {
		if errors.Is(err, os.ErrExist) {
			// Pre-existing target is handled by the stat+IsDir check below;
			// fall through to verify it is actually a directory.
		} else if fsErr, ok := classifyFSError("mkdir", err); ok {
			return nil, fsErr
		} else {
			return nil, fmt.Errorf("creating directory %q: %w", target, err)
		}
	}

	entry, err := s.entryFor(ctx, target, true)
	if err != nil {
		if fsErr, ok := classifyFSError("stat", err); ok {
			return nil, fsErr
		}
		return nil, &ValidationError{Field: "path", Message: "created directory is not accessible"}
	}
	if !entry.IsDir {
		return nil, &ValidationError{Field: "name", Message: "already exists as a non-directory"}
	}
	return &entry, nil
}

// entryFor builds an FSEntry for the given canonical path using Lstat so we
// never follow symlinks implicitly. When listingIsSmall is false, expensive
// directory-hint I/O is skipped on child directories to keep Browse O(n).
func (s *FilesystemService) entryFor(ctx context.Context, path string, listingIsSmall bool) (FSEntry, error) {
	if err := ctx.Err(); err != nil {
		return FSEntry{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return FSEntry{}, err
	}

	entry := FSEntry{
		Name:    filepath.Base(path),
		Path:    path,
		IsDir:   info.IsDir(),
		Size:    info.Size(),
		ModTime: info.ModTime().UTC().Format(time.RFC3339),
	}

	if info.Mode()&os.ModeSymlink != 0 {
		entry.IsSymlink = true
		// Resolve the symlink target and check allowlist membership. If the
		// target escapes (or cannot be resolved), mark unreadable AND redact
		// the raw target string so we do not leak host-filesystem layout.
		canonTarget, ok := canonicalizePath(path)
		if !ok {
			entry.Readable = false
			entry.Writable = false
			entry.SymlinkTarget = RedactedSymlinkTarget
			return entry, nil
		}
		if _, allowed := s.matchRoot(canonTarget); !allowed {
			entry.Readable = false
			entry.Writable = false
			entry.SymlinkTarget = RedactedSymlinkTarget
			return entry, nil
		}
		// Target is inside the allowlist; it is safe to surface the raw link
		// value so the UI can show "-> /allowed/path".
		if target, err := os.Readlink(path); err == nil {
			entry.SymlinkTarget = target
		}
		if ti, err := os.Stat(canonTarget); err == nil {
			entry.IsDir = ti.IsDir()
			entry.Size = ti.Size()
			entry.ModTime = ti.ModTime().UTC().Format(time.RFC3339)
			path = canonTarget
			info = ti
		} else {
			entry.Readable = false
			entry.Writable = false
			return entry, nil
		}
	}

	entry.Readable = isReadable(path)
	entry.Writable = isWritable(path)

	if info.IsDir() && listingIsSmall {
		entry.Hints = s.directoryHints(ctx, path)
	}

	return entry, nil
}

// directoryHints derives per-directory hints. To keep Browse bounded, we only
// check the cheap `metadata.db` signature (covering the Calibre case) and
// bail if the probe target is a symlink — Lstat is used to avoid leaking
// existence of arbitrary filesystem paths via symlink-target probes.
func (s *FilesystemService) directoryHints(ctx context.Context, dir string) []string {
	if err := ctx.Err(); err != nil {
		return nil
	}

	// Cheap, high-signal Calibre detection without a full ReadDir scan.
	metadataPath := filepath.Join(dir, "metadata.db")
	info, err := os.Lstat(metadataPath)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil
	}

	if s.calibreValidate != nil {
		if err := s.calibreValidate(dir); err != nil {
			return nil
		}
	}

	return []string{"calibre_library"}
}

// matchRoot returns the root that contains canon, if any. canon must already
// be canonical.
func (s *FilesystemService) matchRoot(canon string) (fsRoot, bool) {
	for _, r := range s.roots {
		if hasPathPrefix(canon, r.canonical) {
			return r, true
		}
	}
	return fsRoot{}, false
}

// pathComparisonKey returns a normalized key for path-equality and
// containment checks. Windows paths are case-insensitive.
func pathComparisonKey(path string) string {
	return pathutil.NormalizeKey(path)
}

// hasPathPrefix reports whether child is the same directory as root or is a
// descendant of root. Inputs are treated as canonical absolute paths.
func hasPathPrefix(child, root string) bool {
	return pathutil.HasPathPrefix(child, root)
}

// validateUserPath rejects empty, non-absolute, non-UTF8, overlong, or
// traversal-bearing paths before any filesystem call. This runs before
// canonicalization because EvalSymlinks will itself follow symlinks and we
// want the cheap rejections first.
func validateUserPath(path string) error {
	if path == "" {
		return &ValidationError{Field: "path", Message: "must not be empty"}
	}
	if strings.TrimSpace(path) != path {
		return &ValidationError{Field: "path", Message: "must not have leading or trailing whitespace"}
	}
	if len(path) > MaxFSPathBytes {
		return &ValidationError{Field: "path", Message: "is too long"}
	}
	if !utf8.ValidString(path) {
		return &ValidationError{Field: "path", Message: "must be valid UTF-8"}
	}
	for _, r := range path {
		if r == 0x00 {
			return &ValidationError{Field: "path", Message: "must not contain null bytes"}
		}
		if r < 0x20 && r != '/' {
			return &ValidationError{Field: "path", Message: "must not contain control characters"}
		}
	}
	if !filepath.IsAbs(path) {
		return &ValidationError{Field: "path", Message: "must be an absolute path"}
	}
	cleaned := filepath.Clean(path)
	for _, seg := range strings.Split(cleaned, string(filepath.Separator)) {
		if seg == ".." {
			return &ValidationError{Field: "path", Message: "must not contain parent-directory references"}
		}
	}
	return nil
}

// validateMkdirName enforces the safe-name rules for POST /api/fs/mkdir.
func validateMkdirName(name string) error {
	if name == "" {
		return &ValidationError{Field: "name", Message: "must not be empty"}
	}
	if strings.TrimSpace(name) == "" {
		return &ValidationError{Field: "name", Message: "must not be empty"}
	}
	if len(name) > 255 {
		return &ValidationError{Field: "name", Message: "is too long"}
	}
	if !utf8.ValidString(name) {
		return &ValidationError{Field: "name", Message: "must be valid UTF-8"}
	}
	if strings.ContainsRune(name, 0x00) {
		return &ValidationError{Field: "name", Message: "must not contain null bytes"}
	}
	if strings.ContainsAny(name, "/\\") {
		return &ValidationError{Field: "name", Message: "must not contain path separators"}
	}
	if name == "." || name == ".." || strings.Contains(name, "..") {
		return &ValidationError{Field: "name", Message: "must not be '.' or '..'"}
	}
	for _, r := range name {
		if r < 0x20 {
			return &ValidationError{Field: "name", Message: "must not contain control characters"}
		}
	}
	return nil
}

// canonicalizePath resolves symlinks and returns the canonical absolute path.
// Returns ok=false if the path cannot be resolved (including because a
// symlink chain is broken).
func canonicalizePath(path string) (string, bool) {
	cleaned := filepath.Clean(path)
	resolved, err := filepath.EvalSymlinks(cleaned)
	if err != nil {
		return "", false
	}
	abs, err := filepath.Abs(resolved)
	if err != nil {
		return "", false
	}
	return abs, true
}

// canonicalizeExistingDir checks that path exists, is a directory, and returns
// its canonical form.
func canonicalizeExistingDir(path string) (string, bool) {
	canon, ok := canonicalizePath(path)
	if !ok {
		return "", false
	}
	info, err := os.Stat(canon)
	if err != nil {
		return "", false
	}
	if !info.IsDir() {
		return "", false
	}
	return canon, true
}

// platformCommonRoots returns GOOS-specific default roots that exist on disk.
func platformCommonRoots() []string {
	switch runtime.GOOS {
	case "linux":
		return existingDirs("/mnt", "/media")
	case "darwin":
		return existingDirs("/Volumes")
	default:
		return nil
	}
}

func existingDirs(paths ...string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			continue
		}
		out = append(out, p)
	}
	return out
}

// isReadable / isWritable are best-effort access probes used to populate
// FSEntry.{Readable,Writable}. The platform-specific implementations live
// in:
//   - filesystem_access_unix.go    (unix.Access R_OK/W_OK)
//   - filesystem_access_windows.go (os.Open + owner-write mode bit)
//   - filesystem_access_other.go   (!unix && !windows: conservative false)
//
// The split exists because the Unix implementation calls unix.Access,
// which does not exist on Windows, and neither of those primitives is
// meaningful on plan9/js/wasm. Neither implementation accounts for ACLs;
// callers must treat the return value as a UI hint, not a security
// guarantee.
