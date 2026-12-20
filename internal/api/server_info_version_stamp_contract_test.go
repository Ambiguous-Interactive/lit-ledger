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
// text (the ARG/ENV version routing, a RUN line free of the build arg with a
// tag-charset guard ahead of the build, and a build-args block), not parsed
// behavior.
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

	wantFlag := "-X " + modulePathFromGoMod(t, repoRoot) + "/internal/api.stampedVersion=$(cat /app/.build-version)"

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
		if !strings.Contains(ldflags[0], wantFlag) {
			t.Fatalf("docker/Dockerfile backend build links no %q. line=%s", wantFlag, strings.TrimSpace(ldflags[0]))
		}
		if strings.Contains(ldflags[0], "${LIT_LEDGER_VERSION}") {
			t.Fatalf("docker/Dockerfile interpolates ${LIT_LEDGER_VERSION} into the RUN command string, so a tag carrying shell metacharacters reaches shell syntax and can inject commands during the release build. line=%s", strings.TrimSpace(ldflags[0]))
		}
		// go splits the ldflags string on its own quoting rules, so a tag
		// holding quote or shell characters could break the build; the guard
		// must reject anything outside the conservative ref charset before
		// go build runs.
		wantGuard := `case "$LIT_LEDGER_VERSION" in *[!A-Za-z0-9._+/-]*) echo "LIT_LEDGER_VERSION contains unsupported characters (allowed: A-Z a-z 0-9 . _ + / -)" >&2; exit 1 ;; esac`
		if n := strings.Count(string(data), wantGuard); n != 1 {
			t.Fatalf("docker/Dockerfile contains %d copies of the tag-charset guard, want exactly one: %s", n, wantGuard)
		}
		printfIndex := strings.Index(string(data), `printf '%s' "$LIT_LEDGER_VERSION"`)
		guardIndex := strings.Index(string(data), wantGuard)
		ldflagsIndex := strings.Index(string(data), "-ldflags=")
		if printfIndex < 0 || guardIndex < 0 || !(printfIndex < guardIndex && guardIndex < ldflagsIndex) {
			t.Fatalf("the tag-charset guard does not sit between the version write and the go build. printf@%d guard@%d ldflags@%d", printfIndex, guardIndex, ldflagsIndex)
		}
	})

	t.Run("dockerfile routes the build argument through env, without a default, before the build", func(t *testing.T) {
		t.Parallel()
		lines := strings.Split(string(readRepoFile(t, repoRoot, "docker", "Dockerfile")), "\n")
		argIndex, envIndex, buildIndex := -1, -1, -1
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			switch {
			case argIndex < 0 && strings.HasPrefix(trimmed, "ARG LIT_LEDGER_VERSION"):
				argIndex = i
			case envIndex < 0 && strings.HasPrefix(trimmed, "ENV LIT_LEDGER_VERSION"):
				envIndex = i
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
		if envIndex < 0 {
			t.Fatal("docker/Dockerfile has no ENV LIT_LEDGER_VERSION line; the build arg would never reach the shell that writes the version file")
		}
		if got := strings.TrimSpace(lines[envIndex]); got != "ENV LIT_LEDGER_VERSION=${LIT_LEDGER_VERSION}" {
			t.Fatalf("docker/Dockerfile declares %q; ENV is the only line Docker substitutes the tag into (as a value, not command text), so the RUN line can stay free of the build arg", got)
		}
		if argIndex > envIndex {
			t.Fatalf("docker/Dockerfile declares ARG LIT_LEDGER_VERSION at line %d, after the ENV at line %d; the ENV value is substituted from the in-scope ARG", argIndex+1, envIndex+1)
		}
		if buildIndex >= 0 && envIndex > buildIndex {
			t.Fatalf("docker/Dockerfile declares ENV LIT_LEDGER_VERSION at line %d, after the go build at line %d; the shell cannot read a variable set below its use", envIndex+1, buildIndex+1)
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
