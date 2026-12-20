package api

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestStampedVersionLinkSymbolContract pins the -ldflags -X symbol the
// release image build stamps into stampedVersion. The linker ignores an
// unknown -X symbol silently, so a package move or variable rename would
// drop /api/server-info's version back to the module stamp ("dev" in Docker
// builds) without failing a single build or test. The expected path is
// derived from go.mod's module line plus this package, and the variable is
// referenced directly so a rename breaks compilation instead of the stamp.
// The Dockerfile and workflow checks are lexical on purpose: they pin wiring
// text (an ARG declaration and a build-args block), not parsed behavior.
func TestStampedVersionLinkSymbolContract(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	// Compile-time pin on the stamped symbol and its unstamped default: a
	// rename or move fails this file's compilation, and a non-zero default
	// would serve a made-up version to builds without -X instead of "dev".
	if stampedVersion != "" {
		t.Fatalf("stampedVersion = %q without -ldflags -X, want the zero value so unstamped builds fall back to %q", stampedVersion, develBuildVersion)
	}

	wantFlag := "-X " + modulePathFromGoMod(t, repoRoot) + "/internal/api.stampedVersion="

	t.Run("dockerfile links the stamped symbol into the backend build", func(t *testing.T) {
		t.Parallel()
		data := readRepoFile(t, repoRoot, "docker", "Dockerfile")
		lines := strings.Split(string(data), "\n")
		ldflags := make([]string, 0)
		for _, line := range lines {
			if strings.Contains(line, "-ldflags=") {
				ldflags = append(ldflags, line)
			}
		}
		if len(ldflags) != 1 {
			t.Fatalf("docker/Dockerfile has %d -ldflags= build lines, want exactly the backend-builder one", len(ldflags))
		}
		for _, want := range []string{wantFlag, "${LIT_LEDGER_VERSION}"} {
			if !strings.Contains(ldflags[0], want) {
				t.Fatalf("docker/Dockerfile backend build links no %q. line=%s", want, strings.TrimSpace(ldflags[0]))
			}
		}
	})

	t.Run("dockerfile declares the version build argument without a default before the build", func(t *testing.T) {
		t.Parallel()
		lines := strings.Split(string(readRepoFile(t, repoRoot, "docker", "Dockerfile")), "\n")
		argIndex, buildIndex := -1, -1
		for i, line := range lines {
			switch {
			case argIndex < 0 && strings.HasPrefix(strings.TrimSpace(line), "ARG LIT_LEDGER_VERSION"):
				argIndex = i
			case strings.Contains(line, "-ldflags="):
				buildIndex = i
			}
		}
		if argIndex < 0 {
			t.Fatal("docker/Dockerfile declares no ARG LIT_LEDGER_VERSION; the ldflags stamp would expand empty and images would report the module stamp")
		}
		if got := strings.TrimSpace(lines[argIndex]); got != "ARG LIT_LEDGER_VERSION" {
			t.Fatalf("docker/Dockerfile declares %q; the ARG must carry no default so an unstamped build expands it empty and buildVersion falls through to the VCS-stamped module version instead of masking real metadata with a literal", got)
		}
		if buildIndex >= 0 && argIndex > buildIndex {
			t.Fatalf("docker/Dockerfile declares ARG LIT_LEDGER_VERSION at line %d, after the go build at line %d; ARGs are stage-scoped and must precede their use", argIndex+1, buildIndex+1)
		}
	})

	t.Run("release workflow passes the pushed tag as the build argument", func(t *testing.T) {
		t.Parallel()
		lines := strings.Split(string(readRepoFile(t, repoRoot, ".github", "workflows", "release.yml")), "\n")
		step := workflowStepBody(t, lines, "Build and push Docker image")
		argsIndex := -1
		for i, line := range step {
			if strings.TrimSpace(line) == "build-args: |" {
				argsIndex = i
				break
			}
		}
		if argsIndex < 0 {
			t.Fatal("the release workflow's Build and push Docker image step passes no build-args, so the image build never sees LIT_LEDGER_VERSION")
		}
		wantArg := "LIT_LEDGER_VERSION=${{ github.ref_name }}"
		for _, line := range step[argsIndex+1:] {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			// List items of the build-args block indent deeper than the
			// key; anything at the key's level or shallower ends it.
			if len(line)-len(strings.TrimLeft(line, " ")) <= len(step[argsIndex])-len(strings.TrimLeft(step[argsIndex], " ")) {
				break
			}
			if trimmed == wantArg {
				return
			}
		}
		t.Fatalf("the release workflow's docker build-args block does not wire %q; images would report the module stamp instead of the pushed tag", wantArg)
	})
}

func readRepoFile(t *testing.T, repoRoot string, parts ...string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(append([]string{repoRoot}, parts...)...))
	if err != nil {
		t.Fatalf("os.ReadFile(%s): %v", filepath.Join(parts...), err)
	}
	return data
}

// modulePathFromGoMod reads the module line lexically (go.mod is a text
// contract here, not Go source) to derive the -X symbol path the linker
// expects.
func modulePathFromGoMod(t *testing.T, repoRoot string) string {
	t.Helper()
	for line := range strings.SplitSeq(string(readRepoFile(t, repoRoot, "go.mod")), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.TrimSpace(rest)
		}
	}
	t.Fatal("go.mod declares no module path")
	return ""
}

// workflowStepBody returns the raw lines between the step named stepName and
// the next step at the same list level, so a lexical check can scope itself
// to one workflow step instead of matching anywhere in the file.
func workflowStepBody(t *testing.T, lines []string, stepName string) []string {
	t.Helper()
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "- name: "+stepName {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("release.yml has no step named %q", stepName)
	}
	for end := start + 1; end < len(lines); end++ {
		if strings.HasPrefix(strings.TrimSpace(lines[end]), "- name:") {
			return lines[start+1 : end]
		}
	}
	return lines[start+1:]
}
