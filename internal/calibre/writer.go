// Package calibre wraps the calibredb CLI tool for safe write operations
// to a Calibre library. Writing directly to Calibre's metadata.db can
// corrupt it; the CLI handles locking and consistency internally.
package calibre

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// validFields enumerates the metadata field names accepted by
// calibredb set_metadata --field. Restricting to this set prevents
// injection of arbitrary flags or fields.
var validFields = map[string]bool{
	"title":        true,
	"authors":      true,
	"tags":         true,
	"series":       true,
	"series_index": true,
	"publisher":    true,
	"rating":       true,
	"comments":     true,
	"isbn":         true,
	"languages":    true,
	"pubdate":      true,
	"identifiers":  true,
}

// addedIDPattern matches the "Added book ids: N" line that calibredb add
// prints on success. The captured group is the numeric book ID.
var addedIDPattern = regexp.MustCompile(`Added book ids:\s*(\d+)`)

// commandContext is the indirection used for exec.CommandContext so the
// option-injection unit tests can capture the exact argv assembled by Add /
// AddFormat / Remove / SetMetadata / IsAvailable WITHOUT actually invoking
// calibredb. Tests overwrite this for the duration of a t.Cleanup-bounded
// scope; production code MUST NOT mutate it.
var commandContext = exec.CommandContext

// Writer executes calibredb CLI commands against a Calibre library.
type Writer struct {
	libraryPath string
	binaryPath  string
}

// NewWriter creates a Writer that operates on the Calibre library at
// libraryPath. The calibredb binary is resolved from PATH by default;
// use SetBinaryPath to override.
func NewWriter(libraryPath string) *Writer {
	return &Writer{
		libraryPath: libraryPath,
		binaryPath:  "calibredb",
	}
}

// SetBinaryPath overrides the path to the calibredb executable. An empty
// value resets to the default ("calibredb" resolved via PATH).
func (w *Writer) SetBinaryPath(path string) {
	if path == "" {
		w.binaryPath = "calibredb"
		return
	}
	w.binaryPath = path
}

// IsAvailable checks whether the calibredb binary is installed and
// accessible by running "calibredb version".
func (w *Writer) IsAvailable(ctx context.Context) (bool, error) {
	var stdout, stderr bytes.Buffer
	//#nosec G204 -- binaryPath is project-controlled (NewWriter default + SetBinaryPath); args are static literals separated from any future positional by `--` to block option injection; not shell-interpreted by exec.CommandContext
	cmd := commandContext(ctx, w.binaryPath, "version", "--")
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return false, fmt.Errorf("checking calibredb availability: %w (stderr: %s)", err, strings.TrimSpace(stderr.String()))
	}
	return true, nil
}

// Add adds a book file to the Calibre library and returns the new Calibre
// book ID. The file at filePath must exist.
func (w *Writer) Add(ctx context.Context, filePath string) (int64, error) {
	if filePath == "" {
		return 0, fmt.Errorf("adding book: file path must not be empty")
	}
	if err := validateFileExists(filePath); err != nil {
		return 0, fmt.Errorf("adding book: %w", err)
	}
	if err := w.validateLibrary(); err != nil {
		return 0, fmt.Errorf("adding book: %w", err)
	}

	var stdout, stderr bytes.Buffer
	//#nosec G204 -- binaryPath/libraryPath project-controlled; filePath validated by validateFileExists; args separated from path by `--` to block option injection (a filePath beginning with `-` would otherwise be parsed as a calibredb flag bundle); exec.CommandContext does not invoke a shell so args cannot be re-interpreted
	cmd := commandContext(ctx, w.binaryPath, "add", "--with-library", w.libraryPath, "--", filePath)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("adding book: calibredb add failed: %w (stderr: %s)", err, strings.TrimSpace(stderr.String()))
	}

	output := stdout.String()
	matches := addedIDPattern.FindStringSubmatch(output)
	if matches == nil {
		return 0, fmt.Errorf("adding book: could not parse book ID from calibredb output: %s", strings.TrimSpace(output))
	}

	id, err := strconv.ParseInt(matches[1], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("adding book: parsing book ID %q: %w", matches[1], err)
	}
	return id, nil
}

// SetMetadata sets a single metadata field on a book. The field name must
// be one of the known safe Calibre metadata fields.
func (w *Writer) SetMetadata(ctx context.Context, bookID int64, field string, value string) error {
	if bookID <= 0 {
		return fmt.Errorf("setting metadata: book ID must be a positive integer, got %d", bookID)
	}
	if field == "" {
		return fmt.Errorf("setting metadata: field name must not be empty")
	}
	if !validFields[field] {
		return fmt.Errorf("setting metadata: unknown field %q; valid fields: %s", field, validFieldNames())
	}
	if err := w.validateLibrary(); err != nil {
		return fmt.Errorf("setting metadata: %w", err)
	}

	fieldArg := field + ":" + value
	idStr := strconv.FormatInt(bookID, 10)

	var stdout, stderr bytes.Buffer
	//#nosec G204 -- binaryPath/libraryPath project-controlled; field is validated against validFields allowlist; idStr is %d-formatted int64; no shell invocation
	cmd := commandContext(ctx, w.binaryPath, "set_metadata", "--with-library", w.libraryPath, "--field", fieldArg, idStr)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("setting metadata: calibredb set_metadata failed: %w (stderr: %s)", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// AddFormat adds a file format (e.g. EPUB, PDF) to an existing book in
// the Calibre library. The file at filePath must exist.
func (w *Writer) AddFormat(ctx context.Context, bookID int64, filePath string) error {
	if bookID <= 0 {
		return fmt.Errorf("adding format: book ID must be a positive integer, got %d", bookID)
	}
	if filePath == "" {
		return fmt.Errorf("adding format: file path must not be empty")
	}
	if err := validateFileExists(filePath); err != nil {
		return fmt.Errorf("adding format: %w", err)
	}
	if err := w.validateLibrary(); err != nil {
		return fmt.Errorf("adding format: %w", err)
	}

	idStr := strconv.FormatInt(bookID, 10)

	var stdout, stderr bytes.Buffer
	//#nosec G204 -- binaryPath/libraryPath project-controlled; bookID is positive-int validated; filePath validated by validateFileExists; args separated from path by `--` to block option injection (a filePath beginning with `-` would otherwise be parsed as a calibredb flag bundle); no shell invocation
	cmd := commandContext(ctx, w.binaryPath, "add_format", "--with-library", w.libraryPath, idStr, "--", filePath)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("adding format: calibredb add_format failed: %w (stderr: %s)", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// Remove deletes one or more books from the Calibre library by their IDs.
// At least one book ID must be provided; all IDs must be positive.
func (w *Writer) Remove(ctx context.Context, bookIDs ...int64) error {
	if len(bookIDs) == 0 {
		return fmt.Errorf("removing books: at least one book ID is required")
	}
	for _, id := range bookIDs {
		if id <= 0 {
			return fmt.Errorf("removing books: book ID must be a positive integer, got %d", id)
		}
	}
	if err := w.validateLibrary(); err != nil {
		return fmt.Errorf("removing books: %w", err)
	}

	idStrs := make([]string, len(bookIDs))
	for i, id := range bookIDs {
		idStrs[i] = strconv.FormatInt(id, 10)
	}
	idList := strings.Join(idStrs, ",")

	var stdout, stderr bytes.Buffer
	//#nosec G204 -- binaryPath/libraryPath project-controlled; idList is comma-joined positive-int validated %d strings; no shell invocation
	cmd := commandContext(ctx, w.binaryPath, "remove", "--with-library", w.libraryPath, idList)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("removing books: calibredb remove failed: %w (stderr: %s)", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// validateLibrary checks that the configured library path exists and is a
// directory.
func (w *Writer) validateLibrary() error {
	info, err := os.Stat(w.libraryPath)
	if err != nil {
		return fmt.Errorf("library path %q: %w", w.libraryPath, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("library path %q is not a directory", w.libraryPath)
	}
	return nil
}

// validateFileExists checks that filePath exists and is a regular file.
func validateFileExists(filePath string) error {
	info, err := os.Stat(filePath)
	if err != nil {
		return fmt.Errorf("file %q: %w", filePath, err)
	}
	if info.IsDir() {
		return fmt.Errorf("file %q is a directory, not a regular file", filePath)
	}
	return nil
}

// validFieldNames returns a sorted, comma-separated list of valid field
// names for use in error messages.
func validFieldNames() string {
	names := make([]string, 0, len(validFields))
	for name := range validFields {
		names = append(names, name)
	}
	// Sort for deterministic output.
	slices.Sort(names)
	return strings.Join(names, ", ")
}
