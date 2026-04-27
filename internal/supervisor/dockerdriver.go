package supervisor

// PHASE-4 NOTE (plan deviation): the original plan sketched a
// "docker compose"-shell-out implementation. This file uses the typed
// Docker SDK instead, per the plan's later note "NOT shell-out — typed
// API, no argv parsing." Avoiding argv assembly removes a class of
// command-injection footguns that any future spec-generator would
// otherwise have to defend against.

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/mount"
	networktypes "github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
	"github.com/docker/go-connections/nat"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// Constants, ServiceSpec, and the per-dep spec builders live in
// dockerspecs.go. This file owns the Driver implementation only.

// dockerAPI is the subset of the Docker SDK the driver needs. Extracting an
// interface here lets the unit tests stub the SDK without standing up a real
// daemon. The integration test (build tag supervisor_integration) exercises
// the full SDK.
type dockerAPI interface {
	ContainerCreate(ctx context.Context, config *container.Config, hostConfig *container.HostConfig, networkingConfig *networktypes.NetworkingConfig, platform *ocispec.Platform, containerName string) (container.CreateResponse, error)
	ContainerInspect(ctx context.Context, containerID string) (container.InspectResponse, error)
	ContainerList(ctx context.Context, options container.ListOptions) ([]container.Summary, error)
	ContainerStart(ctx context.Context, containerID string, options container.StartOptions) error
	ContainerStop(ctx context.Context, containerID string, options container.StopOptions) error
	ContainerRestart(ctx context.Context, containerID string, options container.StopOptions) error
	ContainerRemove(ctx context.Context, containerID string, options container.RemoveOptions) error
	// Ping is the cheapest "is the daemon alive" probe the SDK exposes;
	// /health uses it to refuse 200 when docker is unreachable. Tests that
	// stub dockerAPI must implement it (the in-memory fake just returns nil).
	Ping(ctx context.Context) error
	Close() error
}

// DockerDriver is the production Driver, talking to the host Docker daemon
// over /var/run/docker.sock (mounted only into the supervisor container —
// the lit-ledger main image NEVER sees it; that invariant is enforced by
// scripts/lint-no-docker-socket-in-main.sh in Phase 8).
type DockerDriver struct {
	cli      dockerAPI
	services map[string]ServiceSpec

	// depLocksMu guards depLocks itself (the map). Each per-DepID *sync.Mutex
	// inside the map serializes Ensure/Stop/Restart/Status calls for that
	// single DepID. Without it, two concurrent Ensure(calibre) calls can both
	// observe "no container exists" and both call ContainerCreate, leaving
	// the second create to fail with a name-conflict and an inconsistent
	// state. We hold the per-DepID lock for the duration of the SDK calls.
	depLocksMu sync.Mutex
	depLocks   map[string]*sync.Mutex
}

// lockFor returns the per-DepID mutex, creating it lazily on first use.
// Locks are never deleted; the map is at most |services| entries.
func (d *DockerDriver) lockFor(depID string) *sync.Mutex {
	d.depLocksMu.Lock()
	defer d.depLocksMu.Unlock()
	mu, ok := d.depLocks[depID]
	if !ok {
		mu = &sync.Mutex{}
		d.depLocks[depID] = mu
	}
	return mu
}

// NewDockerDriver builds a DockerDriver with a hardcoded services map for
// the two Phase 4 deps (calibre, ollama). Image tags are read from the
// supervisor's environment with safe defaults, all mount paths and port
// bindings are pinned in this file, and nothing on the RPC surface can
// influence what container gets launched.
//
// Required environment variables (Phase 8 / docker-compose.yml will set
// these on the supervisor container):
//
//   - SUPERVISOR_IMAGE_CALIBRE         (default: linuxserver/calibre:7.16.0)
//   - SUPERVISOR_IMAGE_OLLAMA          (default: ollama/ollama:0.1.48)
//   - SUPERVISOR_CALIBRE_LIBRARY_PATH  (default: /var/lib/lit-ledger/calibre-libraries)
//     Bind-mounted into /config/library on the Calibre container.
//   - SUPERVISOR_OLLAMA_DATA_PATH      (default: /var/lib/lit-ledger/ollama)
//     Bind-mounted into /root/.ollama on the Ollama container.
//   - SUPERVISOR_NETWORK_NAME          (default: lit-ledger-deps)
//     Shared docker bridge. Must be pre-created by docker-compose; the
//     driver does NOT create networks.
//
// Returns an error if the Docker SDK client fails to construct or if the
// supervisor's bind-mount paths are invalid.
func NewDockerDriver() (*DockerDriver, error) {
	cli, err := client.NewClientWithOpts(
		client.FromEnv,
		client.WithAPIVersionNegotiation(),
	)
	if err != nil {
		return nil, fmt.Errorf("supervisor: docker client: %w", err)
	}
	return newDockerDriverWithClient(sdkAdapter{cli: cli})
}

// newDockerDriverWithClient is the test seam. It does NOT construct a real
// Docker client; tests pass a fake satisfying dockerAPI.
func newDockerDriverWithClient(cli dockerAPI) (*DockerDriver, error) {
	specs, err := defaultServiceSpecs()
	if err != nil {
		return nil, err
	}
	return &DockerDriver{
		cli:      cli,
		services: specs,
		depLocks: make(map[string]*sync.Mutex),
	}, nil
}

// Ensure starts the dep if not already running. Idempotent.
//
// The container is created with RestartPolicy=unless-stopped, so once running
// it survives a docker daemon restart unless an operator explicitly stopped
// it. That is the production-friendly default; we never want a Calibre
// recovery to require a manual Ensure on every host reboot.
//
// Two parallel Ensure calls for the same DepID serialize on a per-DepID
// mutex; this avoids a race in which both observe "no container exists" and
// both call ContainerCreate (the second one would fail with a name conflict
// and leak a half-created object).
func (d *DockerDriver) Ensure(ctx context.Context, depID string) (bool, string, string, error) {
	spec, ok := d.services[depID]
	if !ok {
		return false, "", "", fmt.Errorf("supervisor: unknown depId %q", depID)
	}

	mu := d.lockFor(depID)
	mu.Lock()
	defer mu.Unlock()

	existing, err := d.findContainer(ctx, spec)
	if err != nil {
		return false, "", "", err
	}

	if existing != nil {
		if existing.State == "running" {
			return true, spec.Image, endpointFor(spec), nil
		}
		if err := d.cli.ContainerStart(ctx, existing.ID, container.StartOptions{}); err != nil {
			return false, "", "", fmt.Errorf("supervisor: starting existing container %q: %w", spec.ContainerName, err)
		}
		return true, spec.Image, endpointFor(spec), nil
	}

	if err := d.create(ctx, spec); err != nil {
		return false, "", "", err
	}
	return true, spec.Image, endpointFor(spec), nil
}

// Stop gracefully stops the dep. No-op if not running. Serializes on the
// per-DepID mutex to avoid interleaving with a concurrent Ensure/Restart.
func (d *DockerDriver) Stop(ctx context.Context, depID string) error {
	spec, ok := d.services[depID]
	if !ok {
		return fmt.Errorf("supervisor: unknown depId %q", depID)
	}

	mu := d.lockFor(depID)
	mu.Lock()
	defer mu.Unlock()

	existing, err := d.findContainer(ctx, spec)
	if err != nil {
		return err
	}
	if existing == nil {
		return nil
	}

	timeout := defaultStopTimeoutSeconds
	if err := d.cli.ContainerStop(ctx, existing.ID, container.StopOptions{Timeout: &timeout}); err != nil {
		return fmt.Errorf("supervisor: stopping container %q: %w", spec.ContainerName, err)
	}
	return nil
}

// Restart restarts the dep. There are two paths:
//
//   - No container exists: behaves like Ensure (creates and starts).
//   - Container exists (running OR stopped): hits the docker
//     ContainerRestart path, which sends SIGTERM, waits up to
//     defaultStopTimeoutSeconds, then SIGKILLs and starts again.
//
// Restart never deletes a container, so labels and bind mounts established
// at create time are preserved.
func (d *DockerDriver) Restart(ctx context.Context, depID string) error {
	spec, ok := d.services[depID]
	if !ok {
		return fmt.Errorf("supervisor: unknown depId %q", depID)
	}

	mu := d.lockFor(depID)
	mu.Lock()
	defer mu.Unlock()

	existing, err := d.findContainer(ctx, spec)
	if err != nil {
		return err
	}
	if existing == nil {
		return d.create(ctx, spec)
	}
	timeout := defaultStopTimeoutSeconds
	if err := d.cli.ContainerRestart(ctx, existing.ID, container.StopOptions{Timeout: &timeout}); err != nil {
		return fmt.Errorf("supervisor: restarting container %q: %w", spec.ContainerName, err)
	}
	return nil
}

// Status reports running state without changing it. When no container exists
// for the dep, Version is returned empty (we have nothing concrete to
// report — the spec.Image is what we WOULD start, not what is running).
//
// We still hold the per-DepID lock here for read-after-write consistency:
// a concurrent Ensure must not see the "no container, but in flight" middle
// state.
func (d *DockerDriver) Status(ctx context.Context, depID string) (bool, string, string, error) {
	spec, ok := d.services[depID]
	if !ok {
		return false, "", "", fmt.Errorf("supervisor: unknown depId %q", depID)
	}

	mu := d.lockFor(depID)
	mu.Lock()
	defer mu.Unlock()

	existing, err := d.findContainer(ctx, spec)
	if err != nil {
		return false, "", "", err
	}
	if existing == nil {
		return false, "", "", nil
	}
	running := existing.State == "running"
	endpoint := ""
	if running {
		endpoint = endpointFor(spec)
	}
	return running, spec.Image, endpoint, nil
}

// Ping reports whether the underlying docker daemon is reachable. The
// supervisor /health endpoint hits this with a 250ms deadline so a wedged
// daemon flips the health probe to non-200 quickly.
func (d *DockerDriver) Ping(ctx context.Context) error {
	return d.cli.Ping(ctx)
}

// Close releases the underlying Docker client.
func (d *DockerDriver) Close() error {
	return d.cli.Close()
}

// AllowedDepIDs returns the supervisor's authoritative DepID allowlist,
// derived from the services map. Used to seed Server.allowedDepIDs from
// cmd/supervisor/main.go so the two cannot drift.
func (d *DockerDriver) AllowedDepIDs() []string {
	out := make([]string, 0, len(d.services))
	for id := range d.services {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (d *DockerDriver) findContainer(ctx context.Context, spec ServiceSpec) (*container.Summary, error) {
	args := filters.NewArgs()
	// The "name" filter in ContainerList is a substring match (e.g.
	// "lit-ledger-calibre" would also surface "lit-ledger-calibre-evil"
	// if such a container existed). The label filter narrows to ones we
	// manage, but we still loop and compare the trimmed name exactly to
	// guarantee we never touch a foreign container that happens to
	// substring-match our prefix.
	args.Add("name", spec.ContainerName)
	args.Add("label", fmt.Sprintf("%s=%s", managedByLabel, managedByValue))

	list, err := d.cli.ContainerList(ctx, container.ListOptions{
		All:     true,
		Filters: args,
	})
	if err != nil {
		return nil, fmt.Errorf("supervisor: listing containers for %q: %w", spec.ContainerName, err)
	}
	for i := range list {
		// Docker prepends "/" to container names in the list response.
		// Exact-string compare after the trim is required for
		// substring-safety; see the rationale on args.Add("name", ...) above.
		for _, name := range list[i].Names {
			if strings.TrimPrefix(name, "/") == spec.ContainerName {
				return &list[i], nil
			}
		}
	}
	return nil, nil
}

func (d *DockerDriver) create(ctx context.Context, spec ServiceSpec) error {
	containerCfg := &container.Config{
		Image:        spec.Image,
		Env:          append([]string(nil), spec.Env...),
		Labels:       cloneLabels(spec.Labels),
		ExposedPorts: spec.ExposedPorts,
		Healthcheck:  spec.HealthCheck,
	}

	hostCfg := &container.HostConfig{
		Mounts:         append([]mount.Mount(nil), spec.Mounts...),
		ReadonlyRootfs: spec.ReadOnlyRootFS,
		Tmpfs:          cloneStringMap(spec.Tmpfs),
		// Defense in depth:
		//  - Privileged stays false. We do not need privileged for
		//    Calibre or Ollama; if a future dep claims to need it,
		//    that is a security review gate.
		//  - CapDrop ALL strips ambient capabilities; CapAdd only what
		//    the workload actually needs (none for these two deps).
		//  - SecurityOpt no-new-privileges blocks suid escalation.
		Privileged:  false,
		CapDrop:     []string{"ALL"},
		SecurityOpt: []string{"no-new-privileges"},
		// Use the supervisor-managed shared bridge by name; never host
		// networking, never the default bridge (which would collide with
		// other docker-compose stacks on the same host).
		NetworkMode:   container.NetworkMode(networkName()),
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
	}

	netCfg := &networktypes.NetworkingConfig{
		EndpointsConfig: map[string]*networktypes.EndpointSettings{
			networkName(): {
				Aliases: []string{spec.ContainerName},
			},
		},
	}

	resp, err := d.cli.ContainerCreate(ctx, containerCfg, hostCfg, netCfg, nil, spec.ContainerName)
	if err != nil {
		// Detect "name already in use" / "Conflict" so a foreign container
		// squatting our canonical name produces an obvious operator-facing
		// error rather than a generic "creating container failed". We log
		// loudly so the security event is visible in the supervisor logs;
		// findContainer's label filter would NOT have surfaced this
		// container (it has no managed-by label), so the operator must
		// inspect manually.
		if isNameConflictErr(err) {
			log.Printf("supervisor: SECURITY EVENT: container name %q is taken by a non-managed container; refusing to act", spec.ContainerName)
			return fmt.Errorf("supervisor: a foreign container named %q is blocking auto-host; investigate manually: %w", spec.ContainerName, err)
		}
		return fmt.Errorf("supervisor: creating container %q: %w", spec.ContainerName, err)
	}
	if err := d.cli.ContainerStart(ctx, resp.ID, container.StartOptions{}); err != nil {
		// Best-effort: leave the container in place so the operator can
		// docker logs it; we just report the start failure upward.
		return fmt.Errorf("supervisor: starting container %q: %w", spec.ContainerName, err)
	}
	return nil
}

// isNameConflictErr reports whether err looks like a docker SDK
// "name already in use" / 409 Conflict error. We accept both the typed
// cerrdefs.IsConflict signal AND a substring fallback because the SDK has
// historically returned conflict errors via different code paths and the
// substring is stable across versions.
func isNameConflictErr(err error) bool {
	if err == nil {
		return false
	}
	if cerrdefs.IsConflict(err) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "is already in use") || strings.Contains(msg, "Conflict.")
}

func networkName() string {
	return envOr("SUPERVISOR_NETWORK_NAME", supervisorNetworkName)
}

// endpointFor returns the in-network address lit-ledger should use to reach
// the dep. Container DNS gives us hostname == container name on the shared
// bridge. We pick the first exposed TCP port deterministically.
func endpointFor(spec ServiceSpec) string {
	port := firstTCPPort(spec.ExposedPorts)
	if port == "" {
		return ""
	}
	scheme := "http"
	return fmt.Sprintf("%s://%s:%s", scheme, spec.ContainerName, port)
}

func firstTCPPort(set nat.PortSet) string {
	if len(set) == 0 {
		return ""
	}
	keys := make([]string, 0, len(set))
	for p := range set {
		keys = append(keys, string(p))
	}
	sort.Strings(keys)
	for _, k := range keys {
		// k is like "8080/tcp".
		parts := strings.SplitN(k, "/", 2)
		if len(parts) != 2 || parts[1] != "tcp" {
			continue
		}
		return parts[0]
	}
	return ""
}

func cloneLabels(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
