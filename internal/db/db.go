// Package db provides SQLite connection management with separate reader and writer pools.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	// Centralize pgx (Postgres) driver registration in internal/db. The
	// pgx/v5/stdlib package's init() registers driver name "pgx" with
	// database/sql; we never call any pgx-specific API here, so the import
	// is blank. Pinning registration to this file lets the contract test
	// guarantee that no other package can accidentally pull in a different
	// driver build.
	_ "github.com/jackc/pgx/v5/stdlib"

	// Centralize SQLite driver registration in internal/db. Named (non-blank)
	// because we expose a typed-error helper (sqliteErrorCode) that reads
	// *sqlite.Error.Code(); a blank import would register the driver but
	// leave the Error type unreachable.
	sqlite "modernc.org/sqlite"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// sqliteConstraintUniqueCode is the SQLite extended result code for a UNIQUE
// constraint violation (SQLITE_CONSTRAINT_UNIQUE = SQLITE_CONSTRAINT | (8<<8)).
// The primary SQLITE_CONSTRAINT code (19) is deliberately omitted: it also
// covers FOREIGN KEY / CHECK / NOT NULL violations, so matching it in
// IsUniqueConstraintErr would misclassify non-UNIQUE errors as duplicates.
const sqliteConstraintUniqueCode = 2067

// sqliteErrorCode returns the SQLite result code carried by err and true if
// err (or any error in its wrap chain) is a *sqlite.Error. Centralized here
// because internal/db/db.go is the only file allowed to import
// modernc.org/sqlite (see TestSQLiteDriverRegistrationCentralized); callers
// that need a typed constraint-violation check use the exported helpers in
// errors.go which build on this primitive.
func sqliteErrorCode(err error) (int, bool) {
	if err == nil {
		return 0, false
	}
	var sErr *sqlite.Error
	if errors.As(err, &sErr) {
		return sErr.Code(), true
	}
	return 0, false
}

const driverName = "sqlite"
const ownerOnlyDirPerm = 0o700

// DriverName returns the SQLite driver name used in this repository.
func DriverName() string {
	return driverName
}

// BuildFileURI is the exported wrapper around buildFileURI for callers in
// sibling packages (internal/calibre, internal/backup, ...) that construct
// their own SQLite DSNs. Joining pragma parameters in a single rawQuery
// keeps encoding responsibility inside this package, which is the only
// home of the `file:` URI / Windows-path / percent-encoding rules.
//
// params are the pragma and mode query-string fragments the caller wants
// appended after the `?`. Each fragment is passed verbatim; callers are
// responsible for URL-encoding any values that need it (the pragma
// fragments shipped with modernc.org/sqlite do not). Empty fragments are
// filtered out so BuildFileURI(path) with no params still emits a
// well-formed URI.
func BuildFileURI(dbPath string, params ...string) string {
	filtered := make([]string, 0, len(params))
	for _, p := range params {
		if p != "" {
			filtered = append(filtered, p)
		}
	}
	return buildFileURI(dbPath, strings.Join(filtered, "&"))
}

// buildFileURI constructs a `file:` URI that modernc.org/sqlite accepts on
// both Unix and Windows. Windows paths (C:\...) are normalized to forward
// slashes and prefixed with a leading slash so SQLite's URI parser sees
// them in the canonical file:///C:/... form.
//
// Relative paths are resolved to absolute via filepath.Abs because Go's
// url.URL serializes `file://relative/path` with the first segment as
// the host, which modernc.org/sqlite rejects with an out-of-memory error.
// If filepath.Abs fails (e.g. the working directory is unreadable), we
// fall back to prefixing a leading slash so the URI is at least
// well-formed rather than malformed; the subsequent sql.Open/Ping will
// surface any real path issue with a clearer error.
//
// We intentionally do NOT use url.URL{OmitHost: true}: without OmitHost
// the encoder emits `file://` followed by the (slash-prefixed) path,
// producing the canonical `file:///path` triple-slash form that both
// modernc's URI parser and RFC 8089 accept.
//
// Backslash -> forward-slash conversion is done unconditionally rather
// than via filepath.ToSlash because filepath.ToSlash is a no-op on
// non-Windows platforms, and we need this helper to produce correct
// Windows URIs even when unit tests run on a Linux CI.
//
// `file:`-scheme inputs are passed through verbatim. If a caller already
// has a `file:///path` or `file::memory:` URI, we preserve the scheme and
// the caller-supplied URI components and merge rawQuery on top of any
// existing query string so the pragma parameters still take effect. This
// avoids the footgun where `filepath.Abs("file:/foo")` produces garbage
// like `<cwd>/file:/foo`.
//
// Windows drive-relative paths (e.g. `C:foo` -- a drive letter with no
// separator before the rest of the path) are NOT absolute and must be
// resolved via filepath.Abs. Only `C:/foo` or `C:\foo` are true absolute
// Windows paths. On non-Windows hosts filepath.Abs treats a literal
// `C:foo` as relative, which is the correct behavior.
func buildFileURI(dbPath, rawQuery string) string {
	// file:-prefixed input pass-through. url.Parse handles both
	// file:///absolute/path and the non-hierarchical file::memory: shape.
	// We honor whatever scheme/host/path the caller supplied and merge
	// rawQuery on top of any existing query string.
	if hasFileScheme(dbPath) {
		if parsed, err := url.Parse(dbPath); err == nil && parsed.Scheme != "" {
			return mergeFileURIQuery(parsed, rawQuery)
		}
	}

	path := strings.ReplaceAll(dbPath, `\`, `/`)
	isWindowsDrive := isWindowsAbsoluteDrivePath(path)
	isDriveRelative := isWindowsDriveRelativePath(path)
	if (!strings.HasPrefix(path, "/") && !isWindowsDrive) || isDriveRelative {
		if abs, err := filepath.Abs(dbPath); err == nil {
			path = strings.ReplaceAll(abs, `\`, `/`)
			isWindowsDrive = isWindowsAbsoluteDrivePath(path)
		}
	}
	// Ensure Windows drive-letter paths start with a slash so the URI
	// form is file:///C:/... instead of file://C:/... (where url.URL
	// would otherwise treat C: as the host).
	if isWindowsDrive && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	// Guard against any remaining non-absolute path: prefix with /.
	// This keeps the URI well-formed; the subsequent Open/Ping will
	// surface path errors rather than malformed-URI errors.
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := &url.URL{
		Scheme:   "file",
		Path:     path,
		RawQuery: rawQuery,
	}
	return u.String()
}

// hasFileScheme reports whether dbPath begins with a case-insensitive
// `file:` scheme prefix. Used to short-circuit buildFileURI so a caller
// that already has a URI does not get its path mangled by filepath.Abs.
func hasFileScheme(dbPath string) bool {
	if len(dbPath) < len("file:") {
		return false
	}
	return strings.EqualFold(dbPath[:5], "file:")
}

// mergeFileURIQuery returns the serialized form of parsed with extra merged
// onto the existing RawQuery. Parameters in extra are appended -- later
// values of a duplicated key are interpreted by the SQLite driver in
// right-most-wins order, which is the convention we want for pragma
// overrides supplied by buildDSN.
func mergeFileURIQuery(parsed *url.URL, extra string) string {
	if extra == "" {
		return parsed.String()
	}
	if parsed.RawQuery == "" {
		parsed.RawQuery = extra
	} else {
		parsed.RawQuery = parsed.RawQuery + "&" + extra
	}
	return parsed.String()
}

// ResolveLocalDBPath returns a plain filesystem path for dbPath suitable for
// os.Stat. Plain paths pass through unchanged; `file:` URIs are parsed and
// their path component extracted (percent-decoded). In-memory URIs
// (`file::memory:`) and non-local file URIs (e.g. `file://host/path` where
// host is neither empty nor `localhost`) return an error.
//
// This is the exported companion of resolveLocalDBPath for sibling packages
// (internal/calibre, internal/backup, ...) that pair BuildFileURI with an
// up-front os.Stat guard.
func ResolveLocalDBPath(dbPath string) (string, error) {
	return resolveLocalDBPath(dbPath)
}

// StatLocalDBPath validates that dbPath points at an existing regular file
// and returns the normalized local filesystem path.
//
// The returned local path may differ from the input when dbPath is a `file:`
// URI: callers forward the resolved local path (not the original URI) to
// BuildFileURI, which re-encodes it as a canonical `file:///...` URI. A
// caller that passes a file:// URI therefore observes the round trip:
// user URI -> local path (via resolveLocalDBPath) -> canonical file URI (via
// BuildFileURI). Using the normalized local path consistently for both the
// stat check and the DSN build keeps a single source of truth for what is
// being opened.
//
// Returns a clear error for ENOENT, non-regular files (directories,
// devices, sockets), and unsupported URI forms so the caller never hands a
// bad path to modernc.org/sqlite (which would silently create an empty
// 0-byte file). The os.FileInfo is intentionally not returned -- no
// production caller needs it, so the signature is kept minimal.
func StatLocalDBPath(dbPath string) (string, error) {
	return statLocalDBPath(dbPath)
}

// resolveLocalDBPath converts dbPath into a plain filesystem path. A plain
// path passes through verbatim; a `file:` URI is parsed via net/url.Parse and
// its Path component returned (url.URL.Path is already percent-decoded).
// Returns an error for opaque URIs (file:<opaque> -- e.g. file::memory:,
// file:mydb), SHM / in-memory DSN query forms (file:?mode=memory), non-local
// hosts, and empty-path URIs.
//
// Windows drive-letter handling is OS-dependent: on Windows, a URI of the
// form file:///C:/foo parses to an internal path of /C:/foo; resolveLocalDBPath
// strips the single leading slash so callers see the conventional C:/foo
// Windows form. On non-Windows hosts the strip is NOT applied -- a path like
// /a:/foo is a legal POSIX filename (colon is not a separator), so we return
// it verbatim rather than mangling it into a:/foo. Callers handing a
// `file:///C:/...` URI on a Unix CI do not get the drive-letter convention
// because that shape has no meaning on POSIX; the caller must be running on
// Windows for the strip to be correct.
func resolveLocalDBPath(dbPath string) (string, error) {
	if !hasFileScheme(dbPath) {
		return dbPath, nil
	}

	parsed, err := url.Parse(dbPath)
	if err != nil {
		return "", fmt.Errorf("parsing file URI %q: %w", dbPath, err)
	}
	// file::memory: / file:mydb -- opaque form (no `//` authority) has no
	// filesystem path we can stat.
	if parsed.Opaque != "" {
		return "", fmt.Errorf("in-memory SQLite URIs have no filesystem path: %q", dbPath)
	}
	if parsed.Host != "" && !strings.EqualFold(parsed.Host, "localhost") {
		return "", fmt.Errorf("non-local file URI not supported: %q", dbPath)
	}
	// `file:?mode=memory` parses with Opaque="", Path="", and a RawQuery.
	// The SQLite driver would interpret this as an in-memory / SHM DSN,
	// which has no local file to stat. Reject explicitly rather than
	// letting it fall into the empty-path branch, so the error message
	// names the real problem.
	if parsed.Path == "" && parsed.RawQuery != "" {
		return "", fmt.Errorf("SQLite SHM/memory DSN query parameters are not supported for stat-guarded opens: %q", dbPath)
	}
	local := parsed.Path
	if local == "" {
		return "", fmt.Errorf("file URI has empty path: %q", dbPath)
	}
	// file:///C:/foo -> the URL parser leaves us with `/C:/foo`; strip the
	// single leading slash so the result is a conventional Windows path.
	// This is gated on runtime.GOOS == "windows" because `/a:/foo` is a
	// legal POSIX filename (colon is not a path separator on Unix), and
	// mangling it into `a:/foo` would silently break a real caller.
	//
	// The shape check -- 3-byte bare drive `/X:` OR 4+ bytes with `/X:/` --
	// mirrors the Windows drive-letter + separator convention exactly.
	if runtime.GOOS == "windows" && isURIWindowsDriveLetterPath(local) {
		local = local[1:]
	}
	return local, nil
}

// isURIWindowsDriveLetterPath reports whether local has the shape a URL
// parser leaves for a Windows drive-letter `file:` URI: either `/X:` (bare
// drive root) or `/X:/...` (drive-letter rooted path). X must be an ASCII
// letter. This is the precise shape the strip in resolveLocalDBPath is
// meant to handle; anything else (e.g. `/a:` followed by non-slash, or a
// colon deeper in the path) is treated as a legal POSIX path component on
// non-Windows hosts.
func isURIWindowsDriveLetterPath(local string) bool {
	if len(local) < 3 || local[0] != '/' || local[2] != ':' {
		return false
	}
	c := local[1]
	if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) {
		return false
	}
	// Accept both `/X:` (bare drive, len==3) and `/X:/...` (drive root path).
	if len(local) == 3 {
		return true
	}
	return local[3] == '/'
}

// statLocalDBPath is the unexported workhorse behind StatLocalDBPath. It is
// used directly within the db package (e.g. OpenReadOnly) to avoid the
// exported-name indirection.
//
// Error messages always name the ORIGINAL caller-supplied dbPath, not the
// resolved local path, so operators can grep logs for the value they
// configured (e.g. `file:///tmp/app.db`) rather than the post-resolve form
// (`/tmp/app.db`). The stat itself is performed on the resolved local
// path.
func statLocalDBPath(dbPath string) (string, error) {
	local, err := resolveLocalDBPath(dbPath)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(local)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("db %q does not exist: %w", dbPath, err)
		}
		return "", fmt.Errorf("stat %q: %w", dbPath, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("db %q is not a regular file (mode=%s)", dbPath, info.Mode())
	}
	return local, nil
}

// isWindowsAbsoluteDrivePath reports whether path (with forward slashes)
// starts with a drive-letter-rooted absolute Windows path like `C:/foo`.
// A bare `C:` (len==2) is treated as absolute because it denotes the root
// of the drive; a drive-relative path like `C:foo` is NOT.
func isWindowsAbsoluteDrivePath(path string) bool {
	if len(path) < 2 || path[1] != ':' {
		return false
	}
	if len(path) == 2 {
		return true
	}
	return path[2] == '/'
}

// isWindowsDriveRelativePath reports whether path (with forward slashes)
// is a drive-relative Windows path like `C:foo` -- a drive letter followed
// by a non-separator character. These are NOT absolute and must flow
// through filepath.Abs.
func isWindowsDriveRelativePath(path string) bool {
	if len(path) < 3 || path[1] != ':' {
		return false
	}
	return path[2] != '/'
}

func buildDSN(dbPath string, queryOnly bool) string {
	params := []string{
		"_pragma=journal_mode(WAL)",
		"_pragma=synchronous(NORMAL)",
		"_pragma=busy_timeout(5000)",
		"_pragma=cache_size(-32768)",
		"_pragma=foreign_keys(ON)",
		"_pragma=temp_store(MEMORY)",
		"_pragma=mmap_size(268435456)",
	}
	if queryOnly {
		params = append(params, "_pragma=query_only(ON)")
	} else {
		// Keep write transactions in IMMEDIATE mode to reduce lock-upgrade races.
		params = append(params, "_txlock=immediate")
	}

	return buildFileURI(dbPath, strings.Join(params, "&"))
}

// DB holds separate connection pools for reading and writing, tagged with
// the dialect under which they were opened.
type DB struct {
	writer              *sql.DB
	reader              *sql.DB
	logger              *slog.Logger
	dialect             dialect.Dialect
	calibreFileMatching calibreFileMatching
}

// Dialect returns the dialect this DB was opened with. The return value is
// guaranteed non-nil for DB instances returned by NewDB or NewDBWithDialect.
// A zero-value *db.DB (uncommon -- direct struct construction is not part of
// the public API) returns nil.
func (db *DB) Dialect() dialect.Dialect {
	return db.dialect
}

// SetLogger overrides the default no-op logger. Pass nil to leave the
// existing logger in place.
func (db *DB) SetLogger(logger *slog.Logger) {
	if logger != nil {
		db.logger = logger
	}
}

// NewDB opens a SQLite database at dbPath with a single-connection writer pool
// and a reader pool sized to the given number of readers. The returned DB is
// tagged with dialect.NewSQLite(). This is a thin wrapper around
// NewDBWithDialect preserved for existing callers.
func NewDB(dbPath string, readers int) (*DB, error) {
	return NewDBWithDialect(dialect.NewSQLite(), dbPath, readers)
}

// postgresWriterPoolSize is the conservative writer-pool size used when
// opening a Postgres database via NewDBWithDialect. Postgres has no
// equivalent of SQLite's single-writer constraint; a small bounded pool
// keeps per-process connection load predictable. Operators that need more
// concurrency can switch to a future caller-supplied pool sizer.
const postgresWriterPoolSize = 8

// postgresOpenTimeout bounds the writer-and-reader PingContext probe used
// during NewDBWithDialect(postgres, ...). Five seconds is the upper end of
// what an operator should wait at process startup before the open fails
// loudly: slow-network tolerance buys very little beyond this point, while
// an unresponsive server should not be allowed to wedge initialization.
const postgresOpenTimeout = 5 * time.Second

// NewDBWithDialect opens a database under d. SQLite dialects route through
// the existing SQLite-shaped DSN builder (buildDSN), the parent-directory
// guard, and the single-writer/multi-reader pool layout. Postgres dialects
// open writer and reader pools against the caller-supplied dsn directly --
// dsn must be a complete Postgres URL or keyword/value string the pgx
// driver understands; this function does NOT compose a DSN.
//
// For Postgres the writer pool is sized to postgresWriterPoolSize and the
// reader pool to readers. Both pools are PingContext-checked before return.
// No Postgres-specific pragma analog is applied; future work can layer one
// on without changing this signature.
//
// Any dialect other than the two listed returns a typed error.
func NewDBWithDialect(d dialect.Dialect, dsn string, readers int) (*DB, error) {
	if d == nil {
		return nil, errors.New("NewDBWithDialect: dialect is nil")
	}
	switch d.Name() {
	case dialect.NameSQLite:
		return openSQLite(d, dsn, readers)
	case dialect.NamePostgres:
		return openPostgres(d, dsn, readers)
	default:
		return nil, fmt.Errorf("NewDBWithDialect: unsupported dialect %q", d.Name())
	}
}

// openSQLite preserves bit-for-bit the behavior of the previous NewDB:
// parent-directory creation, two URI-form DSNs with the writer and reader
// pragma sets, a single-connection writer pool, a reader pool of size
// readers, and a Ping on each pool before returning.
func openSQLite(d dialect.Dialect, dbPath string, readers int) (*DB, error) {
	// Ensure database paths are usable even when callers bypass config.Load().
	//#nosec G703 -- dbPath is operator/project configuration and this parent-dir creation is the local SQLite setup guard before opening the database
	if err := os.MkdirAll(filepath.Dir(dbPath), ownerOnlyDirPerm); err != nil {
		return nil, fmt.Errorf("creating database parent directory for %q with mode %04o: %w", dbPath, ownerOnlyDirPerm, err)
	}

	writeDSN := buildDSN(dbPath, false)
	writer, err := sql.Open(driverName, writeDSN)
	if err != nil {
		return nil, fmt.Errorf("opening writer db: %w", err)
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)

	if err := writer.Ping(); err != nil {
		closeErr := writer.Close()
		return nil, fmt.Errorf("pinging writer db: %w", errors.Join(err, closeErr))
	}

	readDSN := buildDSN(dbPath, true)
	reader, err := sql.Open(driverName, readDSN)
	if err != nil {
		closeErr := writer.Close()
		return nil, fmt.Errorf("opening reader db: %w", errors.Join(err, closeErr))
	}
	reader.SetMaxOpenConns(readers)
	reader.SetMaxIdleConns(readers)

	if err := reader.Ping(); err != nil {
		closeErr := errors.Join(writer.Close(), reader.Close())
		return nil, fmt.Errorf("pinging reader db: %w", errors.Join(err, closeErr))
	}

	return &DB{
		writer:  writer,
		reader:  reader,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		dialect: d,
	}, nil
}

// openPostgres opens two pgx pools against dsn. Unlike the SQLite path,
// the DSN is supplied by the caller (Postgres connection strings are
// site-specific and do not have a single canonical builder here). A
// bounded PingContext (postgresOpenTimeout) keeps an unresponsive server
// from wedging initialization. Both writer and reader probes share the
// same deadline so a slow writer ping does not amplify total wait.
func openPostgres(d dialect.Dialect, dsn string, readers int) (*DB, error) {
	ctx, cancel := context.WithTimeout(context.Background(), postgresOpenTimeout)
	defer cancel()

	writer, err := sql.Open(d.DriverName(), dsn)
	if err != nil {
		return nil, fmt.Errorf("opening writer db: %w", err)
	}
	writer.SetMaxOpenConns(postgresWriterPoolSize)
	writer.SetMaxIdleConns(postgresWriterPoolSize)

	if err := writer.PingContext(ctx); err != nil {
		closeErr := writer.Close()
		return nil, fmt.Errorf("pinging writer db: %w", errors.Join(err, closeErr))
	}

	reader, err := sql.Open(d.DriverName(), dsn)
	if err != nil {
		closeErr := writer.Close()
		return nil, fmt.Errorf("opening reader db: %w", errors.Join(err, closeErr))
	}
	reader.SetMaxOpenConns(readers)
	reader.SetMaxIdleConns(readers)

	if err := reader.PingContext(ctx); err != nil {
		closeErr := errors.Join(writer.Close(), reader.Close())
		return nil, fmt.Errorf("pinging reader db: %w", errors.Join(err, closeErr))
	}

	return &DB{
		writer:  writer,
		reader:  reader,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		dialect: d,
	}, nil
}

// Writer returns the single-connection writer pool.
func (db *DB) Writer() *sql.DB {
	return db.writer
}

// Reader returns the multi-connection reader pool.
func (db *DB) Reader() *sql.DB {
	return db.reader
}

// readinessProbeTimeout bounds the readiness probe so a wedged database
// turns into a fast 503 verdict instead of a hung healthcheck.
const readinessProbeTimeout = 3 * time.Second

// PingReadiness reports whether the database answers a trivial read within
// the readiness probe timeout. It runs on the reader pool (SQLite WAL
// readers proceed while a long writer such as a backup holds the write
// lock) so the probe never queues behind durable writes. The server's
// GET /api/health wires this as its dependency check.
func (db *DB) PingReadiness(ctx context.Context) error {
	pingCtx, cancel := context.WithTimeout(ctx, readinessProbeTimeout)
	defer cancel()
	var one int
	if err := db.reader.QueryRowContext(pingCtx, "SELECT 1").Scan(&one); err != nil {
		return fmt.Errorf("readiness probe: %w", err)
	}
	if one != 1 {
		return fmt.Errorf("readiness probe: expected 1, got %d", one)
	}
	return nil
}

// Close closes the writer and reader connection pools. When the dialect is
// SQLite it first runs `PRAGMA optimize` against the writer so the database
// can defragment/analyse on shutdown. The pragma is gated on dialect because
// `PRAGMA` is SQLite-specific syntax; on Postgres the statement would parse
// as an error and produce a spurious warning every shutdown. The nil-dialect
// guard exists ONLY to keep the dispatch safe for direct struct construction
// (e.g. in-package tests); production callers must supply non-nil writer/
// reader handles or Close will nil-deref. If Postgres ever needs shutdown
// maintenance, add a Dialect.Shutdown method rather than further special-
// casing Close.
func (db *DB) Close() error {
	if db.dialect != nil && db.dialect.Name() == dialect.NameSQLite {
		db.logger.Debug("db: running PRAGMA optimize on shutdown")
		if _, err := db.writer.Exec("PRAGMA optimize"); err != nil {
			db.logger.Warn("db: PRAGMA optimize failed", slog.Any("err", err))
		}
	}
	return errors.Join(db.writer.Close(), db.reader.Close())
}

// OpenReadOnly opens a SQLite database at dbPath in strict read-only mode. No
// migrations are run and no writer pool is created. This is intentionally
// minimal: callers use it to peek at persisted configuration (for example the
// data_directory_override row in app_config) BEFORE the authoritative DB is
// opened for the rest of process lifetime.
//
// The DSN uses mode=ro for read-only file access and the query_only pragma as
// a defensive SQL-level guard. WAL journaling is NOT disabled because a WAL
// database opened read-only still needs its -wal/-shm sidecar files to see
// committed data.
//
// Internal stat-guard: modernc.org/sqlite silently creates an empty file
// even when opened with mode=ro, which would mask a missing-file bug and
// leave an empty database lying around on disk. OpenReadOnly os.Stats the
// path up front and returns a clear error for ENOENT or non-regular
// entries (directories, sockets, devices) BEFORE touching the driver.
// Callers therefore do not need to os.Stat first. PingContext is still
// called after Open to surface any remaining corruption or permission
// error with a clearer message than a silent no-op.
func OpenReadOnly(ctx context.Context, dbPath string) (*sql.DB, error) {
	local, err := statLocalDBPath(dbPath)
	if err != nil {
		return nil, fmt.Errorf("read-only %w", err)
	}

	// file: URI form is required for mode=ro to take effect in modernc's
	// driver. Combine with query_only pragma so the handle is defensively
	// read-only even if the caller tries to issue a writing statement. Do
	// NOT force journal_mode=OFF here: a WAL database opened read-only still
	// needs access to the WAL file to see committed data, and modernc will
	// refuse with a disk I/O error otherwise.
	//
	// We route through the EXPORTED BuildFileURI (rather than the unexported
	// buildFileURI) so the stat-before-open contract test (which matches
	// BuildFileURI call sites by name in the AST) can verify this function
	// is subject to the rule. This is not just a documentation preference:
	// the contract's function-level exemption map relies on the exported
	// name being visible in the AST to catch a regression here.
	dsn := BuildFileURI(local,
		"mode=ro",
		"_pragma=query_only(ON)",
		"_pragma=busy_timeout(5000)",
	)

	conn, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("opening read-only db at %q: %w", dbPath, err)
	}
	// Single connection is sufficient for the minimal pre-override peek and
	// avoids holding extra handles open.
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)

	if err := conn.PingContext(ctx); err != nil {
		closeErr := conn.Close()
		return nil, fmt.Errorf("pinging read-only db at %q: %w", dbPath, errors.Join(err, closeErr))
	}

	return conn, nil
}
