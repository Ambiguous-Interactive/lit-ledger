package calibre

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// MapBook converts a CalibreBook into a domain Book. CreatedAt and UpdatedAt
// are set to the current time because they represent when the record was
// imported into lit-ledger, not Calibre's own timestamps.
//
// Field-coverage contract (enforced by TestMapBookFieldCoverage): every
// field on models.Book is either populated here from the CalibreBook input
// OR explicitly documented as "Calibre does not surface this" below. Adding
// a new field to models.Book therefore forces a deliberate decision about
// how Calibre ingest should populate it.
//
// Fields NOT populated here (and why):
//   - Subtitle:       Calibre has no subtitle column. Always empty for Calibre.
//   - Summary:        Calibre's `comments` table stores a single long-form
//     description; it has no short-summary counterpart. We
//     route `comments.text` into Description and leave
//     Summary empty rather than duplicate the long blob.
//   - PageCount:      Calibre stores page counts only in user-configured
//     custom columns (`custom_column_N`), not in the core
//     schema. Surfacing those is deferred to a Wave-N
//     follow-up when custom-column introspection lands.
//   - PublisherID,
//     SeriesID,
//     SeriesPosition: these are foreign-key integer ids in lit-ledger's DB
//     and cannot be resolved at mapping time (the mapper is
//     pure, holds no repo). The sync service resolves the
//     publisher/series *names* carried on CalibreBook via
//     UpsertPublisher / UpsertSeries inside the import
//     transaction, then writes those ids back onto the
//     freshly-created Book row.
//   - LibraryID:      the mapper is pure and cannot know which lit-ledger
//     library owns the Calibre source. CalibreSyncService
//     stamps CalibreLibrary.OwnerLibraryID immediately after
//     mapping and before inserting the Book row.
//   - ID,
//     CreatedAt,
//     UpdatedAt,
//     Source:         lit-ledger-internal bookkeeping. ID is assigned by the
//     INSERT, timestamps are stamped to "now" (import time),
//     Source is hard-coded to "calibre".
func MapBook(cb *CalibreBook) *models.Book {
	if cb == nil {
		return nil
	}

	now := models.Now()

	var coverPath string
	if cb.HasCover && cb.Path != "" {
		if cleanPath, ok := normalizeRelativeCalibrePath(cb.Path); ok {
			coverPath = filepath.Join(cleanPath, "cover.jpg")
		}
	}

	var pubDate string
	if !cb.PubDate.IsZero() {
		pubDate = cb.PubDate.Format("2006-01-02")
	}

	return &models.Book{
		Title:           cb.Title,
		Description:     cb.Description,
		Language:        cb.Language,
		PublicationDate: pubDate,
		CoverImagePath:  coverPath,
		Rating:          cb.Rating,
		// CoverImageURL is deliberately empty for Calibre: Calibre stores
		// the cover as a local file (cover.jpg under the book directory),
		// which is what CoverImagePath points at. Populating CoverImageURL
		// would be misleading — there is no remote URL to resolve.
		Source:    "calibre",
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// MapAuthor converts a CalibreAuthor into a domain Author.
func MapAuthor(ca *CalibreAuthor) *models.Author {
	if ca == nil {
		return nil
	}
	return &models.Author{
		Name:     ca.Name,
		SortName: ca.Sort,
	}
}

// MapIdentifiers maps Calibre identifier rows into a deduplicated slice of
// domain Identifiers. All ISBNs and LCCNs come from the Calibre `identifiers`
// table (Calibre's real schema has no `books.isbn` or `books.lccn` columns).
// ISBN values are canonicalized before deduplication so hyphen/case variants
// collapse to one identifier.
func MapIdentifiers(bookID int64, calibreIDs []CalibreIdentifier) []models.Identifier {
	type key struct {
		Type  string
		Value string
	}
	seen := make(map[key]struct{})
	var result []models.Identifier

	add := func(idType, idValue string) {
		if idType == "" || idValue == "" {
			return
		}
		k := key{Type: idType, Value: idValue}
		if _, exists := seen[k]; exists {
			return
		}
		seen[k] = struct{}{}
		result = append(result, models.Identifier{
			BookID: bookID,
			Type:   idType,
			Value:  idValue,
		})
	}

	for i := range calibreIDs {
		ci := &calibreIDs[i]
		value := strings.TrimSpace(ci.Value)
		if value == "" {
			continue
		}
		idType := mapIdentifierType(ci.Type, value)
		add(idType, normalizeIdentifierValue(idType, value))
	}

	return result
}

func normalizeIdentifierValue(idType, value string) string {
	normalized := strings.TrimSpace(value)
	switch idType {
	case "isbn10", "isbn13":
		normalized = strings.ToUpper(strings.ReplaceAll(normalized, "-", ""))
	}
	return normalized
}

// MapCalibreFormat returns a normalized, lowercase format string for the given
// CalibreFormat (e.g. "epub", "pdf", "mobi").
func MapCalibreFormat(cf *CalibreFormat) string {
	if cf == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(cf.Format))
}

// NormalizePubDate parses various ISO date formats produced by Calibre and
// returns a "YYYY-MM-DD" string. If the input cannot be parsed, it returns an
// empty string. Calibre stores dates like "2023-01-15T00:00:00+00:00" or
// "2023-01-15".
func NormalizePubDate(isoDate string) string {
	isoDate = strings.TrimSpace(isoDate)
	if isoDate == "" {
		return ""
	}

	for _, layout := range calibreTimeFormats {
		if t, err := time.Parse(layout, isoDate); err == nil {
			return t.Format("2006-01-02")
		}
	}

	return ""
}

// IsValidISBN performs basic ISBN validation: after stripping hyphens the value
// must be exactly 10 or 13 digits (ISBN-10 may end with 'X').
func IsValidISBN(s string) bool {
	stripped := strings.ReplaceAll(s, "-", "")
	if stripped == "" {
		return false
	}

	switch len(stripped) {
	case 10:
		for i := 0; i < 9; i++ {
			if stripped[i] < '0' || stripped[i] > '9' {
				return false
			}
		}
		last := stripped[9]
		return (last >= '0' && last <= '9') || last == 'X' || last == 'x'
	case 13:
		for i := 0; i < 13; i++ {
			if stripped[i] < '0' || stripped[i] > '9' {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// classifyISBN returns "isbn13" or "isbn10" based on the digit count of the
// value after stripping hyphens. This helper does not validate ISBNs; callers
// should validate with IsValidISBN before calling. Non-10-length inputs are
// classified as "isbn13".
func classifyISBN(isbn string) string {
	stripped := strings.ReplaceAll(isbn, "-", "")
	if len(stripped) == 10 {
		return "isbn10"
	}
	return "isbn13"
}

// mapIdentifierType converts a Calibre identifier type string into the
// corresponding lit-ledger identifier type.
func mapIdentifierType(calibreType, value string) string {
	switch strings.ToLower(strings.TrimSpace(calibreType)) {
	case "isbn":
		if !IsValidISBN(value) {
			return "custom"
		}
		return classifyISBN(value)
	case "lccn":
		return "lccn"
	case "google":
		return "google"
	case "amazon":
		return "asin"
	default:
		return "custom"
	}
}

// SafeRelativeLibraryPath normalizes a Calibre-produced relative path (e.g.
// an entry from the books.path column) into a filesystem-safe relative path
// suitable for joining under a trusted library root. It rejects absolute
// paths, paths containing `..` segments, and Windows drive prefixes. It
// returns (cleaned, true) on success or ("", false) on rejection. Callers
// building on-disk paths to format files should use this helper rather than
// blindly concatenating the raw Calibre path.
func SafeRelativeLibraryPath(path string) (string, bool) {
	return normalizeRelativeCalibrePath(path)
}

func normalizeRelativeCalibrePath(path string) (string, bool) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", false
	}

	// Normalize separators before safety checks so Windows-style inputs are
	// evaluated consistently on non-Windows hosts.
	normalized := strings.ReplaceAll(trimmed, "\\", "/")
	// Reject rooted paths using slash separators on all platforms.
	if strings.HasPrefix(normalized, "/") {
		return "", false
	}
	for _, part := range strings.Split(normalized, "/") {
		if part == ".." {
			return "", false
		}
	}
	cleanPath := filepath.Clean(normalized)
	if cleanPath == "" || cleanPath == "." {
		return "", false
	}
	if filepath.IsAbs(cleanPath) {
		return "", false
	}
	if len(cleanPath) >= 2 && isASCIILetter(cleanPath[0]) && cleanPath[1] == ':' {
		return "", false
	}
	if cleanPath == ".." || strings.HasPrefix(cleanPath, "../") {
		return "", false
	}

	return filepath.Clean(strings.ReplaceAll(cleanPath, "/", string(filepath.Separator))), true
}

func isASCIILetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

// reservedWindowsDeviceNames is the case-insensitive set of legacy Win32
// device basenames that, when handed to OpenFile on Windows, transparently
// resolve to the device rather than a regular file. Defensive entry for
// SafeFilenameSegment so a poisoned Calibre format.name like "CON" cannot
// be silently accepted on cross-platform builds.
var reservedWindowsDeviceNames = map[string]struct{}{
	"con": {}, "prn": {}, "aux": {}, "nul": {},
	"com1": {}, "com2": {}, "com3": {}, "com4": {}, "com5": {},
	"com6": {}, "com7": {}, "com8": {}, "com9": {},
	"lpt1": {}, "lpt2": {}, "lpt3": {}, "lpt4": {}, "lpt5": {},
	"lpt6": {}, "lpt7": {}, "lpt8": {}, "lpt9": {},
}

// SafeFilenameSegment validates that s is a single filesystem path segment
// safe to join under a trusted directory root. It exists so callers building
// on-disk paths from Calibre-supplied format.name strings (which are
// untrusted because the metadata.db can be operator- or attacker-controlled)
// have a single chokepoint instead of duplicating ad-hoc checks.
//
// Rejected inputs:
//   - empty / whitespace-only strings
//   - segments containing the path separators `/` or `\`
//   - segments equal to ".." or containing a `..` parent-traversal token
//   - segments containing a NUL byte
//   - absolute path shapes (leading `/`, `\`, or Windows drive prefix `X:`)
//   - reserved Win32 device basenames (CON, AUX, NUL, COM1..9, LPT1..9, PRN),
//     case-insensitive — defensive for cross-platform builds even on Unix
//
// Returns nil on acceptance.
func SafeFilenameSegment(s string) error {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return errEmptyFilenameSegment
	}
	if strings.ContainsRune(trimmed, '\x00') {
		return errFilenameSegmentNUL
	}
	if strings.ContainsAny(trimmed, `/\`) {
		return errFilenameSegmentSeparator
	}
	if trimmed == ".." {
		return errFilenameSegmentParent
	}
	for _, part := range strings.Split(trimmed, "/") {
		if part == ".." {
			return errFilenameSegmentParent
		}
	}
	if filepath.IsAbs(trimmed) {
		return errFilenameSegmentAbsolute
	}
	if len(trimmed) >= 2 && isASCIILetter(trimmed[0]) && trimmed[1] == ':' {
		return errFilenameSegmentAbsolute
	}
	// Windows reserved device basenames — match on the part before the
	// first `.` so e.g. "CON.epub" is also rejected (Win32 resolves it to
	// the CON device too).
	base := trimmed
	if dot := strings.IndexByte(base, '.'); dot >= 0 {
		base = base[:dot]
	}
	if _, reserved := reservedWindowsDeviceNames[strings.ToLower(base)]; reserved {
		return errFilenameSegmentReserved
	}
	return nil
}

// Sentinel errors so callers can errors.Is-classify rejection reasons in
// log lines without string-matching message bodies.
var (
	errEmptyFilenameSegment     = filenameSegmentError("filename segment must not be empty")
	errFilenameSegmentNUL       = filenameSegmentError("filename segment contains NUL byte")
	errFilenameSegmentSeparator = filenameSegmentError("filename segment contains path separator")
	errFilenameSegmentParent    = filenameSegmentError("filename segment is or contains parent-traversal token \"..\"")
	errFilenameSegmentAbsolute  = filenameSegmentError("filename segment is an absolute path")
	errFilenameSegmentReserved  = filenameSegmentError("filename segment is a reserved Windows device name")
)

type filenameSegmentError string

func (e filenameSegmentError) Error() string { return string(e) }
