package supervisor

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/mount"
)

// TestValidateHostBindPath is the table-driven contract for the post-cutover
// host-path validator. Beyond the system-directory deny-list inherited from
// the old validateBindPath, the new validator MUST reject any path under
// /var/lib/lit-ledger/ with a remediation pointing at the host filesystem.
// That branch is the load-bearing prevention against the Docker-in-Docker
// "bind source path does not exist" failure mode the cutover exists to fix.
func TestValidateHostBindPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		path    string
		wantErr string
	}{
		{"empty", "", "is empty"},
		// validateHostBindPath deliberately uses path.IsAbs (not
		// filepath.IsAbs) because the bind source is always evaluated
		// by the host docker daemon under Linux semantics — even when
		// the supervisor binary itself is built / tested on Windows or
		// macOS. The Windows-shaped fixtures below are therefore
		// expected to be rejected as "not absolute" on every platform,
		// because path.IsAbs uses forward-slash absolute-rooted only.
		{"relative", "var/lib/foo", "absolute"},
		{"windows_drive", `C:\\data\\lit-ledger`, "absolute"},
		{"windows_unc", `\\\\server\\share`, "absolute"},
		{"root", "/", "system directory"},
		{"etc", "/etc", "system directory"},
		{"root_home", "/root", "system directory"},
		{"var", "/var", "system directory"},
		{"home", "/home", "system directory"},
		{"usr", "/usr", "system directory"},
		{"bin", "/bin", "system directory"},
		{"sbin", "/sbin", "system directory"},
		{"dev", "/dev", "system directory"},
		{"proc", "/proc", "system directory"},
		{"sys", "/sys", "system directory"},
		// filepath.Clean does lexical cleanup; "/data/foo/../.." is "/"
		// which the deny-list catches.
		{"escape_to_root", "/data/foo/../..", "system directory"},
		// In-container path guard: the post-cutover branch.
		{"in_container_calibre", "/var/lib/lit-ledger/calibre-libraries", "in-container path"},
		{"in_container_ollama", "/var/lib/lit-ledger/ollama", "in-container path"},
		{"in_container_root", "/var/lib/lit-ledger", "in-container path"},
		{"in_container_trailing_slash", "/var/lib/lit-ledger/", "in-container path"},
		{"in_container_nested_subdir", "/var/lib/lit-ledger/something/else", "in-container path"},
		// Accepted: non-/var/lib/lit-ledger absolute paths.
		{"trailing_dotdot_to_data", "/data/foo/..", ""},
		{"valid_srv_data_calibre", "/srv/data/calibre", ""},
		{"valid_data", "/data/lit-ledger", ""},
		{"valid_home_user", "/home/appuser/calibre", ""},
		{"valid_repo_data", "/workspaces/lit-ledger/data/calibre-config", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateHostBindPath("SUPERVISOR_TEST_HOST_PATH", tc.path)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
		})
	}
}

// TestDefaultServiceSpecs_RequiresHostPathEnvs pins the hard-cutover
// contract that defaultServiceSpecs returns a non-nil error when the
// required Calibre config bind env is unset, when bind-mode Ollama lacks
// its host path, when the removed Calibre env is still present, and when an
// in-container path is supplied instead of a host filesystem path.
//
// This test deliberately uses t.Setenv and therefore CANNOT call
// t.Parallel — the Go testing framework forces serial execution for any
// test (or sub-test) that mutates the process env. The package-level
// TestMain in dockerdriver_test.go pre-sets the same envs to non-empty
// values so the rest of the package's parallel tests run untainted by
// the supervisor's "required env" guard. Both behaviours are
// intentional: TestMain provides the "tests pass when the env is set"
// baseline, this test provides the "errors fire when it isn't"
// counterpart, and the t.Setenv calls below restore the pinned values
// on test exit so test ordering does not leak.
func TestDefaultServiceSpecs_RequiresHostPathEnvs(t *testing.T) {
	cases := []struct {
		name          string
		calibre       string
		legacyCalibre string
		ollamaMode    string
		ollama        string
		wantSub       string
	}{
		{"both_unset", "", "", "", "", "SUPERVISOR_CALIBRE_CONFIG_HOST_PATH is required"},
		{"calibre_unset", "", "", "", "/srv/test/ollama", "SUPERVISOR_CALIBRE_CONFIG_HOST_PATH is required"},
		{"ollama_unset_bind_mode", "/srv/test/calibre", "", ollamaStorageModeBind, "", "SUPERVISOR_OLLAMA_DATA_HOST_PATH is required"},
		{"legacy_calibre_env_removed", "/srv/test/calibre", "/srv/test/legacy", "", "/srv/test/ollama", "SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH has been removed"},
		{"calibre_in_container", "/var/lib/lit-ledger/calibre-libraries", "", "", "/srv/test/ollama", "in-container path"},
		{"ollama_in_container", "/srv/test/calibre", "", ollamaStorageModeBind, "/var/lib/lit-ledger/ollama", "in-container path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Cannot run t.Parallel: t.Setenv is incompatible with parallel.
			t.Setenv("SUPERVISOR_CALIBRE_CONFIG_HOST_PATH", tc.calibre)
			t.Setenv("SUPERVISOR_OLLAMA_STORAGE_MODE", tc.ollamaMode)
			t.Setenv("SUPERVISOR_OLLAMA_DATA_HOST_PATH", tc.ollama)
			if tc.legacyCalibre != "" {
				t.Setenv("SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH", tc.legacyCalibre)
			} else {
				if err := os.Unsetenv("SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH"); err != nil {
					t.Fatalf("Unsetenv legacy calibre env: %v", err)
				}
			}
			_, err := defaultServiceSpecs()
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestCalibreSpec_UsesCompatibilityFirstRuntimeProfile(t *testing.T) {
	t.Parallel()
	spec, err := calibreSpec(defaultCalibreImage, "/srv/test/calibre-config", endpointModeNetwork)
	if err != nil {
		t.Fatalf("calibreSpec: %v", err)
	}
	if spec.ReadOnlyRootFS {
		t.Fatal("calibre spec unexpectedly kept read-only rootfs")
	}
	if len(spec.Tmpfs) != 0 {
		t.Fatalf("calibre tmpfs = %v, want none", spec.Tmpfs)
	}
	if !reflect.DeepEqual(spec.SecurityOpt, []string{"seccomp=unconfined"}) {
		t.Fatalf("calibre security opt = %v, want seccomp=unconfined", spec.SecurityOpt)
	}
	if spec.EndpointScheme != "https" || spec.EndpointPort != "8181" {
		t.Fatalf("calibre endpoint = %s://:%s, want https://:8181", spec.EndpointScheme, spec.EndpointPort)
	}
	if spec.ShmSize != 1<<30 {
		t.Fatalf("calibre shm size = %d, want %d", spec.ShmSize, 1<<30)
	}
}

func TestOllamaSpec_RetainsReadOnlyProfile(t *testing.T) {
	t.Parallel()
	spec, err := ollamaBindSpec(defaultOllamaImage, "/srv/test/ollama", endpointModeNetwork)
	if err != nil {
		t.Fatalf("ollamaSpec: %v", err)
	}
	if !spec.ReadOnlyRootFS {
		t.Fatal("ollama spec unexpectedly disabled read-only rootfs")
	}
	wantTmpfs := map[string]string{
		"/tmp": "rw,nosuid,nodev,noexec,size=128m",
	}
	if !reflect.DeepEqual(spec.Tmpfs, wantTmpfs) {
		t.Fatalf("ollama tmpfs = %v, want %v", spec.Tmpfs, wantTmpfs)
	}
	if !reflect.DeepEqual(spec.CapDrop, []string{"ALL"}) {
		t.Fatalf("ollama cap drop = %v, want ALL", spec.CapDrop)
	}
	if !reflect.DeepEqual(spec.SecurityOpt, []string{"no-new-privileges"}) {
		t.Fatalf("ollama security opt = %v, want no-new-privileges", spec.SecurityOpt)
	}
}

func TestOllamaVolumeSpec_UsesNamedVolume(t *testing.T) {
	t.Parallel()
	spec, err := ollamaVolumeSpec(defaultOllamaImage, "ollama-data", endpointModeNetwork)
	if err != nil {
		t.Fatalf("ollamaVolumeSpec: %v", err)
	}
	if len(spec.Mounts) != 1 || spec.Mounts[0].Type != mount.TypeVolume || spec.Mounts[0].Source != "ollama-data" {
		t.Fatalf("ollama volume mount = %#v, want named volume ollama-data", spec.Mounts)
	}
}

func TestDefaultServiceSpecs_IgnoresMalformedHostEndpointEnvInNetworkMode(t *testing.T) {
	t.Setenv("SUPERVISOR_HOST_BIND_IP", "localhost")
	t.Setenv("SUPERVISOR_ENDPOINT_HOST", "bad host name")
	t.Setenv("SUPERVISOR_CALIBRE_HOST_PORT", "99999")
	t.Setenv("SUPERVISOR_OLLAMA_HOST_PORT", "99999")

	specs, err := defaultServiceSpecs()
	if err != nil {
		t.Fatalf("defaultServiceSpecs: %v", err)
	}
	if specs[CalibreDepID].EndpointMode != endpointModeNetwork {
		t.Fatalf("calibre endpoint mode = %q, want %q", specs[CalibreDepID].EndpointMode, endpointModeNetwork)
	}
	if got := endpointFor(specs[CalibreDepID]); got != "https://lit-ledger-calibre:8181" {
		t.Fatalf("endpointFor(calibre) = %q, want network endpoint", got)
	}
	if got := endpointFor(specs[OllamaDepID]); got != "http://lit-ledger-ollama:11434" {
		t.Fatalf("endpointFor(ollama) = %q, want network endpoint", got)
	}
}

func TestDefaultServiceSpecs_HostModeDefaultsWildcardIPv6EndpointToLoopback(t *testing.T) {
	t.Setenv("SUPERVISOR_ENDPOINT_MODE", endpointModeHost)
	t.Setenv("SUPERVISOR_HOST_BIND_IP", "::")
	t.Setenv("SUPERVISOR_OLLAMA_HOST_PORT", "18082")

	specs, err := defaultServiceSpecs()
	if err != nil {
		t.Fatalf("defaultServiceSpecs: %v", err)
	}
	if got := endpointFor(specs[OllamaDepID]); got != "http://[::1]:18082" {
		t.Fatalf("endpointFor(ollama) = %q, want IPv6 loopback endpoint", got)
	}
}
