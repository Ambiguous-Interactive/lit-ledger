package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureTestDir builds a minimal package-db test directory whose
// discovered set is deterministic, for end-to-end check/write tests that
// must not depend on the live internal/db package's evolving test list.
func fixtureTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	content := `package db
import "testing"
func runRepositoryContract(t *testing.T, slug string, f func(t *testing.T, d *DB)) {}

//ci:postgres-contract
func TestPostgresMigrationUpWithDSN(t *testing.T) { _ = t }
func TestAlphaRepositoryContract(t *testing.T) { runRepositoryContract(t, "a", nil) }
`
	if err := os.WriteFile(filepath.Join(dir, "a_test.go"), []byte(content), 0o600); err != nil {
		t.Fatalf("writing fixture: %v", err)
	}
	return dir
}

func writeTempWorkflow(t *testing.T, label string, content []byte) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "ci.yml")
	//#nosec G703 -- fixed test filename under t.TempDir(); no untrusted path reaches this helper.
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("%s: writing temp workflow %s (dir=%s, bytes=%d): %v",
			label, path, dir, len(content), err)
	}
	return path
}

const fixtureWorkflowStale = `name: CI
jobs:
  postgres-migrations:
    steps:
      - name: Run Postgres migration-up and repository contracts
        shell: bash
        run: |
          host_port="${{ job.services.postgres.ports['5432'] }}"
          export LIT_LEDGER_TEST_POSTGRES_DSN="postgres://lit_ledger:lit_ledger_test@localhost:${host_port}/lit_ledger_test?sslmode=disable"
          echo "Postgres migration-up and repository contracts diagnostics: host_port=${host_port}"
          repository_contracts='^(TestStale)$'
          go test -tags fts5 ./internal/db \
            -run "$repository_contracts" \
            -count=1
      - name: Done
        run: echo done
`

func TestRunWriteThenCheck(t *testing.T) {
	testDir := fixtureTestDir(t)
	wf := writeTempWorkflow(t, "seeding stale workflow", []byte(fixtureWorkflowStale))

	// -check against the stale workflow must fail.
	if err := run([]string{"-check", "-workflow", wf, "-testdir", testDir}, os.Stdout, os.Stderr); err == nil {
		t.Fatal("expected -check to fail on stale workflow, got nil")
	}

	// -write must heal it.
	if err := run([]string{"-write", "-workflow", wf, "-testdir", testDir}, os.Stdout, os.Stderr); err != nil {
		t.Fatalf("-write returned error: %v", err)
	}

	healed, err := os.ReadFile(wf)
	if err != nil {
		t.Fatalf("reading healed workflow: %v", err)
	}
	if !strings.Contains(string(healed), "repository_contracts='^(TestPostgresMigrationUpWithDSN|TestAlphaRepositoryContract)$'") {
		t.Fatalf("healed workflow missing expected regex:\n%s", healed)
	}
	// The unrelated step must survive.
	if !strings.Contains(string(healed), "name: Done") {
		t.Fatalf("healed workflow dropped the Done step:\n%s", healed)
	}

	// -check now passes.
	if err := run([]string{"-check", "-workflow", wf, "-testdir", testDir}, os.Stdout, os.Stderr); err != nil {
		t.Fatalf("-check after -write returned error: %v", err)
	}

	// -write again is a no-op (idempotent).
	before, _ := os.ReadFile(wf)
	if err := run([]string{"-write", "-workflow", wf, "-testdir", testDir}, os.Stdout, os.Stderr); err != nil {
		t.Fatalf("second -write returned error: %v", err)
	}
	after, _ := os.ReadFile(wf)
	if string(before) != string(after) {
		t.Fatal("second -write was not idempotent")
	}
}

// TestRunPrintCapturedToBuffer proves run writes -print output to the
// supplied io.Writer (a bytes.Buffer here), which is what the
// workflow-contracts guard relies on. It also confirms stderr stays empty
// on the success path.
func TestRunPrintCapturedToBuffer(t *testing.T) {
	testDir := fixtureTestDir(t)
	var stdout, stderr bytes.Buffer
	if err := run([]string{"-print", "-testdir", testDir}, &stdout, &stderr); err != nil {
		t.Fatalf("-print returned error: %v", err)
	}
	got := stdout.String()
	if !strings.Contains(got, "repository_contracts='^(TestPostgresMigrationUpWithDSN|TestAlphaRepositoryContract)$'") {
		t.Fatalf("-print did not emit the expected body to stdout:\n%s", got)
	}
	if !strings.HasSuffix(got, "\n") {
		t.Fatalf("-print body must end with a trailing newline, got %q", got)
	}
	if stderr.Len() != 0 {
		t.Fatalf("-print wrote to stderr on the success path: %q", stderr.String())
	}
}

// TestRunCheckDiagnosticCapturedToBuffer proves the -check drift
// diagnostic (including the line diff) is written to the stderr io.Writer
// and is actionable.
func TestRunCheckDiagnosticCapturedToBuffer(t *testing.T) {
	testDir := fixtureTestDir(t)
	wf := writeTempWorkflow(t, "seeding stale workflow", []byte(fixtureWorkflowStale))
	var stdout, stderr bytes.Buffer
	if err := run([]string{"-check", "-workflow", wf, "-testdir", testDir}, &stdout, &stderr); err == nil {
		t.Fatal("expected -check to fail on the stale workflow, got nil")
	}
	diag := stderr.String()
	for _, want := range []string{
		"run-block body is out of date",
		"-repository_contracts='^(TestStale)$'",                    // the stale on-disk line in the diff
		"+repository_contracts='^(TestPostgresMigrationUpWithDSN|", // the generated replacement
		"make generate-postgres-contract-step",
	} {
		if !strings.Contains(diag, want) {
			t.Fatalf("-check diagnostic missing %q:\n%s", want, diag)
		}
	}
}

func TestRunCheckAndWriteMutuallyExclusive(t *testing.T) {
	testDir := fixtureTestDir(t)
	if err := run([]string{"-check", "-write", "-testdir", testDir}, os.Stdout, os.Stderr); err == nil {
		t.Fatal("expected mutual-exclusion error, got nil")
	}
}

// liveWorkflowNewlineCounts returns LF / CRLF / lone-CR counts of b. It is
// a local reimplementation of cmd/generate-settings-registry/main_test.go's
// newlineCounts helper, duplicated rather than cross-package-shared to keep
// these tests dependency-free of sibling packages.
func liveWorkflowNewlineCounts(b []byte) (lf, crlf, cr int) {
	crlf = bytes.Count(b, []byte("\r\n"))
	cr = bytes.Count(b, []byte("\r")) - crlf
	lf = bytes.Count(b, []byte("\n")) - crlf
	return lf, crlf, cr
}

// TestCheckModeIgnoresCRLFOnDisk simulates the Windows-clone failure
// mode for the postgres-contract-step generator: the on-disk ci.yml has
// been rewritten to CRLF by Git for Windows' default core.autocrlf=true,
// but the LF-only generator output is otherwise byte-equal. The -check
// comparison MUST normalize line endings before declaring "out of date" —
// otherwise the locator's CR-reject (locate.go) fires first and every
// Windows contributor's `make lint-postgres-contract-step-mirror` run
// fails spuriously.
//
// We exercise the production readWorkflow path end-to-end (which routes
// through normalizeLineEndings) so a regression that drops the
// normalization, or splits the comparison and the normalization across
// two paths, surfaces here as a CRLF locator-reject error.
//
// Mirrors TestCheckModeIgnoresCRLFOnDisk in
// cmd/generate-settings-registry/main_test.go.
func TestCheckModeIgnoresCRLFOnDisk(t *testing.T) {
	testDir := fixtureTestDir(t)

	// Generate the canonical (LF-only) workflow once by writing the stale
	// fixture, then running -write to heal it. The healed bytes ARE the
	// byte-equal-to-fresh-generation form -check expects.
	wf := writeTempWorkflow(t, "seeding stale workflow for CRLF normalization", []byte(fixtureWorkflowStale))
	if err := run([]string{"-write", "-workflow", wf, "-testdir", testDir}, os.Stdout, os.Stderr); err != nil {
		t.Fatalf("-write returned error: %v", err)
	}
	canonicalLF, err := os.ReadFile(wf)
	if err != nil {
		t.Fatalf("reading canonical LF workflow: %v", err)
	}
	if bytes.Contains(canonicalLF, []byte("\r")) {
		t.Fatalf("test precondition failed: canonical workflow contains CR bytes (generator emits LF-only)")
	}

	// (a) A CRLF-version of the canonical workflow MUST pass -check after
	// normalization. Without the readWorkflow CRLF normalization the
	// locator's CR-reject error fires before the body comparison.
	crlfWorkflow := bytes.ReplaceAll(canonicalLF, []byte("\n"), []byte("\r\n"))
	if !bytes.Contains(crlfWorkflow, []byte("\r\n")) {
		t.Fatal("test precondition failed: CRLF-converted workflow has no CRLF bytes")
	}
	wfCRLF := writeTempWorkflow(t, "writing CRLF workflow", crlfWorkflow)
	var stdout, stderr bytes.Buffer
	if err := run([]string{"-check", "-workflow", wfCRLF, "-testdir", testDir}, &stdout, &stderr); err != nil {
		t.Fatalf("-check rejected a byte-equal-after-normalization CRLF workflow: %v\nstderr: %s", err, stderr.String())
	}

	// (b) Genuine content drift in a CRLF-converted file MUST still fail
	// -check with a useful diagnostic (line diff + remediation hint). The
	// fix is "normalize line endings", NOT "ignore all differences" — a
	// regression that broadened the comparison would silently accept
	// content drift on Windows.
	driftedCRLF := bytes.ReplaceAll(crlfWorkflow,
		[]byte("TestPostgresMigrationUpWithDSN|TestAlphaRepositoryContract"),
		[]byte("TestDrifted"),
	)
	if bytes.Equal(driftedCRLF, crlfWorkflow) {
		t.Fatal("test precondition failed: drift mutation did not change any bytes")
	}
	wfDrifted := writeTempWorkflow(t, "writing drifted CRLF workflow", driftedCRLF)
	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"-check", "-workflow", wfDrifted, "-testdir", testDir}, &stdout, &stderr); err == nil {
		t.Fatal("-check spuriously accepted a CRLF workflow with genuine content drift; the normalization must not mask real changes")
	}
	diag := stderr.String()
	for _, want := range []string{
		"run-block body is out of date",
		"make generate-postgres-contract-step",
	} {
		if !strings.Contains(diag, want) {
			t.Fatalf("-check drift diagnostic for CRLF input missing %q:\n%s", want, diag)
		}
	}
}

// TestRunCheckAgainstLiveWorkflow asserts that, on a clean tree, the
// committed ci.yml is byte-equal to a fresh generation — the same check
// the lint script and pre-commit auto-heal rely on.
//
// CRLF-immunity rationale: this used to read the workflow straight from the
// worktree (filepath.Join("..", "..", defaultWorkflowPath)). On Windows
// without .gitattributes, Git's default core.autocrlf=true rewrites LF to
// CRLF on checkout, and the generator's locator (locateRunBlock) rejects
// CRLF up front with "workflow contains CR/CRLF line endings". Result:
// green on ubuntu/macos, hard-fail on Windows. We now prefer the git index
// bytes (`git show :path`), which are always stored LF-only regardless of
// autocrlf, and fall back to a CRLF-normalized worktree read for non-git
// contexts (tarball CI, vendored copies). Either path lets the generator
// see the same LF bytes the committer originally wrote.
func TestRunCheckAgainstLiveWorkflow(t *testing.T) {
	relWorkflow := defaultWorkflowPath
	worktreePath := filepath.Join("..", "..", relWorkflow)
	testDir := filepath.Join("..", "..", defaultTestDir)

	repoRoot := filepath.Join("..", "..")
	var (
		bytesSource string
		raw         []byte
	)
	cmd := exec.Command("git", "show", ":"+relWorkflow)
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err == nil {
		bytesSource = "git index (git show :" + relWorkflow + ")"
		raw = out
	} else {
		// Fallback path: tarball CI / non-git checkouts. Read the worktree
		// directly and normalize CRLF->LF so the generator's CR-reject
		// invariant cannot trip on a checkout-time line-ending rewrite.
		worktreeBytes, readErr := os.ReadFile(worktreePath)
		if readErr != nil {
			t.Fatalf("could not read live workflow via git show (%v) or worktree (%v)", err, readErr)
		}
		lf, crlf, cr := liveWorkflowNewlineCounts(worktreeBytes)
		t.Logf("git show failed (%v); falling back to worktree read of %s "+
			"(lf=%d crlf=%d cr=%d)", err, worktreePath, lf, crlf, cr)
		bytesSource = "worktree (CRLF-normalized) " + worktreePath
		raw = bytes.ReplaceAll(worktreeBytes, []byte("\r\n"), []byte("\n"))
		raw = bytes.ReplaceAll(raw, []byte("\r"), []byte("\n"))
	}

	tmpWf := writeTempWorkflow(t, "writing materialized live workflow", raw)

	if err := run([]string{"-check", "-workflow", tmpWf, "-testdir", testDir}, os.Stdout, os.Stderr); err != nil {
		lf, crlf, cr := liveWorkflowNewlineCounts(raw)
		t.Fatalf("committed ci.yml is out of sync with the generator; "+
			"run `make generate-postgres-contract-step`: %v\n"+
			"diagnostic: source=%s lf=%d crlf=%d cr=%d size=%d",
			err, bytesSource, lf, crlf, cr, len(raw))
	}
}
