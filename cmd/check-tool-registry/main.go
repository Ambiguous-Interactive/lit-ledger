// Command check-tool-registry validates the structural invariants of
// scripts/tools/registry.json — the single source of truth consumed by the
// cross-platform tool dispatcher at scripts/tools/tool-dispatch.{sh,ps1}.
//
// The contract tests in scripts/tool-dispatch-contracts.test.sh cover
// the static invariants needed by the dispatcher's external call sites
// (yamllint/actionlint versions, required-platform checksums). This Go
// validator is the schema-level companion that runs as part of the
// runtime contract preflight (`make check-runtime-contracts-early`) and
// fails closed on a malformed entry well before the dispatcher would
// produce a confusing runtime error.
//
// Validation rules:
//
//	For every github-binary tool:
//	  - repo is "<owner>/<name>" (single slash, both non-empty).
//	  - asset_template contains the literal placeholders
//	    "${version}", "${os}", and "${arch}".
//	  - archive_kind_per_os covers linux, darwin, windows.
//	  - binary_name_per_os covers linux, darwin, windows. The Windows
//	    binary name MUST end in ".exe".
//	  - Every checksums key is of the form "<os>_<arch>" (two non-empty
//	    lowercase segments separated by one underscore) and every value
//	    is exactly 64 lowercase hex characters (SHA256).
//	  - The optional asset_arch map renames the dispatcher's arch keys
//	    (386, amd64, arm64, armv6) in asset names only. Each key is one
//	    of those, and each value is a lowercase asset-name segment.
//
//	For every python-module tool:
//	  - module is a non-empty string.
//	  - package matches the canonical "<name>==<version>" pin form
//	    (no version range operators, no wildcard).
//
// Exit codes:
//
//	0  every tool entry passes every rule.
//	1  one or more invariants violated; each violation is printed to
//	   stderr on its own line with a stable "<tool>: <field>: <detail>"
//	   prefix so the offending entry is obvious without re-running.
//
// Invoked via the Makefile target `lint-tool-registry`; wired into
// `check-runtime-contracts-early` so the registry is validated as part
// of every preflight pass.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	defaultRegistryPath = "scripts/tools/registry.json"
	toolName            = "check-tool-registry"
)

// Registry mirrors the on-disk JSON shape just enough to validate it.
// We use map[string]any for the per-tool entry because the schema is
// open-ended on optional fields (`verify_command` etc.) and we want a
// single Go type that survives both python-module and github-binary
// shapes.
type Registry struct {
	Tools map[string]map[string]any `json:"tools"`
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", toolName, err)
		os.Exit(1)
	}
}

// run parses flags, loads the registry, runs every rule, and reports.
// Returns a non-nil error iff at least one rule was violated; the error
// itself carries a short summary, while every individual violation has
// already been printed to stderr so an investigator sees the full list
// without re-running.
func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet(toolName, flag.ContinueOnError)
	fs.SetOutput(stderr)
	registryPath := fs.String("registry", defaultRegistryPath, "path to registry.json to validate")
	if err := fs.Parse(args); err != nil {
		return err
	}

	data, err := os.ReadFile(*registryPath)
	if err != nil {
		return fmt.Errorf("reading registry: %w", err)
	}

	var reg Registry
	if err := json.Unmarshal(data, &reg); err != nil {
		return fmt.Errorf("parsing registry JSON: %w", err)
	}

	violations := validate(reg)
	if len(violations) == 0 {
		if _, err := fmt.Fprintf(stdout, "%s: registry %s OK (%d tool(s) validated)\n",
			toolName, *registryPath, len(reg.Tools)); err != nil {
			return fmt.Errorf("writing success report: %w", err)
		}
		return nil
	}

	for _, v := range violations {
		if _, err := fmt.Fprintln(stderr, v); err != nil {
			return fmt.Errorf("writing validation violation: %w", err)
		}
	}
	return fmt.Errorf("%d invariant violation(s) in %s", len(violations), *registryPath)
}

var (
	repoPattern        = regexp.MustCompile(`^[^/\s]+/[^/\s]+$`)
	checksumKeyPattern = regexp.MustCompile(`^[a-z0-9]+_[a-z0-9]+$`)
	sha256Pattern      = regexp.MustCompile(`^[a-f0-9]{64}$`)
	pythonPkgPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\-]*==[0-9][0-9A-Za-z._\-]*$`)
	assetArchPattern   = regexp.MustCompile(`^[a-z0-9]+$`)
)

// dispatcherArchKeys are the arch names tool-dispatch.{sh,ps1} detect.
var dispatcherArchKeys = []string{"386", "amd64", "arm64", "armv6"}

// validate runs every rule against every tool in the registry and
// returns a deterministic-order slice of human-readable violation
// strings. Each string carries the offending tool name and the field
// that violated the invariant.
func validate(reg Registry) []string {
	var violations []string

	// Iterate over tool names in sorted order so the output is stable
	// across runs (Go map iteration is randomized).
	names := make([]string, 0, len(reg.Tools))
	for name := range reg.Tools {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		entry := reg.Tools[name]
		kindRaw, ok := entry["kind"]
		if !ok {
			violations = append(violations,
				fmt.Sprintf("%s: kind: missing (every tool must declare 'kind')", name))
			continue
		}
		kind, ok := kindRaw.(string)
		if !ok {
			violations = append(violations,
				fmt.Sprintf("%s: kind: not a string (%T)", name, kindRaw))
			continue
		}
		switch kind {
		case "github-binary":
			violations = append(violations, validateGitHubBinary(name, entry)...)
		case "python-module":
			violations = append(violations, validatePythonModule(name, entry)...)
		default:
			violations = append(violations,
				fmt.Sprintf("%s: kind: unknown value %q (expected github-binary or python-module)",
					name, kind))
		}
	}

	return violations
}

func validateGitHubBinary(name string, entry map[string]any) []string {
	var v []string

	repo := stringField(entry, "repo")
	if repo == "" {
		v = append(v, fmt.Sprintf("%s: repo: missing or empty", name))
	} else if !repoPattern.MatchString(repo) {
		v = append(v,
			fmt.Sprintf("%s: repo: %q must match <owner>/<name> (single slash, no whitespace)",
				name, repo))
	}

	template := stringField(entry, "asset_template")
	if template == "" {
		v = append(v, fmt.Sprintf("%s: asset_template: missing or empty", name))
	} else {
		for _, placeholder := range []string{"${version}", "${os}", "${arch}"} {
			if !strings.Contains(template, placeholder) {
				v = append(v,
					fmt.Sprintf("%s: asset_template: %q is missing placeholder %s",
						name, template, placeholder))
			}
		}
	}

	v = append(v, validateAssetArch(name, entry)...)

	requiredOSes := []string{"linux", "darwin", "windows"}

	archive, _ := entry["archive_kind_per_os"].(map[string]any)
	if archive == nil {
		v = append(v, fmt.Sprintf("%s: archive_kind_per_os: missing or not an object", name))
	} else {
		for _, osKey := range requiredOSes {
			if val, ok := archive[osKey]; !ok {
				v = append(v,
					fmt.Sprintf("%s: archive_kind_per_os.%s: missing entry", name, osKey))
			} else if _, ok := val.(string); !ok {
				v = append(v,
					fmt.Sprintf("%s: archive_kind_per_os.%s: not a string (%T)",
						name, osKey, val))
			}
		}
	}

	binaries, _ := entry["binary_name_per_os"].(map[string]any)
	if binaries == nil {
		v = append(v, fmt.Sprintf("%s: binary_name_per_os: missing or not an object", name))
	} else {
		for _, osKey := range requiredOSes {
			raw, ok := binaries[osKey]
			if !ok {
				v = append(v,
					fmt.Sprintf("%s: binary_name_per_os.%s: missing entry", name, osKey))
				continue
			}
			s, ok := raw.(string)
			if !ok {
				v = append(v,
					fmt.Sprintf("%s: binary_name_per_os.%s: not a string (%T)",
						name, osKey, raw))
				continue
			}
			if s == "" {
				v = append(v,
					fmt.Sprintf("%s: binary_name_per_os.%s: empty value", name, osKey))
				continue
			}
			if osKey == "windows" && !strings.HasSuffix(s, ".exe") {
				v = append(v,
					fmt.Sprintf("%s: binary_name_per_os.windows: %q must end in .exe",
						name, s))
			}
		}
	}

	checksums, _ := entry["checksums"].(map[string]any)
	if checksums == nil {
		v = append(v, fmt.Sprintf("%s: checksums: missing or not an object", name))
	} else {
		// Iterate in sorted order so violations are stable.
		keys := make([]string, 0, len(checksums))
		for k := range checksums {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if !checksumKeyPattern.MatchString(k) {
				v = append(v,
					fmt.Sprintf("%s: checksums[%q]: key must match <os>_<arch> (lowercase, single underscore)",
						name, k))
			}
			raw := checksums[k]
			s, ok := raw.(string)
			if !ok {
				v = append(v,
					fmt.Sprintf("%s: checksums[%q]: not a string (%T)", name, k, raw))
				continue
			}
			if !sha256Pattern.MatchString(s) {
				v = append(v,
					fmt.Sprintf("%s: checksums[%q]: %q must be 64 lowercase hex chars (SHA256)",
						name, k, s))
			}
		}
	}

	return v
}

// validateAssetArch checks the optional asset_arch map, which renames a
// dispatcher arch key in the release asset name (gitleaks ships x64, not
// amd64). An unknown key would never be looked up, and an alias holding a
// path separator would change the download URL's path.
func validateAssetArch(name string, entry map[string]any) []string {
	raw, ok := entry["asset_arch"]
	if !ok {
		return nil
	}
	aliases, ok := raw.(map[string]any)
	if !ok {
		return []string{fmt.Sprintf("%s: asset_arch: not an object (%T)", name, raw)}
	}
	keys := make([]string, 0, len(aliases))
	for k := range aliases {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var v []string
	for _, k := range keys {
		if !slices.Contains(dispatcherArchKeys, k) {
			v = append(v, fmt.Sprintf("%s: asset_arch[%q]: key must be one of %s",
				name, k, strings.Join(dispatcherArchKeys, ", ")))
			continue
		}
		alias, ok := aliases[k].(string)
		if !ok {
			v = append(v, fmt.Sprintf("%s: asset_arch[%q]: not a string (%T)", name, k, aliases[k]))
			continue
		}
		if !assetArchPattern.MatchString(alias) {
			v = append(v, fmt.Sprintf("%s: asset_arch[%q]: %q must be a lowercase asset-name segment",
				name, k, alias))
		}
	}
	return v
}

func validatePythonModule(name string, entry map[string]any) []string {
	var v []string

	module := stringField(entry, "module")
	if module == "" {
		v = append(v, fmt.Sprintf("%s: module: missing or empty", name))
	}

	pkg := stringField(entry, "package")
	if pkg == "" {
		v = append(v, fmt.Sprintf("%s: package: missing or empty", name))
		return v
	}

	if !pythonPkgPattern.MatchString(pkg) {
		v = append(v,
			fmt.Sprintf("%s: package: %q must match <name>==<version>", name, pkg))
		return v
	}

	// Cross-check: the <name> half of the package pin must equal the
	// registry key. A drift here usually means the version was bumped
	// but the package name was edited by accident; that would silently
	// install the wrong distribution.
	pkgName := pkg[:strings.Index(pkg, "==")]
	if pkgName != name {
		v = append(v,
			fmt.Sprintf("%s: package: %q has name %q; must equal tool key %q",
				name, pkg, pkgName, name))
	}

	// Cross-check: the version embedded in the package pin must equal
	// the top-level version field so the two never drift apart.
	version := stringField(entry, "version")
	if version != "" {
		expected := name + "==" + version
		if pkg != expected {
			v = append(v,
				fmt.Sprintf("%s: package/version drift: package=%q version=%q (expected package=%q)",
					name, pkg, version, expected))
		}
	}

	return v
}

func stringField(m map[string]any, key string) string {
	raw, ok := m[key]
	if !ok {
		return ""
	}
	s, ok := raw.(string)
	if !ok {
		return ""
	}
	return s
}
