package supervisor

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	networktypes "github.com/moby/moby/api/types/network"
)

// CalibreDepID and OllamaDepID are the canonical DepIDs the Phase 4
// supervisor knows about. Adding a new DepID requires (a) a ServiceSpec
// entry in defaultServiceSpecs below, (b) appending the ID to
// cmd/supervisor/main.go's allowlist (or letting it auto-derive via
// AllowedDepIDs), and (c) a docker/docker-compose.dependencies.yml entry in Phase 8.
const (
	CalibreDepID = "calibre"
	OllamaDepID  = "ollama"
)

// Default image tags. These must NEVER come from the lit-ledger RPC; they
// are pinned here and overridable only via supervisor-side env vars
// (SUPERVISOR_IMAGE_CALIBRE / SUPERVISOR_IMAGE_OLLAMA), which only the
// operator who deploys the supervisor container can set.
const (
	defaultCalibreImage = "linuxserver/calibre:9.19.0"
	defaultOllamaImage  = "ollama/ollama:0.40.17"
	// DefaultCalibreImage exposes the canonical Calibre image to repository
	// generators without making callers duplicate the pinned tag.
	DefaultCalibreImage = defaultCalibreImage
	// DefaultOllamaImage exposes the canonical Ollama image to repository
	// generators without making callers duplicate the pinned tag.
	DefaultOllamaImage = defaultOllamaImage
)

// managedByLabel and depLabel let `Stop`/`Status` recognize containers we
// manage without confusing them for ones the user launched manually. The
// labels are written into every spec we create.
const (
	managedByLabel = "managed-by"
	managedByValue = "lit-ledger-supervisor"
	depLabel       = "lit-ledger.dep"
	// defaultStopTimeoutSeconds is the SIGTERM grace period passed to
	// client.ContainerStopOptions.Timeout (a *int representing seconds). At 30s it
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
	Image          string
	ContainerName  string
	Env            []string
	Mounts         []mount.Mount
	PortPublishes  []networktypes.PortBinding
	ExposedPorts   networktypes.PortSet
	PortBindings   networktypes.PortMap
	EndpointMode   string
	EndpointHost   string
	EndpointScheme string
	EndpointPort   string
	HealthCheck    *container.HealthConfig
	Labels         map[string]string
	// ReadOnlyRootFS toggles --read-only. Set to false ONLY where a service
	// genuinely needs a writable root. Document the exception inline.
	ReadOnlyRootFS bool
	// Tmpfs paths get mounted as tmpfs even on a read-only root filesystem;
	// this is how /tmp stays writable for Calibre without poking holes in
	// the rootfs.
	Tmpfs map[string]string
	// CapDrop and SecurityOpt are service-specific because third-party images
	// do not share one safe hardening profile. Keep strict defaults on services
	// that are proven compatible and relax only the minimum required fields on
	// images whose startup contract demonstrably requires it.
	CapDrop     []string
	SecurityOpt []string
	Privileged  bool
	ShmSize     int64
}

// defaultServiceSpecs assembles the canonical specs from environment
// overrides plus baked-in defaults. Centralizing this here keeps the spec
// tree close to the constants that document its safety hardening.
//
// Bind-mount paths are validated through validateHostBindPath: anything
// pointing at a system directory (like "/", "/etc", "/root") is rejected,
// AND any path under "/var/lib/lit-ledger/" is rejected because that is the
// supervisor's own in-container view, NOT a path the host docker daemon
// can resolve. This is important because the bind source is supplied by
// the operator via env vars; a typo or an attacker who can set env on the
// supervisor container must not be able to mount the host root into the
// dep, and a configurer who confuses the supervisor's in-container view
// for the host filesystem must get a loud refusal instead of a broken dep.
//
// Required environment variables (production docker-compose.yml /
// docker-compose.dev-deps.yml set these on the supervisor container).
// HARD CUTOVER: the *_HOST_PATH variants are the only accepted form;
// previous releases shipped *_PATH variants that are no longer recognised.
//
//   - SUPERVISOR_IMAGE_CALIBRE             (default: linuxserver/calibre:9.19.0)
//   - SUPERVISOR_IMAGE_OLLAMA              (default: ollama/ollama:0.40.17)
//   - SUPERVISOR_CALIBRE_CONFIG_HOST_PATH  (REQUIRED — host filesystem path
//     the calibre dep should bind-mount; the supervisor forwards this to
//     the host docker daemon, never reads it itself)
//   - SUPERVISOR_OLLAMA_STORAGE_MODE       (default: bind; bind|volume)
//   - SUPERVISOR_OLLAMA_DATA_HOST_PATH     (REQUIRED in bind mode — host
//     filesystem path the ollama dep should bind-mount; same semantics)
//   - SUPERVISOR_OLLAMA_DATA_VOLUME_NAME   (default: ollama-data; used in
//     volume mode)
//   - SUPERVISOR_NETWORK_NAME              (default: lit-ledger-deps)
func defaultServiceSpecs() (map[string]ServiceSpec, error) {
	calibreImage := envOr("SUPERVISOR_IMAGE_CALIBRE", defaultCalibreImage)
	ollamaImage := envOr("SUPERVISOR_IMAGE_OLLAMA", defaultOllamaImage)
	mode, err := supervisorEndpointMode()
	if err != nil {
		return nil, err
	}

	if _, ok := os.LookupEnv("SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH"); ok {
		return nil, fmt.Errorf(
			"supervisor: SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH has been removed; " +
				"use SUPERVISOR_CALIBRE_CONFIG_HOST_PATH instead",
		)
	}

	calibreHostPath := os.Getenv("SUPERVISOR_CALIBRE_CONFIG_HOST_PATH")
	if calibreHostPath == "" {
		return nil, fmt.Errorf(
			"supervisor: SUPERVISOR_CALIBRE_CONFIG_HOST_PATH is required " +
				"(the host filesystem path the dep should bind-mount, e.g. ${REPO_ROOT}/data/calibre-config)",
		)
	}
	if err := validateHostBindPath("SUPERVISOR_CALIBRE_CONFIG_HOST_PATH", calibreHostPath); err != nil {
		return nil, err
	}

	calibre, err := calibreSpec(calibreImage, calibreHostPath, mode)
	if err != nil {
		return nil, err
	}
	ollama, err := ollamaSpecFromEnv(ollamaImage, mode)
	if err != nil {
		return nil, err
	}

	return map[string]ServiceSpec{
		CalibreDepID: calibre,
		OllamaDepID:  ollama,
	}, nil
}

const (
	ollamaStorageModeBind   = "bind"
	ollamaStorageModeVolume = "volume"
	defaultOllamaVolumeName = "ollama-data"
)

func ollamaStorageMode() (string, error) {
	raw := strings.ToLower(strings.TrimSpace(envOr("SUPERVISOR_OLLAMA_STORAGE_MODE", ollamaStorageModeBind)))
	switch raw {
	case ollamaStorageModeBind, ollamaStorageModeVolume:
		return raw, nil
	default:
		return "", fmt.Errorf(
			"supervisor: SUPERVISOR_OLLAMA_STORAGE_MODE=%q is invalid (allowed: bind, volume)",
			raw,
		)
	}
}

func ollamaSpecFromEnv(image, mode string) (ServiceSpec, error) {
	storageMode, err := ollamaStorageMode()
	if err != nil {
		return ServiceSpec{}, err
	}
	switch storageMode {
	case ollamaStorageModeBind:
		hostPath := os.Getenv("SUPERVISOR_OLLAMA_DATA_HOST_PATH")
		if hostPath == "" {
			return ServiceSpec{}, fmt.Errorf(
				"supervisor: SUPERVISOR_OLLAMA_DATA_HOST_PATH is required in bind mode " +
					"(the host filesystem path the dep should bind-mount, e.g. ${REPO_ROOT}/.dev/state/ollama)",
			)
		}
		if err := validateHostBindPath("SUPERVISOR_OLLAMA_DATA_HOST_PATH", hostPath); err != nil {
			return ServiceSpec{}, err
		}
		return ollamaBindSpec(image, hostPath, mode)
	case ollamaStorageModeVolume:
		return ollamaVolumeSpec(image, envOr("SUPERVISOR_OLLAMA_DATA_VOLUME_NAME", defaultOllamaVolumeName), mode)
	default:
		return ServiceSpec{}, fmt.Errorf("supervisor: unsupported ollama storage mode %q", storageMode)
	}
}

// deniedBindPaths is the canonical deny-list for SUPERVISOR_*_HOST_PATH
// env vars. Anything matching one of these paths exactly (after Clean) is
// refused at startup. This is conservative: we choose deny-list over an
// allow-list because Phase 8 may reasonably mount /data/ or a per-user
// home dir, and an allow-list would hard-code those choices. Note that
// /var/lib/lit-ledger/* is rejected separately (and unconditionally) by
// the in-container-path guard in validateHostBindPath; the deny-list
// covers system roots, not the supervisor's own mount root.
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

// supervisorInContainerPathPrefix is the canonical in-container mount
// prefix the *previous* supervisor build used as a default for bind
// sources. Forwarding any path under this prefix to the host docker
// daemon is the precise misconfiguration the post-mortem fix exists to
// catch: the host has no such directory and `bind source path does not
// exist` shows up as the dep failure mode.
const supervisorInContainerPathPrefix = "/var/lib/lit-ledger/"

// validateHostBindPath enforces that the supervisor refuses to forward
// bogus or dangerous bind sources to the host docker daemon. The path
// must be absolute, must NOT match a system directory exactly (after
// path.Clean), and must NOT live under /var/lib/lit-ledger/ (the
// supervisor's own in-container view). Anything not matching a deny-list
// entry exactly (after Clean) and not under /var/lib/lit-ledger/ is
// accepted — sub-paths of /srv, /data, $REPO_ROOT/data, $HOME/<dir>,
// etc. all pass.
//
// The envName argument is reflected back in the error so a misconfigured
// operator sees which variable they set.
func validateHostBindPath(envName, raw string) error {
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
	// In-container-path guard. The previous build's default for the
	// pre-cutover SUPERVISOR_*_PATH envs put the supervisor's own
	// /var/lib/lit-ledger view here; forwarding that to the host docker
	// daemon is the bug this validator was added to catch. The
	// cleaned-path comparison covers both
	// `/var/lib/lit-ledger/calibre-config` and the trailing-slash
	// form, plus a bare `/var/lib/lit-ledger` (which we also reject — it
	// has no dep-meaningful contents).
	if cleaned == strings.TrimSuffix(supervisorInContainerPathPrefix, "/") ||
		strings.HasPrefix(cleaned+"/", supervisorInContainerPathPrefix) {
		return fmt.Errorf(
			"supervisor: %s=%q points at a supervisor in-container path; "+
				"set the host filesystem path the dep should bind-mount, e.g. ${REPO_ROOT}/data/calibre-config",
			envName, raw,
		)
	}
	// Defense-in-depth: any residual "..": it shouldn't be possible after
	// Clean on an absolute path, but if it ever shows up something has
	// gone wrong — refuse rather than guess.
	if strings.Contains(cleaned, "..") {
		return fmt.Errorf("supervisor: %s=%q must not contain %q", envName, raw, "..")
	}
	return nil
}

const (
	endpointModeNetwork = "network"
	endpointModeHost    = "host"
)

func supervisorEndpointMode() (string, error) {
	raw := strings.TrimSpace(os.Getenv("SUPERVISOR_ENDPOINT_MODE"))
	if raw == "" {
		return endpointModeNetwork, nil
	}
	switch strings.ToLower(raw) {
	case endpointModeNetwork:
		return endpointModeNetwork, nil
	case endpointModeHost:
		return endpointModeHost, nil
	default:
		return "", fmt.Errorf("supervisor: SUPERVISOR_ENDPOINT_MODE=%q is invalid (allowed: network, host)", raw)
	}
}

func hostBindIP() (string, error) {
	raw := strings.TrimSpace(os.Getenv("SUPERVISOR_HOST_BIND_IP"))
	if raw == "" {
		return "127.0.0.1", nil
	}
	if strings.ContainsAny(raw, "/?#@ \t\r\n") {
		return "", fmt.Errorf("supervisor: SUPERVISOR_HOST_BIND_IP=%q is invalid", raw)
	}
	if net.ParseIP(raw) == nil {
		return "", fmt.Errorf("supervisor: SUPERVISOR_HOST_BIND_IP=%q must be an IP literal", raw)
	}
	return raw, nil
}

func endpointHost(bindIP string) (string, error) {
	raw := strings.TrimSpace(os.Getenv("SUPERVISOR_ENDPOINT_HOST"))
	if raw == "" {
		if bindIP == "" || bindIP == "0.0.0.0" {
			return "127.0.0.1", nil
		}
		if bindIP == "::" {
			return "::1", nil
		}
		return bindIP, nil
	}
	if strings.ContainsAny(raw, "/?#@ \t\r\n") {
		return "", fmt.Errorf("supervisor: SUPERVISOR_ENDPOINT_HOST=%q is invalid", raw)
	}
	return raw, nil
}

func hostPortBinding(envName, defaultPort, bindIP string) (networktypes.PortBinding, error) {
	ip, err := netip.ParseAddr(bindIP)
	if err != nil {
		return networktypes.PortBinding{}, fmt.Errorf("supervisor: invalid host bind IP %q: %w", bindIP, err)
	}
	binding := networktypes.PortBinding{HostIP: ip, HostPort: defaultPort}
	raw := strings.TrimSpace(os.Getenv(envName))
	if raw == "" {
		return binding, nil
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return networktypes.PortBinding{}, fmt.Errorf("supervisor: %s=%q must be a TCP port from 1 to 65535", envName, raw)
	}
	binding.HostPort = strconv.Itoa(port)
	return binding, nil
}

func maybeHostPortBindings(mode string, exposed networktypes.PortSet, envName, defaultPort, bindIP string) (networktypes.PortMap, error) {
	if mode != endpointModeHost {
		return nil, nil
	}
	binding, err := hostPortBinding(envName, defaultPort, bindIP)
	if err != nil {
		return nil, err
	}
	out := make(networktypes.PortMap, len(exposed))
	for port := range exposed {
		out[port] = []networktypes.PortBinding{binding}
	}
	return out, nil
}

func hostEndpointConfig(mode string) (string, string, error) {
	if mode != endpointModeHost {
		return "", "", nil
	}
	bindIP, err := hostBindIP()
	if err != nil {
		return "", "", err
	}
	host, err := endpointHost(bindIP)
	if err != nil {
		return "", "", err
	}
	return bindIP, host, nil
}

func calibreSpec(image, hostBindSource, mode string) (ServiceSpec, error) {
	exposed := networktypes.PortSet{networktypes.MustParsePort("8181/tcp"): {}}
	bindIP, host, err := hostEndpointConfig(mode)
	if err != nil {
		return ServiceSpec{}, err
	}
	portBindings, err := maybeHostPortBindings(mode, exposed, "SUPERVISOR_CALIBRE_HOST_PORT", "8181", bindIP)
	if err != nil {
		return ServiceSpec{}, err
	}
	return ServiceSpec{
		Image:         image,
		ContainerName: "lit-ledger-calibre",
		Env:           []string{"PUID=1000", "PGID=1000", "TZ=UTC"},
		Mounts: []mount.Mount{
			{
				Type:   mount.TypeBind,
				Source: hostBindSource,
				Target: "/config",
			},
		},
		ExposedPorts:   exposed,
		PortBindings:   portBindings,
		EndpointMode:   mode,
		EndpointHost:   host,
		EndpointScheme: "https",
		EndpointPort:   "8181",
		HealthCheck: &container.HealthConfig{
			Test:     []string{"CMD-SHELL", "curl -kfsS https://localhost:8181/ || exit 1"},
			Interval: 30 * time.Second,
			Timeout:  5 * time.Second,
			Retries:  3,
		},
		Labels: map[string]string{
			managedByLabel: managedByValue,
			depLabel:       CalibreDepID,
		},
		// linuxserver/calibre's documented runtime contract expects a writable
		// /config bind, a full GUI stack, and `seccomp=unconfined`. The image
		// startup path also mutates image-owned runtime paths, so we keep the
		// rootfs writable and drop the stricter cap/no-new-privileges profile
		// that Ollama uses. This exception is load-bearing and covered by the
		// pinned-image integration test plus compose/spec parity tests.
		ReadOnlyRootFS: false,
		SecurityOpt:    []string{"seccomp=unconfined"},
		Privileged:     false,
		ShmSize:        1 << 30,
	}, nil
}

func ollamaBindSpec(image, hostBindSource, mode string) (ServiceSpec, error) {
	return ollamaSpec(image, mount.Mount{
		Type:   mount.TypeBind,
		Source: hostBindSource,
		Target: "/root/.ollama",
	}, mode)
}

func ollamaVolumeSpec(image, volumeName, mode string) (ServiceSpec, error) {
	volumeName = strings.TrimSpace(volumeName)
	if volumeName == "" {
		return ServiceSpec{}, fmt.Errorf("supervisor: SUPERVISOR_OLLAMA_DATA_VOLUME_NAME is empty")
	}
	return ollamaSpec(image, mount.Mount{
		Type:   mount.TypeVolume,
		Source: volumeName,
		Target: "/root/.ollama",
	}, mode)
}

func ollamaSpec(image string, dataMount mount.Mount, mode string) (ServiceSpec, error) {
	exposed := networktypes.PortSet{networktypes.MustParsePort("11434/tcp"): {}}
	bindIP, host, err := hostEndpointConfig(mode)
	if err != nil {
		return ServiceSpec{}, err
	}
	portBindings, err := maybeHostPortBindings(mode, exposed, "SUPERVISOR_OLLAMA_HOST_PORT", "11434", bindIP)
	if err != nil {
		return ServiceSpec{}, err
	}
	return ServiceSpec{
		Image:          image,
		ContainerName:  "lit-ledger-ollama",
		Mounts:         []mount.Mount{dataMount},
		ExposedPorts:   exposed,
		PortBindings:   portBindings,
		EndpointMode:   mode,
		EndpointHost:   host,
		EndpointScheme: "http",
		EndpointPort:   "11434",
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
		// Compatibility-first hardening: keep the stricter profile only
		// where we already have a known writable data path
		// (/root/.ollama bind mount) plus a small tmpfs for /tmp.
		ReadOnlyRootFS: true,
		Tmpfs: map[string]string{
			"/tmp": "rw,nosuid,nodev,noexec,size=128m",
		},
		CapDrop:     []string{"ALL"},
		SecurityOpt: []string{"no-new-privileges"},
		Privileged:  false,
	}, nil
}

// envOr returns os.Getenv(key), or fallback if unset.
func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
