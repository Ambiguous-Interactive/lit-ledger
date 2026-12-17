package supervisor_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// TestImageTagConsistencyContract pins the runtime invariant the May 2026
// "No such image: linuxserver/calibre:7.16.0" outage exposed: a tag bump
// MUST land in EVERY pinned location atomically. Seven anchors across six
// files reference the canonical tags, and a partial bump produces "works on my machine"
// failures that surface only at first dep EnsureRunning call.
//
// The canonical pair is sourced AST-side from
// internal/supervisor/dockerspecs.go's `defaultCalibreImage` /
// `defaultOllamaImage` const decls. Every other location is asserted to
// contain those exact literal strings; any drift is reported with a
// file:line list so the operator can see at a glance which file fell
// behind.
//
// Per CLAUDE.md rule 17 (source-level contracts use go/parser + AST),
// rule 23 is honoured by walking via runtime.Caller for repo-relative
// resolution rather than re-implementing the canonical skip list (the
// scan is path-targeted, not directory-walked). YAML files are parsed
// via go.yaml.in/yaml/v4 which already lives in go.sum (the supervisor
// compose contract test uses it).
//
// The seven pinned locations:
//
//  1. internal/supervisor/dockerspecs.go (the source of truth — the
//     other five mirror it). Asserted: const literal extraction succeeds
//     and the values are non-empty repo:tag form.
//  2. internal/supervisor/dockerdriver.go (docstring tags in NewDockerDriver).
//  3. cmd/supervisor/main.go (docstring tags in the package doc block).
//  4. docker/docker-compose.yml (env-default for SUPERVISOR_IMAGE_*
//     plus the standalone `ollama` service `image:` key).
//  5. docker/docker-compose.dev-deps.yml (env-default for
//     SUPERVISOR_IMAGE_*).
//  6. docker/docker-compose.dependencies.yml (the canonical
//     alternative-deploy-path `image:` keys for both services; named
//     with the `docker-compose.` prefix so Dependabot's `docker`
//     ecosystem watcher actually scans it).
//  7. docker/Dockerfile.supervisor (ENV SUPERVISOR_IMAGE_CALIBRE / _OLLAMA
//     defaults baked into the supervisor image so a bare `docker run`
//     without compose env-overrides still picks up the canonical tags
//     instead of regressing to whatever was current at image-build time).
//
// Why hard-code the ollama standalone block in (4): docker-compose.yml
// hosts BOTH the supervisor sidecar (which reads SUPERVISOR_IMAGE_OLLAMA
// env-default) AND a profile-gated `ollama` service that operators can
// pull up manually. The standalone service has its own `image:` key
// that must also match. Missing it produced the May 2026 outage's
// secondary symptom (manual-mode operators saw a different tag than
// auto-mode).
func TestImageTagConsistencyContract(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	canonicalCalibre, canonicalOllama := readCanonicalImageTags(t, repoRoot)
	if canonicalCalibre == "" || canonicalOllama == "" {
		t.Fatalf("dockerspecs.go canonical const extraction failed: calibre=%q ollama=%q", canonicalCalibre, canonicalOllama)
	}

	violations := make([]string, 0)
	// dockerspecs.go is scanned against its OWN consts: the const literals
	// trivially match, but its package docstring mirrors the same tags and was
	// the one anchor no scanner covered.
	violations = append(violations, scanGoDocstringForTags(t, filepath.Join(repoRoot, "internal", "supervisor", "dockerspecs.go"), canonicalCalibre, canonicalOllama)...)
	violations = append(violations, scanGoDocstringForTags(t, filepath.Join(repoRoot, "internal", "supervisor", "dockerdriver.go"), canonicalCalibre, canonicalOllama)...)
	violations = append(violations, scanGoDocstringForTags(t, filepath.Join(repoRoot, "cmd", "supervisor", "main.go"), canonicalCalibre, canonicalOllama)...)
	violations = append(violations, scanComposeProductionForTags(t, filepath.Join(repoRoot, "docker", "docker-compose.yml"), canonicalCalibre, canonicalOllama)...)
	violations = append(violations, scanComposeDevDepsForTags(t, filepath.Join(repoRoot, "docker", "docker-compose.dev-deps.yml"), canonicalCalibre, canonicalOllama)...)
	violations = append(violations, scanDependenciesYAMLForTags(t, filepath.Join(repoRoot, "docker", "docker-compose.dependencies.yml"), canonicalCalibre, canonicalOllama)...)
	violations = append(violations, scanDockerfileForTags(t, filepath.Join(repoRoot, "docker", "Dockerfile.supervisor"), canonicalCalibre, canonicalOllama)...)

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"image tag consistency contract violated (canonical: calibre=%q ollama=%q):\n  - %s\n\nFix: bump every drifted location to the canonical tag in internal/supervisor/dockerspecs.go.\nThen run `make check-dep-images` to prove the new tag is reachable on Docker Hub.",
			canonicalCalibre, canonicalOllama, strings.Join(violations, "\n  - "),
		)
	}
}

// readCanonicalImageTags parses dockerspecs.go and extracts the
// defaultCalibreImage / defaultOllamaImage const literals. Failure to
// find both is fatal — every other assertion in the contract depends on
// these as the source of truth.
func readCanonicalImageTags(t *testing.T, repoRoot string) (string, string) {
	t.Helper()

	specsPath := filepath.Join(repoRoot, "internal", "supervisor", "dockerspecs.go")
	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, specsPath, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", specsPath, err)
	}

	var calibreTag, ollamaTag string
	for _, decl := range fileAST.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Names) == 0 || len(vs.Values) == 0 {
				continue
			}
			for i, name := range vs.Names {
				if name == nil || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				unquoted, err := strconv.Unquote(lit.Value)
				if err != nil {
					continue
				}
				switch name.Name {
				case "defaultCalibreImage":
					calibreTag = unquoted
				case "defaultOllamaImage":
					ollamaTag = unquoted
				}
			}
		}
	}
	return calibreTag, ollamaTag
}

// scanGoDocstringForTags asserts every linuxserver/calibre:* and
// ollama/ollama:* literal in path's tokens matches the canonical pair.
// The check runs over the raw file contents (not just doc comments)
// because docstring drift typically touches a `// ...` line embedded in
// the file's preamble; restricting to ast.CommentGroups would miss a
// case where the tag appears in a string literal too. The match
// criterion is exact: any `linuxserver/calibre:<tag>` substring whose
// tag differs from the canonical tag is flagged.
func scanGoDocstringForTags(t *testing.T, path, canonicalCalibre, canonicalOllama string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q): %v", path, err)
	}
	return findTagDrifts(string(data), path, canonicalCalibre, canonicalOllama)
}

// scanDockerfileForTags asserts every linuxserver/calibre:* and
// ollama/ollama:* literal in path's bytes matches the canonical pair.
// The Dockerfile is treated as plain text — the substring scanner used
// for Go docstrings is precise enough for ENV stanza values, and a
// dedicated Dockerfile parser would add a dependency for one anchor.
// This anchor exists because the image's baked ENV defaults are the
// authoritative tags whenever the supervisor image is run without
// compose env-overrides (e.g. a bare `docker run`); a stale default
// here re-exposes the May 2026 outage's surface area.
func scanDockerfileForTags(t *testing.T, path, canonicalCalibre, canonicalOllama string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q): %v", path, err)
	}
	return findTagDrifts(string(data), path, canonicalCalibre, canonicalOllama)
}

// scanComposeProductionForTags walks docker-compose.yml as a generic
// map[string]any and asserts the supervisor's env-defaults plus the
// standalone ollama service `image:` all reference the canonical tags.
//
// We do NOT parse the `${VAR:-default}` literal — yaml.v3 hands the
// whole string back as one scalar, and a substring match against the
// canonical tag is precise enough. The exact-match test catches a
// half-bump where someone updated the env-default but not the
// standalone block (or vice versa).
func scanComposeProductionForTags(t *testing.T, path, canonicalCalibre, canonicalOllama string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q): %v", path, err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal(%q): %v", path, err)
	}

	out := make([]string, 0)
	out = append(out, findTagDrifts(string(data), path, canonicalCalibre, canonicalOllama)...)

	// Defense in depth: walk the typed structure and assert the
	// SUPERVISOR_IMAGE_* env keys carry the canonical tags. A line-based
	// scan above already caught the literal mismatch; the typed walk
	// catches an exotic case where a YAML anchor or merge key smuggles a
	// stale value into the resolved env block at parse time.
	services, _ := doc["services"].(map[string]any)
	if services != nil {
		out = append(out, assertSupervisorImageEnv(services, "lit-ledger-supervisor", path, canonicalCalibre, canonicalOllama)...)
	}
	return out
}

// scanComposeDevDepsForTags is the dev-deps mirror of
// scanComposeProductionForTags. Service name differs
// (lit-ledger-supervisor-dev) but the env-key shape is identical.
func scanComposeDevDepsForTags(t *testing.T, path, canonicalCalibre, canonicalOllama string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q): %v", path, err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal(%q): %v", path, err)
	}

	out := make([]string, 0)
	out = append(out, findTagDrifts(string(data), path, canonicalCalibre, canonicalOllama)...)
	services, _ := doc["services"].(map[string]any)
	if services != nil {
		out = append(out, assertSupervisorImageEnv(services, "lit-ledger-supervisor-dev", path, canonicalCalibre, canonicalOllama)...)
	}
	return out
}

// scanDependenciesYAMLForTags walks docker/docker-compose.dependencies.yml's
// services map and asserts services.calibre.image == canonicalCalibre
// and services.ollama.image == canonicalOllama. A typed-walk failure
// here is the most operationally meaningful: this file is the
// manual-deploy path's source of truth and a drift means a manual
// `docker compose -f docker/docker-compose.dependencies.yml up` would
// pull a different tag than the supervisor's auto-host path.
func scanDependenciesYAMLForTags(t *testing.T, path, canonicalCalibre, canonicalOllama string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q): %v", path, err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal(%q): %v", path, err)
	}

	out := make([]string, 0)
	services, ok := doc["services"].(map[string]any)
	if !ok {
		out = append(out, path+": missing top-level services: map")
		return out
	}
	check := func(svcName, want string) {
		svc, ok := services[svcName].(map[string]any)
		if !ok {
			out = append(out, path+": missing services."+svcName+" block")
			return
		}
		got, _ := svc["image"].(string)
		if got != want {
			out = append(out, path+": services."+svcName+".image = "+strconv.Quote(got)+" (want "+strconv.Quote(want)+")")
		}
	}
	check("calibre", canonicalCalibre)
	check("ollama", canonicalOllama)
	return out
}

// assertSupervisorImageEnv inspects services[svcName].environment.{
// SUPERVISOR_IMAGE_CALIBRE,SUPERVISOR_IMAGE_OLLAMA} and reports any
// scalar whose value is not byte-identical to either the bare canonical
// tag or the canonical `${ENV:-tag}` interpolation form. Substring
// matching is rejected here — the canonical mutation a half-bump
// produces is a TRAILING typo (`...9.7.0-bad`) that a substring check
// would silently accept, defeating the point of the contract.
func assertSupervisorImageEnv(services map[string]any, svcName, path, canonicalCalibre, canonicalOllama string) []string {
	out := make([]string, 0)
	svc, ok := services[svcName].(map[string]any)
	if !ok {
		return out
	}
	env, ok := svc["environment"].(map[string]any)
	if !ok {
		return out
	}
	checkEnv := func(envKey, want string) {
		raw, ok := env[envKey].(string)
		if !ok {
			out = append(out, path+": services."+svcName+".environment."+envKey+" missing or non-string")
			return
		}
		expected := "${" + envKey + ":-" + want + "}"
		if raw != expected && raw != want {
			out = append(out, path+": services."+svcName+".environment."+envKey+" = "+strconv.Quote(raw)+", want exactly "+strconv.Quote(expected)+" or "+strconv.Quote(want))
		}
	}
	checkEnv("SUPERVISOR_IMAGE_CALIBRE", canonicalCalibre)
	checkEnv("SUPERVISOR_IMAGE_OLLAMA", canonicalOllama)
	return out
}

// findTagDrifts walks the raw file contents looking for substrings of
// the form "linuxserver/calibre:<tag>" and "ollama/ollama:<tag>", and
// flags any whose tag differs from the canonical pair. Line numbers are
// computed by counting newlines through the match offset so the failure
// message can pinpoint the drifted line. The substring approach
// tolerates both quoted YAML scalars and Go string literals without
// needing to parse each format.
func findTagDrifts(content, path, canonicalCalibre, canonicalOllama string) []string {
	out := make([]string, 0)
	out = append(out, findRefDrifts(content, path, "linuxserver/calibre:", canonicalCalibre)...)
	out = append(out, findRefDrifts(content, path, "ollama/ollama:", canonicalOllama)...)
	out = append(out, findProseDrifts(content, path, "linuxserver/calibre", canonicalCalibre)...)
	out = append(out, findProseDrifts(content, path, "ollama/ollama", canonicalOllama)...)
	return out
}

// findProseDrifts catches the operator-facing `repo tag` spelling used in the
// "keep in lockstep with ..." comments above each dependencies.yml service.
// findRefDrifts only sees the deployable `repo:tag` form, so a bump that
// updated `image:` but not the comment directly above it left a stale version
// sitting next to the instruction telling the reader it is authoritative.
//
// Only a token starting with a digit is treated as a version, so ordinary
// prose ("the linuxserver/calibre image") is not misread as a drifted tag.
func findProseDrifts(content, path, repo, want string) []string {
	wantTag, ok := strings.CutPrefix(want, repo+":")
	if !ok {
		return []string{path + ": canonical image " + strconv.Quote(want) + " does not use repository " + strconv.Quote(repo)}
	}

	out := make([]string, 0)
	prefix := repo + " "
	idx := 0
	for {
		hit := strings.Index(content[idx:], prefix)
		if hit < 0 {
			break
		}
		absStart := idx + hit
		tagStart := absStart + len(prefix)
		idx = tagStart
		if tagStart >= len(content) || content[tagStart] < '0' || content[tagStart] > '9' {
			continue
		}
		tagEnd := tagStart
		for tagEnd < len(content) && isProseTagByte(content[tagEnd]) {
			tagEnd++
		}
		got := content[tagStart:tagEnd]
		idx = tagEnd
		if got != wantTag {
			line := 1 + strings.Count(content[:absStart], "\n")
			out = append(out, path+":"+strconv.Itoa(line)+": found "+strconv.Quote(repo+" "+got)+" (want "+strconv.Quote(repo+" "+wantTag)+")")
		}
	}
	return out
}

func isProseTagByte(c byte) bool {
	switch {
	case c >= '0' && c <= '9', c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		return true
	case c == '.' || c == '_' || c == '-':
		return true
	default:
		return false
	}
}

// findRefDrifts is the per-prefix worker for findTagDrifts. It walks
// every occurrence of repoPrefix in content, parses the trailing tag
// segment up to the first whitespace / quote / closing brace / `}` /
// newline, and emits a violation if the assembled `repoPrefix+tag` does
// not equal want. The terminator set is conservative (covers Go string
// literals, YAML scalar quotes, and the `${VAR:-tag}` interpolation
// closer) but accepts that a hand-rolled exotic embedding could slip
// past — the assertSupervisorImageEnv typed-walk above is the
// belt-and-suspenders.
func findRefDrifts(content, path, repoPrefix, want string) []string {
	out := make([]string, 0)
	idx := 0
	for {
		hit := strings.Index(content[idx:], repoPrefix)
		if hit < 0 {
			break
		}
		absStart := idx + hit
		tagStart := absStart + len(repoPrefix)
		tagEnd := tagStart
		for tagEnd < len(content) {
			c := content[tagEnd]
			// `]` closes a Markdown link tail or compose-list scalar; `;`
			// closes Go statement-style embeddings (e.g. `image:tag;`).
			// Without these in the terminator set, those embeddings would
			// swallow the rest of the line and a real drift would be
			// reported with a malformed `got` substring.
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '"' || c == '\'' || c == '}' || c == ',' || c == ')' || c == ']' || c == ';' {
				break
			}
			tagEnd++
		}
		got := content[absStart:tagEnd]
		if got != want {
			line := 1 + strings.Count(content[:absStart], "\n")
			out = append(out, path+":"+strconv.Itoa(line)+": found "+strconv.Quote(got)+" (want "+strconv.Quote(want)+")")
		}
		idx = tagEnd
	}
	return out
}

// The scanners are the contract: if they cannot see a drifted tag, the contract
// reports green while an anchor rots. Both spellings get direct coverage.
//
// The tags below are synthetic fixtures, deliberately unrelated to the real
// pinned versions, so a repo-wide grep for a real tag never lands here.
func TestFindTagDriftsDetectsBothSpellings(t *testing.T) {
	t.Parallel()

	const (
		canonicalCalibre = "linuxserver/calibre:1.0.0"
		canonicalOllama  = "ollama/ollama:2.0.0"
	)

	tests := []struct {
		name        string
		content     string
		wantDrifts  int
		wantContain string
	}{
		{
			name:    "canonical repo:tag references are clean",
			content: "image: " + canonicalCalibre + "\nimage: " + canonicalOllama + "\n",
		},
		{
			name:    "canonical prose references are clean",
			content: "# linuxserver/calibre 1.0.0 — keep in lockstep\n# ollama/ollama 2.0.0 — keep in lockstep\n",
		},
		{
			name:        "drifted repo:tag reference is flagged",
			content:     "image: linuxserver/calibre:0.9.0\nimage: " + canonicalOllama + "\n",
			wantDrifts:  1,
			wantContain: "linuxserver/calibre:0.9.0",
		},
		{
			name:        "drifted prose reference is flagged",
			content:     "# linuxserver/calibre 0.9.0 — keep in lockstep\nimage: " + canonicalCalibre + "\nimage: " + canonicalOllama + "\n",
			wantDrifts:  1,
			wantContain: "linuxserver/calibre 0.9.0",
		},
		{
			name:        "drifted ollama prose reference is flagged",
			content:     "# ollama/ollama 1.9.0 — keep in lockstep\nimage: " + canonicalCalibre + "\nimage: " + canonicalOllama + "\n",
			wantDrifts:  1,
			wantContain: "ollama/ollama 1.9.0",
		},
		{
			name:    "non-version prose mentions are not tags",
			content: "the linuxserver/calibre image and the ollama/ollama image\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := findTagDrifts(tc.content, "fixture.yml", canonicalCalibre, canonicalOllama)
			if len(got) != tc.wantDrifts {
				t.Fatalf("findTagDrifts() = %v, want %d drift(s)", got, tc.wantDrifts)
			}
			if tc.wantContain != "" && !strings.Contains(strings.Join(got, "\n"), tc.wantContain) {
				t.Fatalf("findTagDrifts() = %v, want a drift naming %q", got, tc.wantContain)
			}
		})
	}
}
