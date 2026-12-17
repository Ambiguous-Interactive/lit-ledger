package docker

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func devDepsComposeFilePath(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("runtime.Caller(0) failed; cannot locate package directory")
	}
	return filepath.Join(filepath.Dir(thisFile), "docker-compose.dev-deps.yml")
}

func bindMountedAt(svc map[string]any, source, target string) bool {
	volsRaw, ok := svc["volumes"]
	if !ok {
		return false
	}
	vols, ok := volsRaw.([]any)
	if !ok {
		return false
	}
	for _, v := range vols {
		s, ok := v.(string)
		if !ok {
			continue
		}
		parts := strings.SplitN(s, ":", 3)
		if len(parts) < 2 {
			continue
		}
		if parts[0] == source && parts[1] == target {
			return true
		}
	}
	return false
}

func TestDevDepsComposeContract(t *testing.T) {
	t.Parallel()

	path := devDepsComposeFilePath(t)
	doc := parseCompose(t, path)
	svc := requireService(t, doc, "lit-ledger-supervisor-dev", "dev-deps supervisor contract")

	t.Run("build args include runtime uid and gid", func(t *testing.T) {
		t.Parallel()
		uid := extractBuildArg(t, svc, "lit-ledger-supervisor-dev", "RUNTIME_UID")
		gid := extractBuildArg(t, svc, "lit-ledger-supervisor-dev", "RUNTIME_GID")
		if uid != "${RUNTIME_UID:-1100}" {
			t.Fatalf("services.lit-ledger-supervisor-dev.build.args.RUNTIME_UID=%q, want ${RUNTIME_UID:-1100}", uid)
		}
		if gid != "${RUNTIME_GID:-1100}" {
			t.Fatalf("services.lit-ledger-supervisor-dev.build.args.RUNTIME_GID=%q, want ${RUNTIME_GID:-1100}", gid)
		}
	})

	t.Run("socket dir bind mount exists", func(t *testing.T) {
		t.Parallel()
		const source = "${LIT_LEDGER_REPO_ROOT}/.dev/run"
		const target = "/run/lit-ledger"
		if !bindMountedAt(svc, source, target) {
			t.Fatalf("services.lit-ledger-supervisor-dev.volumes missing bind mount %s:%s", source, target)
		}
	})

	t.Run("socket dir chmod policy is relaxed", func(t *testing.T) {
		t.Parallel()
		got, ok := extractEnv(t, svc, "lit-ledger-supervisor-dev", "SUPERVISOR_SOCKET_DIR_CHMOD_POLICY")
		if !ok {
			t.Fatalf("services.lit-ledger-supervisor-dev.environment.SUPERVISOR_SOCKET_DIR_CHMOD_POLICY missing")
		}
		if strings.ToLower(strings.TrimSpace(got)) != "relaxed" {
			t.Fatalf("SUPERVISOR_SOCKET_DIR_CHMOD_POLICY=%q, want relaxed", got)
		}
	})

	t.Run("host endpoint mode publishes loopback ports", func(t *testing.T) {
		t.Parallel()
		mode, ok := extractEnv(t, svc, "lit-ledger-supervisor-dev", "SUPERVISOR_ENDPOINT_MODE")
		if !ok {
			t.Fatalf("services.lit-ledger-supervisor-dev.environment.SUPERVISOR_ENDPOINT_MODE missing")
		}
		if strings.TrimSpace(mode) != "${SUPERVISOR_ENDPOINT_MODE:-host}" {
			t.Fatalf("SUPERVISOR_ENDPOINT_MODE=%q, want ${SUPERVISOR_ENDPOINT_MODE:-host} for topology-aware dev.sh runs", mode)
		}
		for key, want := range map[string]string{
			"SUPERVISOR_HOST_BIND_IP":      "${SUPERVISOR_HOST_BIND_IP:-127.0.0.1}",
			"SUPERVISOR_ENDPOINT_HOST":     "${SUPERVISOR_ENDPOINT_HOST:-127.0.0.1}",
			"SUPERVISOR_CALIBRE_HOST_PORT": "${SUPERVISOR_CALIBRE_HOST_PORT:-8181}",
			"SUPERVISOR_OLLAMA_HOST_PORT":  "${SUPERVISOR_OLLAMA_HOST_PORT:-11434}",
		} {
			got, ok := extractEnv(t, svc, "lit-ledger-supervisor-dev", key)
			if !ok {
				t.Fatalf("services.lit-ledger-supervisor-dev.environment.%s missing", key)
			}
			if got != want {
				t.Fatalf("%s=%q, want %q", key, got, want)
			}
		}
	})
}

// TestDevDepsComposeHostPathEnvs pins the post-cutover host-path contract on
// the dev-deps compose file. Both bind env values MUST be rooted at
// ${LIT_LEDGER_REPO_ROOT}/ (the host filesystem path scripts/dev.sh exports
// before invoking compose), and MUST NOT live under /var/lib/lit-ledger/ —
// that prefix is the supervisor's own in-container view, which the host
// docker daemon cannot resolve as a bind source. A regression here is the
// exact "bind source path does not exist" failure mode the cutover fixes.
func TestDevDepsComposeHostPathEnvs(t *testing.T) {
	t.Parallel()

	path := devDepsComposeFilePath(t)
	doc := parseCompose(t, path)
	svc := requireService(t, doc, "lit-ledger-supervisor-dev", "dev-deps host-path env contract")

	for key, wantPrefix := range map[string]string{
		"SUPERVISOR_CALIBRE_CONFIG_HOST_PATH": "${LIT_LEDGER_REPO_ROOT}/data/calibre-config",
		"SUPERVISOR_OLLAMA_DATA_HOST_PATH":    "${LIT_LEDGER_REPO_ROOT}/.dev/state/ollama",
	} {
		key := key
		wantPrefix := wantPrefix
		t.Run(key+" is rooted at LIT_LEDGER_REPO_ROOT", func(t *testing.T) {
			t.Parallel()
			got, ok := extractEnv(t, svc, "lit-ledger-supervisor-dev", key)
			if !ok {
				t.Fatalf("services.lit-ledger-supervisor-dev.environment.%s missing", key)
			}
			if got != wantPrefix {
				t.Fatalf("%s=%q, want %q", key, got, wantPrefix)
			}
			if strings.HasPrefix(got, "/var/lib/lit-ledger/") {
				t.Fatalf("%s=%q points at the supervisor's in-container view; the host docker daemon cannot resolve it.", key, got)
			}
		})
	}
	mode, ok := extractEnv(t, svc, "lit-ledger-supervisor-dev", "SUPERVISOR_OLLAMA_STORAGE_MODE")
	if !ok {
		t.Fatalf("services.lit-ledger-supervisor-dev.environment.SUPERVISOR_OLLAMA_STORAGE_MODE missing")
	}
	if mode != "bind" {
		t.Fatalf("SUPERVISOR_OLLAMA_STORAGE_MODE=%q, want bind for dev-deps compose", mode)
	}
}
