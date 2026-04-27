package supervisor

import (
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/docker/go-connections/nat"
)

// CalibreDepID and OllamaDepID are the canonical DepIDs the Phase 4
// supervisor knows about. Adding a new DepID requires (a) a ServiceSpec
// entry in defaultServiceSpecs below, (b) appending the ID to
// cmd/supervisor/main.go's allowlist (or letting it auto-derive via
// AllowedDepIDs), and (c) a docker/dependencies.yml entry in Phase 8.
const (
	CalibreDepID = "calibre"
	OllamaDepID  = "ollama"
)

// Default image tags. These must NEVER come from the lit-ledger RPC; they
// are pinned here and overridable only via supervisor-side env vars
// (SUPERVISOR_IMAGE_CALIBRE / SUPERVISOR_IMAGE_OLLAMA), which only the
// operator who deploys the supervisor container can set.
const (
	defaultCalibreImage = "linuxserver/calibre:7.16.0"
	defaultOllamaImage  = "ollama/ollama:0.1.48"
)

// managedByLabel and depLabel let `Stop`/`Status` recognize containers we
// manage without confusing them for ones the user launched manually. The
// labels are written into every spec we create.
const (
	managedByLabel = "managed-by"
	managedByValue = "lit-ledger-supervisor"
	depLabel       = "lit-ledger.dep"
	// defaultStopTimeoutSeconds is the SIGTERM grace period passed to
	// container.StopOptions.Timeout (a *int representing seconds). At 30s it
	// gives Calibre and Ollama enough headroom to finish in-flight writes
	// before docker falls back to SIGKILL; faster values risk corrupted
	// indices on shutdown. A unit test in dockerdriver_test.go captures the
	// StopOptions actually sent to the SDK and asserts the value matches.
	defaultStopTimeoutSeconds = 30
)

// supervisorNetworkName is the shared docker bridge that lit-ledger and the
// managed deps both join, so the deps are reachable by container name. The
// supervisor creates it on first use; lit-ledger-compose attaches the
// lit-ledger service to the same network.
const supervisorNetworkName = "lit-ledger-deps"

// ServiceSpec is the supervisor's authoritative description of one managed
// dependency. NOTHING in this struct comes from the RPC; image tags, mounts,
// env, and ports are read from supervisor-side environment variables (or
// hardcoded defaults) at construction time, then frozen for the supervisor's
// lifetime.
type ServiceSpec struct {
	Image         string
	ContainerName string
	Env           []string
	Mounts        []mount.Mount
	PortPublishes []nat.PortBinding
	ExposedPorts  nat.PortSet
	HealthCheck   *container.HealthConfig
	Labels        map[string]string
	// ReadOnlyRootFS toggles --read-only. Set to false ONLY where a service
	// genuinely needs a writable root. Document the exception inline.
	ReadOnlyRootFS bool
	// Tmpfs paths get mounted as tmpfs even on a read-only root filesystem;
	// this is how /tmp stays writable for Calibre without poking holes in
	// the rootfs.
	Tmpfs map[string]string
}

// defaultServiceSpecs assembles the canonical specs from environment
// overrides plus baked-in defaults. Centralizing this here keeps the spec
// tree close to the constants that document its safety hardening.
//
// Bind-mount paths are validated through validateBindPath: anything pointing
// at a system directory (like "/", "/etc", "/root") is rejected. This is
// important because the bind source is supplied by the operator via env
// vars; a typo or an attacker who can set env on the supervisor container
// must not be able to mount the host root into the dep.
//
// Required environment variables (Phase 8 / docker-compose.yml will set
// these on the supervisor container):
//
//   - SUPERVISOR_IMAGE_CALIBRE         (default: linuxserver/calibre:7.16.0)
//   - SUPERVISOR_IMAGE_OLLAMA          (default: ollama/ollama:0.1.48)
//   - SUPERVISOR_CALIBRE_LIBRARY_PATH  (default: /var/lib/lit-ledger/calibre-libraries)
//   - SUPERVISOR_OLLAMA_DATA_PATH      (default: /var/lib/lit-ledger/ollama)
//   - SUPERVISOR_NETWORK_NAME          (default: lit-ledger-deps)
func defaultServiceSpecs() (map[string]ServiceSpec, error) {
	calibreImage := envOr("SUPERVISOR_IMAGE_CALIBRE", defaultCalibreImage)
	ollamaImage := envOr("SUPERVISOR_IMAGE_OLLAMA", defaultOllamaImage)

	calibreLibrary := envOr("SUPERVISOR_CALIBRE_LIBRARY_PATH", "/var/lib/lit-ledger/calibre-libraries")
	ollamaData := envOr("SUPERVISOR_OLLAMA_DATA_PATH", "/var/lib/lit-ledger/ollama")

	if err := validateBindPath("SUPERVISOR_CALIBRE_LIBRARY_PATH", calibreLibrary); err != nil {
		return nil, err
	}
	if err := validateBindPath("SUPERVISOR_OLLAMA_DATA_PATH", ollamaData); err != nil {
		return nil, err
	}

	return map[string]ServiceSpec{
		CalibreDepID: calibreSpec(calibreImage, calibreLibrary),
		OllamaDepID:  ollamaSpec(ollamaImage, ollamaData),
	}, nil
}

// deniedBindPaths is the canonical deny-list for SUPERVISOR_*_PATH env vars.
// Anything matching one of these paths exactly (after Clean) is refused at
// startup. This is conservative: we choose deny-list over an allow-list
// because Phase 8 may reasonably mount /var/lib/lit-ledger/, /data/, or a
// per-user home dir, and an allow-list would hard-code those choices.
//
// Mounting "/" into a container with read/write would let the dep read or
// modify the host root. Even read-only is dangerous because it leaks
// /etc/shadow-style secrets into the dep image's filesystem namespace.
var deniedBindPaths = []string{
	"/",
	"/etc",
	"/root",
	"/var",
	"/home",
	"/usr",
	"/bin",
	"/sbin",
	"/dev",
	"/proc",
	"/sys",
	"/boot",
	"/lib",
	"/lib32",
	"/lib64",
}

// validateBindPath enforces that the supervisor refuses to bind-mount
// system directories. The path must be absolute and must NOT match a
// system directory exactly. Sub-paths (e.g. /var/lib/lit-ledger) are fine.
//
// The envName argument is reflected back in the error so a misconfigured
// operator sees which variable they set.
func validateBindPath(envName, raw string) error {
	if raw == "" {
		return fmt.Errorf("supervisor: %s is empty", envName)
	}
	if !path.IsAbs(raw) {
		return fmt.Errorf("supervisor: %s=%q must be an absolute path", envName, raw)
	}
	cleaned := path.Clean(raw)
	// path.Clean already resolves "/foo/.." style escapes against the
	// absolute root, so a path like "/var/lib/lit-ledger/../../etc"
	// becomes "/etc" — which the deny-list catches below. We compare the
	// CLEANED path so the deny list cannot be bypassed with a smuggled
	// trailing "/.." segment.
	for _, denied := range deniedBindPaths {
		if cleaned == denied {
			return fmt.Errorf("supervisor: %s=%q points at a system directory and is refused", envName, raw)
		}
	}
	// Defense-in-depth: any residual "..": it shouldn't be possible after
	// Clean on an absolute path, but if it ever shows up something has
	// gone wrong — refuse rather than guess.
	if strings.Contains(cleaned, "..") {
		return fmt.Errorf("supervisor: %s=%q must not contain %q", envName, raw, "..")
	}
	return nil
}

func calibreSpec(image, libraryPath string) ServiceSpec {
	return ServiceSpec{
		Image:         image,
		ContainerName: "lit-ledger-calibre",
		Env:           []string{"PUID=1000", "PGID=1000", "TZ=UTC"},
		Mounts: []mount.Mount{
			{
				Type:   mount.TypeBind,
				Source: libraryPath,
				Target: "/config/library",
			},
		},
		ExposedPorts: nat.PortSet{"8080/tcp": struct{}{}},
		HealthCheck: &container.HealthConfig{
			Test:     []string{"CMD-SHELL", "curl -fsS http://localhost:8080/ || exit 1"},
			Interval: 30 * time.Second,
			Timeout:  5 * time.Second,
			Retries:  3,
		},
		Labels: map[string]string{
			managedByLabel: managedByValue,
			depLabel:       CalibreDepID,
		},
		// Calibre's helper scripts write to /tmp, /run, /var/run, /var/log
		// (linuxserver/calibre's s6-overlay writes pidfiles + service
		// supervision logs there). We keep the rootfs immutable but tmpfs
		// the writable paths. Final tuning of these sizes is a Phase 8
		// concern once the integration test (with the supervisor_integration
		// build tag) runs against the real linuxserver/calibre image.
		ReadOnlyRootFS: true,
		Tmpfs: map[string]string{
			"/tmp":     "rw,nosuid,nodev,noexec,size=64m",
			"/run":     "rw,nosuid,nodev,noexec,size=8m",
			"/var/run": "rw,nosuid,nodev,noexec,size=8m",
			"/var/log": "rw,nosuid,nodev,noexec,size=16m",
		},
	}
}

func ollamaSpec(image, dataPath string) ServiceSpec {
	return ServiceSpec{
		Image:         image,
		ContainerName: "lit-ledger-ollama",
		Mounts: []mount.Mount{
			{
				Type:   mount.TypeBind,
				Source: dataPath,
				Target: "/root/.ollama",
			},
		},
		ExposedPorts: nat.PortSet{"11434/tcp": struct{}{}},
		HealthCheck: &container.HealthConfig{
			Test:     []string{"CMD-SHELL", "ollama --version >/dev/null 2>&1 || exit 1"},
			Interval: 30 * time.Second,
			Timeout:  5 * time.Second,
			Retries:  3,
		},
		Labels: map[string]string{
			managedByLabel: managedByValue,
			depLabel:       OllamaDepID,
		},
		// Ollama writes models under /root/.ollama (already a bind mount)
		// but its runtime touches /tmp during inference. Keep rootfs
		// read-only; tmpfs /tmp.
		ReadOnlyRootFS: true,
		Tmpfs: map[string]string{
			"/tmp": "rw,nosuid,nodev,noexec,size=128m",
		},
	}
}

// envOr returns os.Getenv(key), or fallback if unset.
func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
