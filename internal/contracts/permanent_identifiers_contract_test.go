package contracts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// TestPermanentIdentifiersContract guards the identifiers that the
// open-source split fixed for good (ADR 0011, Focus item O4, issue #369):
// the Go module path and the mobile bundle id. Both were renamed before
// the first public release because changing them later breaks every
// importer and every installed app.
//
// The contract has two halves:
//
//  1. The active identifiers are exact: go.mod declares the permanent
//     module path, and apps/mobile/app.json declares the permanent
//     bundle id on iOS and Android while keeping the `litledger` URL
//     scheme.
//  2. The retired identifiers never reappear in any tracked text file.
//     CHANGELOG.md is exempt because it is the historical record; its
//     entries describe past releases and must keep naming the ids those
//     releases shipped with. Binary files (build artifacts) are skipped:
//     they are regenerated from source, and their tracked copies are
//     handled by the binary-cleanup item.
//
// Detection is a plain tracked-file scan rather than an AST walk, because
// the identifiers leak through more than Go imports: goreleaser and
// lint configs, docker files, docs, runbook URLs, shell-script fixtures,
// and the Maestro flow that launches the installed app all spell them
// out. A literal string anywhere in a tracked text file is a reference.
func TestPermanentIdentifiersContract(t *testing.T) {
	t.Parallel()

	// The retired identifiers are assembled from fragments so this test's
	// own source never contains them; the scanner would otherwise match
	// its own patterns.
	retiredModule := "wall" + "stop/lit-ledger"
	retiredBundle := "com." + "wall" + "stopstudios"
	wantModule := "github.com/Ambiguous-Interactive/lit-ledger"
	wantBundle := "io.litledger.app"
	wantScheme := "litledger"

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	tracked := listTrackedFiles(t, repoRoot)
	if len(tracked) == 0 {
		t.Fatal("git ls-files returned no tracked files")
	}

	var problems []string
	skippedBinary := 0
	scannedText := 0
	for _, rel := range tracked {
		if rel == "CHANGELOG.md" {
			continue
		}
		content, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			problems = append(problems, rel+": unreadable: "+err.Error())
			continue
		}
		if bytes.IndexByte(content, 0) >= 0 {
			// Build artifact or other binary: regenerated from source, not
			// an editable reference. See the contract comment above.
			skippedBinary++
			continue
		}
		scannedText++
		for lineNo, line := range strings.Split(string(content), "\n") {
			kind := ""
			switch {
			case strings.Contains(line, retiredModule):
				kind = "retired module path"
			case strings.Contains(line, retiredBundle):
				kind = "retired bundle id"
			default:
				continue
			}
			trimmed := strings.TrimSpace(line)
			if len(trimmed) > 120 {
				trimmed = trimmed[:117] + "..."
			}
			problems = append(problems, fmt.Sprintf("%s:%d keeps the %s: %s",
				rel, lineNo+1, kind, trimmed))
		}
	}

	problems = append(problems, checkGoModModule(t, repoRoot, wantModule)...)
	problems = append(problems, checkAppJSON(t, repoRoot, wantBundle, wantScheme)...)

	if len(problems) > 0 {
		const displayCap = 15
		shown := problems
		more := ""
		if len(problems) > displayCap {
			shown = problems[:displayCap]
			more = fmt.Sprintf("; and %d more", len(problems)-displayCap)
		}
		t.Fatalf("permanent identifier contract violated with %d problem(s):\n%s%s",
			len(problems), strings.Join(shown, "\n"), more)
	}
	t.Logf("scanned %d tracked text files (%d binary skipped); identifiers are clean",
		scannedText, skippedBinary)
}

// listTrackedFiles returns the repo's tracked files as slash-separated
// paths relative to repoRoot, sorted for deterministic output.
func listTrackedFiles(t *testing.T, repoRoot string) []string {
	t.Helper()

	cmd := exec.Command("git", "-C", repoRoot, "ls-files", "-z") //#nosec G204 -- test-only tracked-file scan; repoRoot derives from runtime.Caller at compile-time repo layout, never user input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files failed in %s: %v: %s", repoRoot, err, stderr.String())
	}
	var files []string
	for _, entry := range bytes.Split(out, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		files = append(files, string(entry))
	}
	sort.Strings(files)
	return files
}

// checkGoModModule asserts go.mod declares exactly wantModule.
func checkGoModModule(t *testing.T, repoRoot, wantModule string) []string {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		return []string{"go.mod: unreadable: " + err.Error()}
	}
	for _, line := range strings.Split(string(content), "\n") {
		if strings.HasPrefix(line, "module ") {
			got := strings.TrimSpace(strings.TrimPrefix(line, "module "))
			if got != wantModule {
				return []string{"go.mod declares module " + got + ", want " + wantModule}
			}
			return nil
		}
	}
	return []string{"go.mod has no module directive"}
}

// checkAppJSON asserts apps/mobile/app.json declares the permanent bundle
// id on both platforms and keeps the litledger URL scheme.
func checkAppJSON(t *testing.T, repoRoot, wantBundle, wantScheme string) []string {
	t.Helper()

	path := filepath.Join(repoRoot, "apps", "mobile", "app.json")
	content, err := os.ReadFile(path)
	if err != nil {
		return []string{"apps/mobile/app.json: unreadable: " + err.Error()}
	}
	var parsed struct {
		Expo struct {
			Scheme string `json:"scheme"`
			IOS    struct {
				BundleIdentifier string `json:"bundleIdentifier"`
			} `json:"ios"`
			Android struct {
				Package string `json:"package"`
			} `json:"android"`
		} `json:"expo"`
	}
	if err := json.Unmarshal(content, &parsed); err != nil {
		return []string{"apps/mobile/app.json: invalid JSON: " + err.Error()}
	}
	var problems []string
	if got := parsed.Expo.IOS.BundleIdentifier; got != wantBundle {
		problems = append(problems, fmt.Sprintf(
			"apps/mobile/app.json ios.bundleIdentifier = %q, want %s", got, wantBundle))
	}
	if got := parsed.Expo.Android.Package; got != wantBundle {
		problems = append(problems, fmt.Sprintf(
			"apps/mobile/app.json android.package = %q, want %s", got, wantBundle))
	}
	if got := parsed.Expo.Scheme; got != wantScheme {
		problems = append(problems, fmt.Sprintf(
			"apps/mobile/app.json scheme = %q, want %s", got, wantScheme))
	}
	return problems
}
