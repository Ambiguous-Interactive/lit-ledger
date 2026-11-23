// Package docker hosts the docker-compose contract tests. These are pure
// YAML parses — no docker daemon required — so they run in every CI job and
// fail fast on a regression in the supervisor sidecar's wiring.
//
// Companion to scripts/lint-runtime-gid-shared.sh and
// scripts/lint-no-docker-socket-in-main.sh: where those scripts protect
// individual invariants in shell, this file pins down the cross-file
// supervisor topology in Go so refactors that touch multiple stanzas at
// once still trip the contract.
//
// Specifically asserted:
//
//  1. The named docker volume `supervisor-socket` exists at the top level.
//     Without it both services would fail to start (no anonymous fallback).
//  2. `services.lit-ledger.build.args.RUNTIME_GID` equals
//     `services.lit-ledger-supervisor.build.args.RUNTIME_GID`. A drift here
//     reproduces the bug documented in CHANGELOG.md and the runbook lines
//     in docker-compose.yml: the supervisor chowns /run/lit-ledger to its
//     RUNTIME_GID and the main image's appuser must share that gid to dial
//     the socket. lint-runtime-gid-shared.sh asserts this from the shell
//     side; this test gives the Go side a unit-test signal too. The
//     comparison is *literal*: both sides MUST spell the value as the
//     canonical form `${RUNTIME_GID:-1100}` (or both as bare `1100` etc.).
//     Asserting a literal match avoids reimplementing compose's env-var
//     interpolation; if operators want different default forms across
//     services we want to reject that early.
//  3. `services.lit-ledger-supervisor.environment.SUPERVISOR_SOCKET_PATH`
//     equals `/run/lit-ledger/supervisor.sock`. The main image hardcodes
//     the same path; if either side drifts the connect call fails.
//  4. `services.lit-ledger.environment.SUPERVISOR_SOCKET_PATH` equals
//     the same canonical path. The main image *reads* this env to find
//     the socket; if it drifts from the supervisor side, the dial fails.
//  5. Both services mount the `supervisor-socket` named volume at
//     `/run/lit-ledger`. If either side mounts a different path or omits
//     the mount entirely the socket is unreachable.
//  6. Top-level `name: lit-ledger` is set so compose resource prefixes
//     (volume names, network names, default container names) are stable
//     across invocation cwds. Without it `lit-ledger_supervisor-socket`
//     becomes `<cwd>_supervisor-socket` and operator tooling that hard-codes
//     the canonical name (scripts/supervisor-doctor.sh, supervisor-reset.sh,
//     internal/supervisor/compose_socket_integration_test.go) silently
//     no-ops.
package docker

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// composeFile loads docker/docker-compose.yml relative to the package, not
// the cwd: the package may be invoked with go test from anywhere in the
// module tree and we want the test to be hermetic.
func composeFilePath(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("runtime.Caller(0) failed; cannot locate package directory")
	}
	return filepath.Join(filepath.Dir(thisFile), "docker-compose.yml")
}

// parseCompose reads the compose YAML into a generic map. Using
// `map[string]any` rather than typed structs is deliberate: compose schemas
// evolve and we do not want a future field addition to be a parse error.
// The asserts below traverse the map by key, which fails LOUDLY if the
// shape changes in an incompatible way.
func parseCompose(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parsing %s: %v", path, err)
	}
	return doc
}

// asMap narrows an `any` to a string-keyed map without panicking — yaml.v3
// decodes mapping nodes as map[string]any when the destination is map[string]any,
// so the type assertion is the standard pattern, but we want a useful test
// failure message instead of a panic.
func asMap(t *testing.T, label string, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s: expected mapping, got %T", label, v)
	}
	return m
}

// asString narrows an `any` to a string. yaml.v3 hands quoted scalars back
// as strings, but unquoted integers come through as int and unquoted bools
// as bool; we coerce the small set of scalar types that legitimately appear
// in compose `build.args` / `environment` blocks so the contract tolerates
// both `RUNTIME_GID: "1100"` and `RUNTIME_GID: 1100` (operators write either).
func asString(t *testing.T, label string, v any) string {
	t.Helper()
	switch s := v.(type) {
	case string:
		return s
	case int:
		return strconv.FormatInt(int64(s), 10)
	case int64:
		return strconv.FormatInt(s, 10)
	case float64:
		// yaml.v3 only produces a float for unquoted decimals; gids are
		// always integers in practice, so the int64 cast is lossless. The
		// trailing-zero strip handles "1100.0" → "1100".
		return strconv.FormatFloat(s, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(s)
	default:
		t.Fatalf("%s: expected scalar, got %T (%v)", label, v, v)
		return ""
	}
}

// requireService returns the named service mapping from the compose document
// or fails the test with a remediation message identifying which side of
// the contract is broken. Callers pass a brief reason ("supervisor build
// args contract") so a single failure makes the broken invariant obvious.
func requireService(t *testing.T, doc map[string]any, name, reason string) map[string]any {
	t.Helper()
	servicesRaw, ok := doc["services"]
	if !ok {
		t.Fatalf("%s — top-level `services:` key missing from docker-compose.yml", reason)
	}
	services := asMap(t, "services", servicesRaw)
	svcRaw, ok := services[name]
	if !ok {
		t.Fatalf("%s — service `%s` missing from docker-compose.yml", reason, name)
	}
	return asMap(t, "services."+name, svcRaw)
}

// extractBuildArg returns the value of build.args.<key> on the named service,
// failing the test with a focused message if any segment is missing.
func extractBuildArg(t *testing.T, svc map[string]any, svcName, key string) string {
	t.Helper()
	buildRaw, ok := svc["build"]
	if !ok {
		t.Fatalf("services.%s.build missing — every lit-ledger* service is built locally; pinning RUNTIME_GID requires a build.args block", svcName)
	}
	build := asMap(t, "services."+svcName+".build", buildRaw)
	argsRaw, ok := build["args"]
	if !ok {
		t.Fatalf("services.%s.build.args missing — RUNTIME_GID is a build-time arg, not an environment variable", svcName)
	}
	args := asMap(t, "services."+svcName+".build.args", argsRaw)
	v, ok := args[key]
	if !ok {
		t.Fatalf("services.%s.build.args.%s missing", svcName, key)
	}
	return asString(t, "services."+svcName+".build.args."+key, v)
}

// extractEnv returns the value of environment.<key> on the named service.
// docker-compose accepts both list-of-"K=V" and map-of-K-to-V forms; we
// support both. The compose file in this repo uses the map form.
func extractEnv(t *testing.T, svc map[string]any, svcName, key string) (string, bool) {
	t.Helper()
	envRaw, ok := svc["environment"]
	if !ok {
		return "", false
	}
	switch e := envRaw.(type) {
	case map[string]any:
		v, ok := e[key]
		if !ok {
			return "", false
		}
		return asString(t, "services."+svcName+".environment."+key, v), true
	case []any:
		for _, item := range e {
			s, ok := item.(string)
			if !ok {
				continue
			}
			if before, after, found := strings.Cut(s, "="); found && before == key {
				return after, true
			}
		}
		return "", false
	default:
		t.Fatalf("services.%s.environment: unexpected type %T", svcName, envRaw)
		return "", false
	}
}

// volumeMountedAt scans services.<svc>.volumes for any short-form entry
// `<source>:<target>[:opts]` whose target equals targetPath and whose
// source equals the named volume. It accepts both string-form ("vol:/path")
// and map-form (`type: volume / source: vol / target: /path`) entries to
// stay robust as the compose file evolves.
func volumeMountedAt(svc map[string]any, sourceName, targetPath string) bool {
	volsRaw, ok := svc["volumes"]
	if !ok {
		return false
	}
	vols, ok := volsRaw.([]any)
	if !ok {
		return false
	}
	for _, v := range vols {
		switch entry := v.(type) {
		case string:
			// short-form: "src:/dst[:opts]"
			parts := strings.SplitN(entry, ":", 3)
			if len(parts) < 2 {
				continue
			}
			if parts[0] == sourceName && parts[1] == targetPath {
				return true
			}
		case map[string]any:
			src, _ := entry["source"].(string)
			tgt, _ := entry["target"].(string)
			if src == sourceName && tgt == targetPath {
				return true
			}
		}
	}
	return false
}

func TestSupervisorComposeContract(t *testing.T) {
	t.Parallel()
	path := composeFilePath(t)
	doc := parseCompose(t, path)

	// 1. Named volume `supervisor-socket` exists.
	t.Run("supervisor-socket volume declared", func(t *testing.T) {
		t.Parallel()
		volsRaw, ok := doc["volumes"]
		if !ok {
			t.Fatalf("docker-compose.yml has no top-level `volumes:` key — supervisor-socket cannot be a named volume")
		}
		vols := asMap(t, "volumes", volsRaw)
		if _, ok := vols["supervisor-socket"]; !ok {
			t.Fatalf("volumes.supervisor-socket is not declared — fix docker-compose.yml: add `supervisor-socket:` under top-level `volumes:` (the supervisor binds /run/lit-ledger/supervisor.sock here)")
		}
	})

	// 2. RUNTIME_GID build args match across services.
	//
	// We require *literal* equality of the YAML scalars rather than resolving
	// `${RUNTIME_GID:-1100}` interpolation ourselves. Two reasons:
	//   - Reimplementing compose's env-var interpolation is its own bug
	//     surface; we'd be testing the test, not the contract.
	//   - If one service spells the value `${RUNTIME_GID:-1100}` and the
	//     other spells it as bare `1100`, an operator changing the host
	//     env would silently desync the two — exactly the failure this
	//     contract exists to prevent. Forcing literal equality catches it.
	t.Run("RUNTIME_GID matches across services", func(t *testing.T) {
		t.Parallel()
		main := requireService(t, doc, "lit-ledger", "RUNTIME_GID build-arg contract")
		sup := requireService(t, doc, "lit-ledger-supervisor", "RUNTIME_GID build-arg contract")
		mainGID := extractBuildArg(t, main, "lit-ledger", "RUNTIME_GID")
		supGID := extractBuildArg(t, sup, "lit-ledger-supervisor", "RUNTIME_GID")
		if mainGID != supGID {
			t.Fatalf("RUNTIME_GID mismatch — supervisor=%q, main=%q — fix docker-compose.yml build args so both services receive the same RUNTIME_GID literal (the supervisor chowns /run/lit-ledger to this gid; the main container's appuser must share it to reach the socket)", supGID, mainGID)
		}
	})

	// 3. SUPERVISOR_SOCKET_PATH on the supervisor service equals the canonical path.
	t.Run("SUPERVISOR_SOCKET_PATH canonical on supervisor", func(t *testing.T) {
		t.Parallel()
		const want = "/run/lit-ledger/supervisor.sock"
		sup := requireService(t, doc, "lit-ledger-supervisor", "SUPERVISOR_SOCKET_PATH contract")
		got, ok := extractEnv(t, sup, "lit-ledger-supervisor", "SUPERVISOR_SOCKET_PATH")
		if !ok {
			t.Fatalf("services.lit-ledger-supervisor.environment.SUPERVISOR_SOCKET_PATH missing — set it to %q so the supervisor binds the socket where the main image expects to find it", want)
		}
		if got != want {
			t.Fatalf("SUPERVISOR_SOCKET_PATH mismatch — supervisor=%q, expected=%q — fix docker-compose.yml", got, want)
		}
	})

	// 3b. SUPERVISOR_SOCKET_PATH on the lit-ledger main service equals the
	// same canonical path. The main image reads this env to find the socket;
	// any drift from the supervisor side breaks the dial. Asserting both
	// sides explicitly (rather than only one + a runtime check) keeps the
	// contract failure mode local to this test.
	t.Run("SUPERVISOR_SOCKET_PATH canonical on lit-ledger main", func(t *testing.T) {
		t.Parallel()
		const want = "/run/lit-ledger/supervisor.sock"
		main := requireService(t, doc, "lit-ledger", "SUPERVISOR_SOCKET_PATH contract (main)")
		got, ok := extractEnv(t, main, "lit-ledger", "SUPERVISOR_SOCKET_PATH")
		if !ok {
			t.Fatalf("services.lit-ledger.environment.SUPERVISOR_SOCKET_PATH missing — set it to %q so the main app dials the socket where the supervisor binds it", want)
		}
		if got != want {
			t.Fatalf("SUPERVISOR_SOCKET_PATH mismatch on main — got=%q, expected=%q — fix docker-compose.yml", got, want)
		}
	})

	// 3c. Production compose must keep strict socket-dir chmod policy.
	// Missing and empty are accepted for backward compatibility (strict
	// default). Any non-empty value must be strict (trimmed,
	// case-insensitive) and all other values fail closed.
	t.Run("SUPERVISOR_SOCKET_DIR_CHMOD_POLICY strict-or-empty on supervisor", func(t *testing.T) {
		t.Parallel()
		sup := requireService(t, doc, "lit-ledger-supervisor", "SUPERVISOR_SOCKET_DIR_CHMOD_POLICY production strictness contract")
		got, ok := extractEnv(t, sup, "lit-ledger-supervisor", "SUPERVISOR_SOCKET_DIR_CHMOD_POLICY")
		if !ok {
			return
		}
		normalized := strings.TrimSpace(got)
		if normalized == "" || strings.EqualFold(normalized, "strict") {
			return
		}
		t.Fatalf("services.lit-ledger-supervisor.environment.SUPERVISOR_SOCKET_DIR_CHMOD_POLICY=%q is invalid for production — allowed values are: omitted, empty, or strict (case-insensitive)", got)
	})

	// 4. Both services mount the supervisor-socket named volume at /run/lit-ledger.
	t.Run("supervisor-socket mounted on both services", func(t *testing.T) {
		t.Parallel()
		const target = "/run/lit-ledger"
		main := requireService(t, doc, "lit-ledger", "supervisor-socket mount contract")
		sup := requireService(t, doc, "lit-ledger-supervisor", "supervisor-socket mount contract")
		if !volumeMountedAt(main, "supervisor-socket", target) {
			t.Fatalf("services.lit-ledger.volumes does not mount the `supervisor-socket` named volume at %s — without this mount the main image cannot dial the unix socket; fix docker-compose.yml", target)
		}
		if !volumeMountedAt(sup, "supervisor-socket", target) {
			t.Fatalf("services.lit-ledger-supervisor.volumes does not mount the `supervisor-socket` named volume at %s — without this mount the supervisor cannot create the socket where the main image expects it; fix docker-compose.yml", target)
		}
	})

	// 5. Top-level `name: lit-ledger` is set so the compose project name is
	// stable regardless of cwd. Without it the named volume becomes
	// "<cwd>_supervisor-socket" — operator scripts hard-code
	// "lit-ledger_supervisor-socket" so a missing project name silently
	// no-ops `docker volume rm` in scripts/supervisor-reset.sh.
	t.Run("top-level project name pinned", func(t *testing.T) {
		t.Parallel()
		const want = "lit-ledger"
		nameRaw, ok := doc["name"]
		if !ok {
			t.Fatalf("docker-compose.yml has no top-level `name:` — add `name: %s` so resource prefixes are stable across invocation cwds (operator scripts depend on the canonical `%s_supervisor-socket` volume name)", want, want)
		}
		got := asString(t, "name", nameRaw)
		if got != want {
			t.Fatalf("top-level name mismatch — got=%q, expected=%q — fix docker-compose.yml", got, want)
		}
	})
}

// TestProductionComposeHostPathEnvs pins the production-side dep-storage
// contract. Calibre MUST stay on a repo-backed host bind, while Ollama MUST
// default to named-volume storage so mutable runtime state stays out of git.
func TestProductionComposeHostPathEnvs(t *testing.T) {
	t.Parallel()

	path := composeFilePath(t)
	doc := parseCompose(t, path)
	sup := requireService(t, doc, "lit-ledger-supervisor", "production host-path env contract")

	t.Run("calibre config host path stays repo-backed", func(t *testing.T) {
		t.Parallel()
		got, ok := extractEnv(t, sup, "lit-ledger-supervisor", "SUPERVISOR_CALIBRE_CONFIG_HOST_PATH")
		if !ok {
			t.Fatalf("services.lit-ledger-supervisor.environment.SUPERVISOR_CALIBRE_CONFIG_HOST_PATH missing")
		}
		const want = "${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-${LIT_LEDGER_REPO_ROOT:-${PWD}}/data/calibre-config}"
		if got != want {
			t.Fatalf("SUPERVISOR_CALIBRE_CONFIG_HOST_PATH=%q, want %q", got, want)
		}
		if strings.HasPrefix(got, "/var/lib/lit-ledger/") {
			t.Fatalf("SUPERVISOR_CALIBRE_CONFIG_HOST_PATH=%q points at the supervisor's in-container view", got)
		}
	})

	t.Run("ollama uses named volume storage by default", func(t *testing.T) {
		t.Parallel()
		mode, ok := extractEnv(t, sup, "lit-ledger-supervisor", "SUPERVISOR_OLLAMA_STORAGE_MODE")
		if !ok {
			t.Fatalf("services.lit-ledger-supervisor.environment.SUPERVISOR_OLLAMA_STORAGE_MODE missing")
		}
		if mode != "volume" {
			t.Fatalf("SUPERVISOR_OLLAMA_STORAGE_MODE=%q, want volume", mode)
		}
		volumeName, ok := extractEnv(t, sup, "lit-ledger-supervisor", "SUPERVISOR_OLLAMA_DATA_VOLUME_NAME")
		if !ok {
			t.Fatalf("services.lit-ledger-supervisor.environment.SUPERVISOR_OLLAMA_DATA_VOLUME_NAME missing")
		}
		if volumeName != "ollama-data" {
			t.Fatalf("SUPERVISOR_OLLAMA_DATA_VOLUME_NAME=%q, want ollama-data", volumeName)
		}
	})
}

// TestProductionComposeAppDataNamedVolume pins the host ./data → `app-data`
// named-volume cutover that fixes the appuser-unwritable crash-loop documented
// in CHANGELOG.md. It asserts three coupled facts:
//
//  1. The lit-ledger service mounts the `app-data` named volume at /app/data
//     (NOT a host bind). Docker seeds the fresh volume from the image's
//     /app/data dir, which the Dockerfile chowns to appuser, so it is writable
//     by the non-root user with zero operator config.
//  2. `app-data` is declared under the top-level `volumes:` block — without it
//     compose would reject the mount above.
//  3. The OLD host ./data bind at /app/data is gone. volumeMountedAt splits on
//     ':', so a '${VAR:-..}' source can never match its splitter (that negative
//     check would be dead code); the absence is therefore asserted via a
//     literal-substring check on the raw compose text, matching how
//     TestComposeRepoRootBindsAreCwdIndependent does forbidden-substring checks.
func TestProductionComposeAppDataNamedVolume(t *testing.T) {
	t.Parallel()

	path := composeFilePath(t)
	doc := parseCompose(t, path)

	t.Run("lit-ledger mounts app-data named volume at /app/data", func(t *testing.T) {
		t.Parallel()
		const target = "/app/data"
		main := requireService(t, doc, "lit-ledger", "app-data named-volume mount contract")
		if !volumeMountedAt(main, "app-data", target) {
			t.Fatalf("services.lit-ledger.volumes does not mount the `app-data` named volume at %s — app data must live in the named volume (writable by the non-root appuser with no operator config), not a host ./data bind; fix docker-compose.yml", target)
		}
	})

	t.Run("app-data declared under top-level volumes", func(t *testing.T) {
		t.Parallel()
		volsRaw, ok := doc["volumes"]
		if !ok {
			t.Fatalf("docker-compose.yml has no top-level `volumes:` key — app-data cannot be a named volume")
		}
		vols := asMap(t, "volumes", volsRaw)
		if _, ok := vols["app-data"]; !ok {
			t.Fatalf("volumes.app-data is not declared — fix docker-compose.yml: add `app-data:` under top-level `volumes:` (the lit-ledger service mounts it at /app/data)")
		}
	})

	t.Run("old host ./data bind at /app/data is gone", func(t *testing.T) {
		t.Parallel()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		const oldHostBind = "${LIT_LEDGER_REPO_ROOT:-..}/data:/app/data"
		if strings.Contains(string(data), oldHostBind) {
			t.Fatalf("docker-compose.yml still contains the old host ./data bind %q — that re-introduces the appuser-unwritable crash-loop the `app-data` named volume fixes; fix docker-compose.yml", oldHostBind)
		}
	})
}

func TestComposeRepoRootBindsAreCwdIndependent(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name      string
		path      string
		forbidden []string
		required  []string
	}{
		{
			name: "production compose",
			path: composeFilePath(t),
			forbidden: []string{
				"${PWD}:/host-repo",
				"${PWD}/data:/app/data",
				// App data moved off the host bind to the `app-data` named
				// volume; a host ./data bind at /app/data (in either repo-root
				// or cwd form) re-introduces the appuser-unwritable crash-loop.
				"${LIT_LEDGER_REPO_ROOT:-..}/data:/app/data",
			},
			required: []string{
				"${LIT_LEDGER_REPO_ROOT:-..}:/host-repo",
				// App data is now the `app-data` named volume, not a host bind.
				"app-data:/app/data",
				"${LIT_LEDGER_REPO_ROOT:-${PWD}}/data/calibre-config",
			},
		},
		{
			name: "standalone dependencies compose",
			path: filepath.Join(filepath.Dir(composeFilePath(t)), "docker-compose.dependencies.yml"),
			forbidden: []string{
				"${PWD}:/host-repo",
				"${PWD}/data/calibre-config:/config",
			},
			required: []string{
				"${LIT_LEDGER_REPO_ROOT:-..}:/host-repo",
				"${LIT_LEDGER_REPO_ROOT:-..}/data/calibre-config:/config",
			},
		},
		{
			name: "dev deps compose",
			path: filepath.Join(filepath.Dir(composeFilePath(t)), "docker-compose.dev-deps.yml"),
			forbidden: []string{
				"${PWD}:/host-repo",
				"${PWD}/.dev/run:/run/lit-ledger",
				"${PWD}/data/calibre-config",
			},
			required: []string{
				"${LIT_LEDGER_REPO_ROOT}:/host-repo",
				"${LIT_LEDGER_REPO_ROOT}/.dev/run:/run/lit-ledger",
			},
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(tc.path)
			if err != nil {
				t.Fatalf("reading %s: %v", tc.path, err)
			}
			content := string(data)
			for _, forbidden := range tc.forbidden {
				if strings.Contains(content, forbidden) {
					t.Fatalf("%s contains cwd-sensitive repo-root bind %q; use LIT_LEDGER_REPO_ROOT with a compose-file-relative fallback instead", tc.path, forbidden)
				}
			}
			for _, required := range tc.required {
				if !strings.Contains(content, required) {
					t.Fatalf("%s missing repo-root bind contract %q", tc.path, required)
				}
			}
		})
	}
}

func TestProductionComposeOllamaURLTargetsStandaloneFallback(t *testing.T) {
	t.Parallel()

	path := composeFilePath(t)
	doc := parseCompose(t, path)
	main := requireService(t, doc, "lit-ledger", "production Ollama URL contract")
	got, ok := extractEnv(t, main, "lit-ledger", "OLLAMA_URL")
	if !ok {
		t.Fatalf("services.lit-ledger.environment.OLLAMA_URL missing")
	}
	const want = "http://ollama:11434"
	if got != want {
		t.Fatalf("OLLAMA_URL=%q, want %q so legacy fallback clients target the standalone llm profile without colliding with the supervisor-managed alias", got, want)
	}
}

func TestProductionStandaloneOllamaDoesNotClaimManagedAlias(t *testing.T) {
	t.Parallel()

	path := composeFilePath(t)
	doc := parseCompose(t, path)
	ollama := requireService(t, doc, "ollama", "standalone Ollama DNS contract")
	networksRaw, ok := ollama["networks"]
	if !ok {
		t.Fatalf("services.ollama.networks missing")
	}
	switch networks := networksRaw.(type) {
	case []any:
		for _, network := range networks {
			if asString(t, "services.ollama.networks[]", network) == "lit-ledger-deps" {
				return
			}
		}
		t.Fatalf("services.ollama.networks must include lit-ledger-deps")
	case map[string]any:
		depsRaw, ok := networks["lit-ledger-deps"]
		if !ok {
			t.Fatalf("services.ollama.networks.lit-ledger-deps missing")
		}
		deps := asMap(t, "services.ollama.networks.lit-ledger-deps", depsRaw)
		if aliasesRaw, ok := deps["aliases"]; ok {
			aliases, ok := aliasesRaw.([]any)
			if !ok {
				t.Fatalf("aliases: expected list, got %T", aliasesRaw)
			}
			for _, alias := range aliases {
				if asString(t, "services.ollama.networks.lit-ledger-deps.aliases[]", alias) == "lit-ledger-ollama" {
					t.Fatalf("standalone ollama profile must not claim lit-ledger-ollama; that DNS name belongs only to the supervisor-managed container")
				}
			}
		}
	default:
		t.Fatalf("services.ollama.networks: unexpected type %T", networksRaw)
	}
}
