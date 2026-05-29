// Command generate-postgres-contract-step is the single source of truth
// for the protected "Run Postgres migration-up and repository contracts"
// step's run-block body in .github/workflows/ci.yml.
//
// The canonical Go source is the test set in internal/db: the
// `repository_contracts` regex is DERIVED (not hand-copied) from the
// top-level Test functions that either call the package-local
// runRepositoryContract helper (Set A) or carry the
// //ci:postgres-contract marker (Set B). This kills the
// hand-copied-duplicated-literal drift class that previously let ci.yml
// and the workflow-contracts guard fall out of sync (context.md Rule 54).
//
// Modes:
//
//	-check          (default) verify ci.yml's run-block body is byte-equal
//	                to a fresh generation; on drift print a unified diff and
//	                exit non-zero.
//	-write          rewrite ONLY that step's run: | block body in place,
//	                preserving the rest of the file byte-for-byte.
//	-print          print the canonical de-indented run-block body to
//	                stdout and exit (no workflow read/write); used by the
//	                workflow-contracts guard to derive the expected body.
//	-workflow PATH  the workflow file to read/write (default
//	                .github/workflows/ci.yml).
//	-testdir PATH   the package-db test directory to discover from
//	                (default internal/db).
//
// Regenerate via: make generate-postgres-contract-step
// Lint via:       make lint-postgres-contract-step-mirror
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	defaultWorkflowPath = ".github/workflows/ci.yml"
	defaultTestDir      = "internal/db"
	toolName            = "generate-postgres-contract-step"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", toolName, err)
		os.Exit(1)
	}
}

// run parses flags and dispatches to check or write. It takes io.Writer
// for stdout/stderr (rather than *os.File) so tests can capture -print and
// diagnostic output into a bytes.Buffer; returning an error (rather than
// calling os.Exit directly) keeps it unit-testable.
func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(toolName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, "verify the workflow run-block body matches a fresh generation and exit non-zero on drift")
	write := fs.Bool("write", false, "rewrite the workflow run-block body in place")
	printBody := fs.Bool("print", false, "print the canonical de-indented run-block body to stdout and exit (no workflow read/write)")
	workflow := fs.String("workflow", defaultWorkflowPath, "path to the workflow file to read/write")
	testDir := fs.String("testdir", defaultTestDir, "path to the package-db test directory to discover contract tests from")
	if err := fs.Parse(args); err != nil {
		return err
	}

	modes := 0
	for _, on := range []bool{*check, *write, *printBody} {
		if on {
			modes++
		}
	}
	if modes > 1 {
		return fmt.Errorf("-check, -write, and -print are mutually exclusive")
	}

	body, err := generateRunBodyFromDir(*testDir)
	if err != nil {
		return err
	}

	if *printBody {
		_, err := io.WriteString(stdout, body)
		return err
	}
	if *write {
		return writeMode(*workflow, body)
	}
	// Default to -check semantics when neither flag is set, mirroring the
	// settings-registry generator's lint-first posture.
	return checkMode(*workflow, body, stderr)
}

func writeMode(workflowPath, body string) error {
	source, err := readWorkflow(workflowPath)
	if err != nil {
		return err
	}
	block, err := locateRunBlock(source)
	if err != nil {
		return fmt.Errorf("%w (regenerate target: %s)", err, workflowPath)
	}
	updated := block.rewrite(body)
	if updated == source {
		return nil
	}
	//#nosec G306 -- ci.yml is a checked-in workflow read by every developer/CI; world-readable mode matches the rest of the tree
	if err := os.WriteFile(workflowPath, []byte(updated), 0o644); err != nil {
		return fmt.Errorf("writing %q: %w", workflowPath, err)
	}
	return nil
}

func checkMode(workflowPath, body string, stderr io.Writer) error {
	source, err := readWorkflow(workflowPath)
	if err != nil {
		return err
	}
	block, err := locateRunBlock(source)
	if err != nil {
		return err
	}
	actual := block.extractBody()
	if actual == body {
		return nil
	}
	// Build the whole diagnostic once and write it in a single call so the
	// best-effort stderr write has one checkable error site (the drift error
	// below is the real return value; a failed diagnostic write is logged but
	// does not mask it).
	diag := fmt.Sprintf("%s: %s run-block body is out of date in %q\n%s%s: regenerate via: make generate-postgres-contract-step\n",
		toolName, protectedStepName, workflowPath, lineDiff(actual, body), toolName)
	if _, werr := io.WriteString(stderr, diag); werr != nil {
		return fmt.Errorf("workflow run-block body drift detected (and writing diagnostic failed: %w)", werr)
	}
	return fmt.Errorf("workflow run-block body drift detected")
}

func readWorkflow(path string) (string, error) {
	//#nosec G304 -- developer-facing generator; path is a CLI -workflow flag (or repo-relative default) supplied by the build
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("reading %q: %w", path, err)
	}
	// Defense-in-depth against autocrlf-converted checkouts: on Windows,
	// git for windows may rewrite LF->CRLF on checkout absent .gitattributes
	// (which we added, but pre-existing clones won't have re-normalized).
	// Normalize CR/CRLF -> LF before passing to locateRunBlock, which
	// requires LF-only input as an internal invariant. The locator's hard
	// rejection at locate.go stays as a belt-and-suspenders guard against
	// any future caller that bypasses this read path.
	return normalizeLineEndings(string(raw)), nil
}

// normalizeLineEndings collapses CRLF/CR to LF so on-disk worktree bytes
// that may have been autocrlf-converted on Windows pass the locator's
// LF-only invariant. -check still compares against the LF-only generated
// body, so genuine content drift still trips the diff; the normalization
// only erases the spurious "every line differs by \r" failure mode on a
// pre-.gitattributes Windows clone. Mirrors the helper in the
// settings-registry generator (cmd/generate-settings-registry/main.go).
func normalizeLineEndings(s string) string {
	out := strings.ReplaceAll(s, "\r\n", "\n")
	out = strings.ReplaceAll(out, "\r", "\n")
	return out
}
