package supervisor

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

func TestDependenciesComposeParityContract(t *testing.T) {
	t.Setenv("SUPERVISOR_CALIBRE_CONFIG_HOST_PATH", "/srv/test/calibre-config")
	t.Setenv("SUPERVISOR_OLLAMA_STORAGE_MODE", ollamaStorageModeVolume)
	t.Setenv("SUPERVISOR_OLLAMA_DATA_VOLUME_NAME", "ollama-data")

	specs, err := defaultServiceSpecs()
	if err != nil {
		t.Fatalf("defaultServiceSpecs: %v", err)
	}

	doc := parseDependenciesComposeContract(t)
	services := composeMap(t, "services", doc["services"])
	networks := composeMap(t, "networks", doc["networks"])
	depNetwork := composeMap(t, "networks.lit-ledger-deps", networks["lit-ledger-deps"])
	assertComposeScalar(t, depNetwork, "driver", "bridge")
	if _, hasExternal := depNetwork["external"]; hasExternal {
		t.Fatal("dependencies compose lit-ledger-deps network must be creatable on a fresh host; external=true breaks the standalone path")
	}

	calibreSvc := composeMap(t, "services.calibre", services["calibre"])
	assertComposeShortMount(t, calibreSvc, "${LIT_LEDGER_REPO_ROOT:-..}/data/calibre-config", "/config")
	assertComposePortMapping(t, calibreSvc, "8181:8181")
	assertComposeHealthcheck(t, calibreSvc, "curl -kfsS https://localhost:8181/ || exit 1")
	assertComposeSecurityOpt(t, calibreSvc, "seccomp=unconfined")
	assertComposeScalar(t, calibreSvc, "shm_size", "1gb")

	calibreSpec := specs[CalibreDepID]
	if got := calibreSpec.Mounts[0].Target; got != "/config" {
		t.Fatalf("supervisor calibre mount target = %q, want /config", got)
	}
	if got := endpointFor(calibreSpec); got != "https://lit-ledger-calibre:8181" {
		t.Fatalf("supervisor calibre endpoint = %q, want https://lit-ledger-calibre:8181", got)
	}
	if got := calibreSpec.HealthCheck.Test[1]; got != "curl -kfsS https://localhost:8181/ || exit 1" {
		t.Fatalf("supervisor calibre healthcheck = %q, want curl -kfsS https://localhost:8181/ || exit 1", got)
	}
	if got := calibreSpec.SecurityOpt; len(got) != 1 || got[0] != "seccomp=unconfined" {
		t.Fatalf("supervisor calibre security opt = %v, want [seccomp=unconfined]", got)
	}
	if got := calibreSpec.ShmSize; got != 1<<30 {
		t.Fatalf("supervisor calibre shm size = %d, want %d", got, 1<<30)
	}

	ollamaSvc := composeMap(t, "services.ollama", services["ollama"])
	assertComposeShortMount(t, ollamaSvc, "ollama-data", "/root/.ollama")
	assertComposePortMapping(t, ollamaSvc, "11434:11434")
	assertComposeHealthcheck(t, ollamaSvc, "ollama --version >/dev/null 2>&1 || exit 1")
	assertComposeScalar(t, ollamaSvc, "read_only", "true")
	assertComposeListContains(t, ollamaSvc, "tmpfs", "/tmp:rw,nosuid,nodev,noexec,size=128m")
	assertComposeListContains(t, ollamaSvc, "cap_drop", "ALL")
	assertComposeSecurityOpt(t, ollamaSvc, "no-new-privileges")

	ollamaSpec := specs[OllamaDepID]
	if got := ollamaSpec.Mounts[0].Target; got != "/root/.ollama" {
		t.Fatalf("supervisor ollama mount target = %q, want /root/.ollama", got)
	}
	if got := endpointFor(ollamaSpec); got != "http://lit-ledger-ollama:11434" {
		t.Fatalf("supervisor ollama endpoint = %q, want http://lit-ledger-ollama:11434", got)
	}
	if got := ollamaSpec.HealthCheck.Test[1]; got != "ollama --version >/dev/null 2>&1 || exit 1" {
		t.Fatalf("supervisor ollama healthcheck = %q, want ollama --version >/dev/null 2>&1 || exit 1", got)
	}
	if !ollamaSpec.ReadOnlyRootFS {
		t.Fatal("supervisor ollama spec unexpectedly disabled read-only rootfs")
	}
	if got := ollamaSpec.Tmpfs["/tmp"]; got != "rw,nosuid,nodev,noexec,size=128m" {
		t.Fatalf("supervisor ollama tmpfs[/tmp] = %q, want rw,nosuid,nodev,noexec,size=128m", got)
	}
	if got := ollamaSpec.CapDrop; len(got) != 1 || got[0] != "ALL" {
		t.Fatalf("supervisor ollama cap drop = %v, want [ALL]", got)
	}
	if got := ollamaSpec.SecurityOpt; len(got) != 1 || got[0] != "no-new-privileges" {
		t.Fatalf("supervisor ollama security opt = %v, want [no-new-privileges]", got)
	}
}

func parseDependenciesComposeContract(t *testing.T) map[string]any {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	path := filepath.Join(filepath.Dir(thisFile), "..", "..", "docker", "docker-compose.dependencies.yml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("os.ReadFile(%q): %v", path, err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("yaml.Unmarshal(%q): %v", path, err)
	}
	return doc
}

func composeMap(t *testing.T, label string, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%s: expected map[string]any, got %T", label, v)
	}
	return m
}

func assertComposeShortMount(t *testing.T, svc map[string]any, source, target string) {
	t.Helper()
	volumes, ok := svc["volumes"].([]any)
	if !ok {
		t.Fatalf("service volumes missing or wrong type: %T", svc["volumes"])
	}
	wantPrefix := source + ":" + target
	for _, raw := range volumes {
		entry, ok := raw.(string)
		if ok && strings.HasPrefix(entry, wantPrefix) {
			return
		}
	}
	t.Fatalf("service volumes missing %q", wantPrefix)
}

func assertComposePortMapping(t *testing.T, svc map[string]any, want string) {
	t.Helper()
	ports, ok := svc["ports"].([]any)
	if !ok {
		t.Fatalf("service ports missing or wrong type: %T", svc["ports"])
	}
	for _, raw := range ports {
		if got, ok := raw.(string); ok && got == want {
			return
		}
	}
	t.Fatalf("service ports missing %q", want)
}

func assertComposeHealthcheck(t *testing.T, svc map[string]any, wantCmd string) {
	t.Helper()
	health, ok := svc["healthcheck"].(map[string]any)
	if !ok {
		t.Fatalf("service healthcheck missing or wrong type: %T", svc["healthcheck"])
	}
	testList, ok := health["test"].([]any)
	if !ok || len(testList) != 2 {
		t.Fatalf("service healthcheck.test = %#v, want [CMD-SHELL %q]", health["test"], wantCmd)
	}
	if shell, ok := testList[0].(string); !ok || shell != "CMD-SHELL" {
		t.Fatalf("service healthcheck.test[0] = %#v, want CMD-SHELL", health["test"])
	}
	if got, ok := testList[1].(string); !ok || got != wantCmd {
		t.Fatalf("service healthcheck.test[1] = %#v, want %q", health["test"], wantCmd)
	}
}

func assertComposeScalar(t *testing.T, svc map[string]any, key, want string) {
	t.Helper()
	got, ok := svc[key]
	if !ok {
		t.Fatalf("service %s missing", key)
	}
	if strings.TrimSpace(strings.ToLower(strings.TrimSuffix(toString(t, got), ".0"))) != strings.TrimSpace(strings.ToLower(want)) {
		t.Fatalf("service %s = %q, want %q", key, toString(t, got), want)
	}
}

func assertComposeListContains(t *testing.T, svc map[string]any, key, want string) {
	t.Helper()
	list, ok := svc[key].([]any)
	if !ok {
		t.Fatalf("service %s missing or wrong type: %T", key, svc[key])
	}
	for _, raw := range list {
		if got, ok := raw.(string); ok && got == want {
			return
		}
	}
	t.Fatalf("service %s missing %q", key, want)
}

func assertComposeSecurityOpt(t *testing.T, svc map[string]any, want string) {
	t.Helper()
	list, ok := svc["security_opt"].([]any)
	if !ok {
		t.Fatalf("service security_opt missing or wrong type: %T", svc["security_opt"])
	}
	wantNormalized := normalizeSecurityOpt(want)
	for _, raw := range list {
		if got, ok := raw.(string); ok && normalizeSecurityOpt(got) == wantNormalized {
			return
		}
	}
	t.Fatalf("service security_opt missing %q", want)
}

func normalizeSecurityOpt(v string) string {
	v = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(v), " ", ""))
	v = strings.ReplaceAll(v, ":", "=")
	v = strings.TrimSuffix(v, ":true")
	v = strings.TrimSuffix(v, "=true")
	return v
}

func toString(t *testing.T, v any) string {
	t.Helper()
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return fmt.Sprintf("%t", x)
	case int, int64, float64:
		return fmt.Sprint(x)
	default:
		t.Fatalf("unexpected scalar type %T", v)
		return ""
	}
}
