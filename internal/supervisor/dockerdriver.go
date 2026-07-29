package supervisor

// PHASE-4 NOTE (plan deviation): the original plan sketched a
// "docker compose"-shell-out implementation. This file uses the typed
// Docker SDK instead, per the plan's later note "NOT shell-out — typed
// API, no argv parsing." Avoiding argv assembly removes a class of
// command-injection footguns that any future spec-generator would
// otherwise have to defend against.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sort"
	"strings"
	"sync"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/mount"
	networktypes "github.com/docker/docker/api/types/network"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"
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
	ContainerLogs(ctx context.Context, containerID string, options container.LogsOptions) (io.ReadCloser, error)
	// ImageInspect probes whether an image already exists in the local
	// docker store. Returning a not-found error (cerrdefs.IsNotFound) is
	// the prePullImage signal to invoke ImagePull. The variadic option
	// shape mirrors the SDK; the supervisor never passes options.
	ImageInspect(ctx context.Context, imageID string) (image.InspectResponse, error)
	// ImagePull streams a pull progress body. Callers MUST drain (and
	// close) the returned ReadCloser; the docker daemon does not finish
	// the pull until the stream is consumed end-to-end.
	ImagePull(ctx context.Context, refStr string, options image.PullOptions) (io.ReadCloser, error)
	// Ping is the cheapest "is the daemon alive" probe the SDK exposes;
	// /health uses it to refuse 200 when docker is unreachable. Tests that
	// stub dockerAPI must implement it (the in-memory fake just returns nil).
	Ping(ctx context.Context) error
	Close() error
}

type imagePullMessage struct {
	Status      string `json:"status"`
	ID          string `json:"id"`
	Progress    string `json:"progress"`
	Error       string `json:"error"`
	ErrorDetail *struct {
		Message string `json:"message"`
	} `json:"errorDetail"`
}

const (
	FailureKindRestartLoop                    = "restart-loop"
	FailureKindRuntimeSpecIncompatible        = "runtime-spec-incompatible"
	FailureKindDataDirUnwritable              = "data-dir-unwritable"
	supervisorLogTailLabel                    = "lit-ledger.last-log-tail"
	defaultContainerLogTailLines       string = "20"
	diagnosticRestartCountToken        string = "restartCount="
)

// DockerDriver is the production Driver, talking to the host Docker daemon
// over /var/run/docker.sock (mounted only into the supervisor container —
// the lit-ledger main image NEVER sees it; that invariant is enforced by
// scripts/lint-no-docker-socket-in-main.sh in Phase 8).
type DockerDriver struct {
	cli      dockerAPI
	services map[string]ServiceSpec
	logger   *slog.Logger

	// depLocksMu guards depLocks itself (the map). Each per-DepID *sync.Mutex
	// inside the map serializes Ensure/Stop/Restart/Status calls for that
	// single DepID. Without it, two concurrent Ensure(calibre) calls can both
	// observe "no container exists" and both call ContainerCreate, leaving
	// the second create to fail with a name-conflict and an inconsistent
	// state. We hold the per-DepID lock for the duration of the SDK calls.
	depLocksMu sync.Mutex
	depLocks   map[string]*depLock
}

type depLock struct {
	ch chan struct{}
}

func newDepLock() *depLock {
	ch := make(chan struct{}, 1)
	ch <- struct{}{}
	return &depLock{ch: ch}
}

func (l *depLock) Lock(ctx context.Context) error {
	if l == nil {
		return nil
	}
	select {
	case <-l.ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *depLock) Unlock() {
	if l == nil {
		return
	}
	select {
	case l.ch <- struct{}{}:
	default:
		panic("supervisor: dep lock unlocked while not held")
	}
}

// SetLogger overrides the default no-op logger. Pass nil to leave the
// existing logger in place.
func (d *DockerDriver) SetLogger(logger *slog.Logger) {
	if logger != nil {
		d.logger = logger
	}
}

// lockFor returns the per-DepID mutex, creating it lazily on first use.
// Locks are never deleted; the map is at most |services| entries.
func (d *DockerDriver) lockFor(depID string) *depLock {
	d.depLocksMu.Lock()
	defer d.depLocksMu.Unlock()
	mu, ok := d.depLocks[depID]
	if !ok {
		mu = newDepLock()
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
// Required environment variables (production docker-compose.yml /
// docker-compose.dev-deps.yml set these on the supervisor container):
//
//   - SUPERVISOR_IMAGE_CALIBRE             (default: linuxserver/calibre:9.11.0)
//   - SUPERVISOR_IMAGE_OLLAMA              (default: ollama/ollama:0.32.0)
//   - SUPERVISOR_CALIBRE_CONFIG_HOST_PATH  (REQUIRED — host filesystem path
//     bind-mounted into /config on the Calibre container; the
//     supervisor forwards this to the host docker daemon, never reads it
//     itself)
//   - SUPERVISOR_OLLAMA_STORAGE_MODE       (default: bind; bind|volume)
//   - SUPERVISOR_OLLAMA_DATA_HOST_PATH     (REQUIRED in bind mode — host
//     filesystem path bind-mounted into /root/.ollama on the Ollama
//     container; same semantics)
//   - SUPERVISOR_OLLAMA_DATA_VOLUME_NAME   (default: ollama-data; used in
//     volume mode)
//   - SUPERVISOR_NETWORK_NAME              (default: lit-ledger-deps)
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
		depLocks: make(map[string]*depLock),
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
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
	if err := mu.Lock(ctx); err != nil {
		return false, "", "", fmt.Errorf("supervisor: acquiring lock for %q: %w", depID, err)
	}
	defer mu.Unlock()

	existing, err := d.findContainer(ctx, spec)
	if err != nil {
		return false, "", "", err
	}

	if existing != nil {
		needsRecreate, err := d.needsRecreate(ctx, existing.ID, spec)
		if err != nil {
			return false, "", "", err
		}
		if needsRecreate {
			d.logger.Info(
				"supervisor: recreating managed dependency container to apply immutable docker spec changes",
				slog.String("container_name", spec.ContainerName),
			)
			if err := d.recreate(ctx, existing.ID, spec); err != nil {
				return false, "", "", fmt.Errorf("supervisor: recreating container %q: %w", spec.ContainerName, err)
			}
			return true, spec.Image, endpointFor(spec), nil
		}
		if existing.State == "running" {
			return true, spec.Image, endpointFor(spec), nil
		}
		if err := d.cli.ContainerStart(ctx, existing.ID, container.StartOptions{}); err != nil {
			if isStaleNetworkErr(err) {
				d.logger.Warn(
					"supervisor: recreating managed dependency container after stale docker network attachment",
					slog.String("container_name", spec.ContainerName),
					slog.Any("err", err),
				)
				if rerr := d.recreate(ctx, existing.ID, spec); rerr != nil {
					return false, "", "", fmt.Errorf(
						"supervisor: starting existing container %q failed due to stale docker network and recreate failed: %w",
						spec.ContainerName,
						rerr,
					)
				}
				return true, spec.Image, endpointFor(spec), nil
			}
			return false, "", "", fmt.Errorf("supervisor: starting existing container %q: %w", spec.ContainerName, err)
		}
		return true, spec.Image, endpointFor(spec), nil
	}

	// Pre-pull before create so a missing/typo'd image tag surfaces as an
	// actionable "not pullable" error instead of the generic
	// `No such image: <tag>` returned by ContainerCreate. Upper-level
	// backoff handles transient pull failures (network blips); this path
	// only differentiates "tag does not exist" vs "image already present".
	if err := d.prePullImage(ctx, spec.Image); err != nil {
		return false, "", "", err
	}
	if err := d.create(ctx, spec); err != nil {
		return false, "", "", err
	}
	return true, spec.Image, endpointFor(spec), nil
}

// prePullImage ensures the image is present in the local docker store
// before ContainerCreate runs. imageRef is a Docker image reference
// (e.g. "linuxserver/calibre:9.11.0") — same shape ImagePull's refStr
// expects. A successful ImageInspect short-circuits (image already
// cached); a not-found error triggers a streaming ImagePull whose
// progress body is fully drained before return so the daemon finishes
// the pull operation. Any other ImageInspect error or a pull failure
// is wrapped into an actionable error naming the image reference. The
// single retry budget is intentionally absent here: transient pull
// failures are the upper-level backoff caller's problem, while a 404
// on the tag itself is permanent and demands operator action.
func (d *DockerDriver) prePullImage(ctx context.Context, imageRef string) error {
	// Pre-canceled ctx must short-circuit so an aborted reconciler tick
	// does not bill an inspect or pull call to the daemon.
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := d.cli.ImageInspect(ctx, imageRef); err == nil {
		return nil
	} else if !cerrdefs.IsNotFound(err) {
		return fmt.Errorf("supervisor: image %q not pullable: %w", imageRef, err)
	}

	rc, err := d.cli.ImagePull(ctx, imageRef, image.PullOptions{})
	if err != nil {
		return fmt.Errorf("supervisor: image %q not pullable: %w", imageRef, err)
	}
	d.logger.Info("supervisor: pulling image", slog.String("image", imageRef))
	// Drain and parse the progress stream so the daemon completes the
	// pull and operators can see the current layer/status in supervisor
	// logs instead of a silent 5-minute wait.
	scanner := bufio.NewScanner(rc)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var streamErr error
	for scanner.Scan() {
		var msg imagePullMessage
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			d.logger.Debug("supervisor: image pull emitted non-json progress line",
				slog.String("image", imageRef),
				slog.String("line", string(scanner.Bytes())),
				slog.Any("err", err),
			)
			continue
		}
		if msg.Error != "" {
			streamErr = fmt.Errorf("supervisor: image %q not pullable: %s", imageRef, imagePullErrorMessage(msg))
			break
		}
		if msg.Status == "" {
			continue
		}
		attrs := []slog.Attr{
			slog.String("image", imageRef),
			slog.String("status", msg.Status),
		}
		if msg.ID != "" {
			attrs = append(attrs, slog.String("layer", msg.ID))
		}
		if msg.Progress != "" {
			attrs = append(attrs, slog.String("progress", msg.Progress))
		}
		d.logger.Info("supervisor: image pull progress", attrsToArgs(attrs)...)
	}
	if scanErr := scanner.Err(); scanErr != nil && streamErr == nil {
		streamErr = scanErr
	}
	closeErr := rc.Close()
	if err := errors.Join(streamErr, closeErr); err != nil {
		// If the ctx was canceled mid-drain, return the canonical
		// ctx.Err() so callers (reconciler backoff) can distinguish
		// cancellation from a real "not pullable" outcome.
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		return fmt.Errorf("supervisor: image %q not pullable: %w", imageRef, err)
	}
	d.logger.Info("supervisor: image pulled", slog.String("image", imageRef))
	return nil
}

func imagePullErrorMessage(msg imagePullMessage) string {
	if msg.ErrorDetail != nil && strings.TrimSpace(msg.ErrorDetail.Message) != "" {
		return strings.TrimSpace(msg.ErrorDetail.Message)
	}
	return strings.TrimSpace(msg.Error)
}

func attrsToArgs(attrs []slog.Attr) []any {
	out := make([]any, 0, len(attrs))
	for _, attr := range attrs {
		out = append(out, attr)
	}
	return out
}

// Stop gracefully stops the dep. No-op if not running. Serializes on the
// per-DepID mutex to avoid interleaving with a concurrent Ensure/Restart.
func (d *DockerDriver) Stop(ctx context.Context, depID string) error {
	spec, ok := d.services[depID]
	if !ok {
		return fmt.Errorf("supervisor: unknown depId %q", depID)
	}

	mu := d.lockFor(depID)
	if err := mu.Lock(ctx); err != nil {
		return fmt.Errorf("supervisor: acquiring lock for %q: %w", depID, err)
	}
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
	if err := mu.Lock(ctx); err != nil {
		return fmt.Errorf("supervisor: acquiring lock for %q: %w", depID, err)
	}
	defer mu.Unlock()

	existing, err := d.findContainer(ctx, spec)
	if err != nil {
		return err
	}
	if existing == nil {
		if err := d.prePullImage(ctx, spec.Image); err != nil {
			return err
		}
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
	if err := mu.Lock(ctx); err != nil {
		return false, "", "", fmt.Errorf("supervisor: acquiring lock for %q: %w", depID, err)
	}
	defer mu.Unlock()

	existing, err := d.findContainer(ctx, spec)
	if err != nil {
		return false, "", "", err
	}
	if existing == nil {
		return false, "", "", nil
	}
	inspect, err := d.inspectContainer(ctx, existing.ID, spec)
	if err != nil {
		return false, spec.Image, "", err
	}
	version := spec.Image
	if inspect.Config != nil && strings.TrimSpace(inspect.Config.Image) != "" {
		version = inspect.Config.Image
	}
	if err := statusErrorForInspect(spec, inspect); err != nil {
		return false, version, "", err
	}
	if inspect.State != nil && (inspect.State.Status == "running" || inspect.State.Running) {
		return true, version, endpointFor(spec), nil
	}
	return false, version, "", nil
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
		PortBindings:   clonePortMap(spec.PortBindings),
		ReadonlyRootfs: spec.ReadOnlyRootFS,
		Tmpfs:          cloneStringMap(spec.Tmpfs),
		Privileged:     spec.Privileged,
		CapDrop:        append([]string(nil), spec.CapDrop...),
		SecurityOpt:    append([]string(nil), spec.SecurityOpt...),
		ShmSize:        spec.ShmSize,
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
			d.logger.Error("supervisor: SECURITY EVENT: container name is taken by a non-managed container; refusing to act",
				slog.String("container_name", spec.ContainerName),
			)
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

func (d *DockerDriver) recreate(ctx context.Context, containerID string, spec ServiceSpec) error {
	// Pull the replacement image before destroying the old container. If
	// the configured tag is typoed, rate-limited, or otherwise unavailable,
	// the currently-working dep should remain available for operator
	// rollback rather than being deleted first.
	if err := d.prePullImage(ctx, spec.Image); err != nil {
		return err
	}
	if err := d.cli.ContainerRemove(ctx, containerID, container.RemoveOptions{Force: true}); err != nil {
		return fmt.Errorf("supervisor: removing stale container %q: %w", spec.ContainerName, err)
	}
	if err := d.create(ctx, spec); err != nil {
		return err
	}
	return nil
}

func (d *DockerDriver) needsRecreate(ctx context.Context, containerID string, spec ServiceSpec) (bool, error) {
	inspect, err := d.cli.ContainerInspect(ctx, containerID)
	if err != nil {
		return false, fmt.Errorf("supervisor: inspecting container %q: %w", spec.ContainerName, err)
	}
	if inspect.HostConfig == nil {
		return true, nil
	}
	if inspect.Config != nil && strings.TrimSpace(inspect.Config.Image) != "" && inspect.Config.Image != spec.Image {
		return true, nil
	}
	if inspect.Config == nil {
		return true, nil
	}
	expectedNetwork := networkName()
	if inspect.HostConfig.NetworkMode != container.NetworkMode(expectedNetwork) {
		return true, nil
	}
	if inspect.HostConfig.ReadonlyRootfs != spec.ReadOnlyRootFS {
		return true, nil
	}
	if !portMapsEqual(inspect.HostConfig.PortBindings, spec.PortBindings) {
		return true, nil
	}
	if !mountsEqual(inspect.HostConfig.Mounts, spec.Mounts) {
		return true, nil
	}
	if !stringMapsEqual(inspect.HostConfig.Tmpfs, spec.Tmpfs) {
		return true, nil
	}
	if !envContainsRequiredEntries(inspect.Config.Env, spec.Env) {
		return true, nil
	}
	if !stringMapContainsAll(inspect.Config.Labels, spec.Labels) {
		return true, nil
	}
	if !portSetsEqual(inspect.Config.ExposedPorts, spec.ExposedPorts) {
		return true, nil
	}
	if !healthchecksEqual(inspect.Config.Healthcheck, spec.HealthCheck) {
		return true, nil
	}
	if !stringSlicesEqual(inspect.HostConfig.SecurityOpt, spec.SecurityOpt) {
		return true, nil
	}
	if !stringSlicesEqual(inspect.HostConfig.CapDrop, spec.CapDrop) {
		return true, nil
	}
	if inspect.HostConfig.Privileged != spec.Privileged {
		return true, nil
	}
	if inspect.HostConfig.ShmSize != spec.ShmSize {
		return true, nil
	}
	if !restartPoliciesEqual(inspect.HostConfig.RestartPolicy, container.RestartPolicy{Name: container.RestartPolicyUnlessStopped}) {
		return true, nil
	}
	if inspect.NetworkSettings == nil {
		return true, nil
	}
	attachment, attached := inspect.NetworkSettings.Networks[expectedNetwork]
	if !attached {
		return true, nil
	}
	return !endpointAliasesContain(attachment, spec.ContainerName), nil
}

func (d *DockerDriver) inspectContainer(ctx context.Context, containerID string, spec ServiceSpec) (container.InspectResponse, error) {
	inspect, err := d.cli.ContainerInspect(ctx, containerID)
	if err != nil {
		return container.InspectResponse{}, fmt.Errorf("supervisor: inspecting container %q: %w", spec.ContainerName, err)
	}
	logTail := d.fetchContainerLogTail(ctx, containerID)
	if logTail != "" {
		if inspect.Config == nil {
			inspect.Config = &container.Config{}
		}
		if inspect.Config.Labels == nil {
			inspect.Config.Labels = map[string]string{}
		}
		inspect.Config.Labels[supervisorLogTailLabel] = logTail
	}
	return inspect, nil
}

func assertInspectHealthy(inspect container.InspectResponse, spec ServiceSpec) error {
	if inspect.State == nil {
		return fmt.Errorf("supervisor: container %q has no docker state%s", spec.ContainerName, formatInspectDiagnostic(inspect))
	}
	if inspect.State.Health == nil || inspect.State.Health.Status == container.NoHealthcheck || inspect.State.Health.Status == "" {
		return nil
	}
	if inspect.State.Health.Status == container.Healthy {
		return nil
	}
	return fmt.Errorf("supervisor: container %q health is %s%s%s",
		spec.ContainerName,
		inspect.State.Health.Status,
		formatInspectDiagnostic(inspect),
		formatHealthTail(inspect.State.Health),
	)
}

func statusErrorForInspect(spec ServiceSpec, inspect container.InspectResponse) error {
	if inspect.State == nil {
		return fmt.Errorf("supervisor: container %q has no docker state%s", spec.ContainerName, formatInspectDiagnostic(inspect))
	}
	if inspect.State.Status == "running" || inspect.State.Running {
		return assertInspectHealthy(inspect, spec)
	}
	if inspect.State.Status == "restarting" || inspect.State.Restarting {
		return fmt.Errorf("supervisor: container %q is restarting%s", spec.ContainerName, formatInspectDiagnostic(inspect))
	}
	return fmt.Errorf("supervisor: container %q is not running%s", spec.ContainerName, formatInspectDiagnostic(inspect))
}

// FormatStatusErrorForInspect formats the same operator-facing diagnostic that
// DockerDriver.Status returns for a non-healthy inspected container. It exists
// so API remediation tests can pin to the real supervisor error shape without
// depending on an unexported DockerDriver test seam.
func FormatStatusErrorForInspect(spec ServiceSpec, inspect container.InspectResponse) error {
	return statusErrorForInspect(spec, inspect)
}

func formatHealthTail(health *container.Health) string {
	if health == nil || len(health.Log) == 0 {
		return ""
	}
	last := health.Log[len(health.Log)-1]
	if last == nil {
		return ""
	}
	output := strings.TrimSpace(last.Output)
	if output == "" {
		return fmt.Sprintf(" (last probe exit=%d)", last.ExitCode)
	}
	output = strings.Join(strings.Fields(output), " ")
	if len(output) > 240 {
		output = output[:240] + "..."
	}
	return fmt.Sprintf(" (last probe exit=%d output=%q)", last.ExitCode, output)
}

func formatInspectDiagnostic(inspect container.InspectResponse) string {
	parts := make([]string, 0, 7)
	if kind, ok := classifyInspectFailure(inspect); ok {
		parts = append(parts, fmt.Sprintf("kind=%s", kind))
	}
	if inspect.State != nil {
		parts = append(parts, fmt.Sprintf("state=%s", inspect.State.Status))
		parts = append(parts, fmt.Sprintf("%s%d", diagnosticRestartCountToken, inspect.RestartCount))
		parts = append(parts, fmt.Sprintf("exitCode=%d", inspect.State.ExitCode))
		if msg := strings.TrimSpace(inspect.State.Error); msg != "" {
			parts = append(parts, fmt.Sprintf("error=%q", msg))
		}
		if ts := strings.TrimSpace(inspect.State.StartedAt); ts != "" {
			parts = append(parts, fmt.Sprintf("startedAt=%s", ts))
		}
		if ts := strings.TrimSpace(inspect.State.FinishedAt); ts != "" {
			parts = append(parts, fmt.Sprintf("finishedAt=%s", ts))
		}
	}
	if mounts := formatMountSummary(inspect.Mounts); mounts != "" {
		parts = append(parts, fmt.Sprintf("mounts=%s", mounts))
	}
	if logTail := strings.TrimSpace(containerLogTail(inspect)); logTail != "" {
		parts = append(parts, fmt.Sprintf("logTail=%q", logTail))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, " ") + ")"
}

func classifyInspectFailure(inspect container.InspectResponse) (string, bool) {
	logTail := strings.TrimSpace(containerLogTail(inspect))
	if logTail != "" {
		if strings.Contains(logTail, "/run/s6/basedir/bin/init: Permission denied") ||
			strings.Contains(logTail, "Read-only file system") ||
			strings.Contains(logTail, "s6-applyuidgid") ||
			strings.Contains(logTail, "set supplementary group list") ||
			strings.Contains(logTail, "chown failed") ||
			strings.Contains(logTail, "/run/dbus") ||
			strings.Contains(logTail, "dbus-daemon") {
			return FailureKindRuntimeSpecIncompatible, true
		}
		if strings.Contains(logTail, "open /root/.ollama/id_ed25519: permission denied") ||
			strings.Contains(logTail, "open /config/") {
			return FailureKindDataDirUnwritable, true
		}
	}
	if inspect.State != nil && (inspect.State.Status == "restarting" || inspect.State.Restarting || inspect.RestartCount > 0) {
		return FailureKindRestartLoop, true
	}
	return "", false
}

func containerLogTail(inspect container.InspectResponse) string {
	if inspect.Config == nil || inspect.Config.Labels == nil {
		return ""
	}
	return strings.TrimSpace(inspect.Config.Labels[supervisorLogTailLabel])
}

func (d *DockerDriver) fetchContainerLogTail(ctx context.Context, containerID string) string {
	rc, err := d.cli.ContainerLogs(ctx, containerID, container.LogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Tail:       defaultContainerLogTailLines,
	})
	if err != nil {
		return ""
	}
	defer func() {
		_ = rc.Close()
	}()
	raw, err := io.ReadAll(rc)
	if err != nil || len(raw) == 0 {
		return ""
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if _, err := stdcopy.StdCopy(&stdout, &stderr, bytes.NewReader(raw)); err == nil {
		raw = append(stdout.Bytes(), stderr.Bytes()...)
	}
	return formatLogTail(string(raw))
}

func formatLogTail(raw string) string {
	if raw == "" {
		return ""
	}
	lines := strings.Split(raw, "\n")
	trimmed := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		trimmed = append(trimmed, line)
	}
	if len(trimmed) == 0 {
		return ""
	}
	if len(trimmed) > 4 {
		trimmed = trimmed[len(trimmed)-4:]
	}
	out := strings.Join(trimmed, " | ")
	if len(out) > 240 {
		out = out[:240] + "..."
	}
	return out
}

func formatMountSummary(mounts []container.MountPoint) string {
	if len(mounts) == 0 {
		return ""
	}
	entries := make([]string, 0, len(mounts))
	for _, mountPoint := range mounts {
		mountType := strings.TrimSpace(string(mountPoint.Type))
		if mountType == "" {
			mountType = "mount"
		}
		mode := "rw"
		if !mountPoint.RW {
			mode = "ro"
		}
		source := strings.TrimSpace(mountPoint.Source)
		dest := strings.TrimSpace(mountPoint.Destination)
		switch {
		case source != "" && dest != "":
			entries = append(entries, fmt.Sprintf("%s:%s->%s(%s)", mountType, source, dest, mode))
		case dest != "":
			entries = append(entries, fmt.Sprintf("%s:%s(%s)", mountType, dest, mode))
		default:
			entries = append(entries, fmt.Sprintf("%s(%s)", mountType, mode))
		}
	}
	sort.Strings(entries)
	return "[" + strings.Join(entries, ", ") + "]"
}

func endpointAliasesContain(endpoint *networktypes.EndpointSettings, alias string) bool {
	if endpoint == nil {
		return false
	}
	for _, candidate := range endpoint.Aliases {
		if candidate == alias {
			return true
		}
	}
	return false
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

func isStaleNetworkErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "failed to set up container networking") &&
		strings.Contains(msg, "network ") &&
		strings.Contains(msg, " not found")
}

func networkName() string {
	return envOr("SUPERVISOR_NETWORK_NAME", supervisorNetworkName)
}

// endpointFor returns the in-network address lit-ledger should use to reach
// the dep. Container DNS gives us hostname == container name on the shared
// bridge. EndpointScheme/EndpointPort let a service pin a non-default public
// surface (for example Calibre's documented HTTPS GUI on 8181) without tying
// the response shape to the first exposed port.
func endpointFor(spec ServiceSpec) string {
	port := strings.TrimSpace(spec.EndpointPort)
	if port == "" {
		port = firstTCPPort(spec.ExposedPorts)
	}
	if port == "" {
		return ""
	}
	scheme := strings.TrimSpace(spec.EndpointScheme)
	if scheme == "" {
		scheme = "http"
	}
	if spec.EndpointMode == endpointModeHost {
		bindings := spec.PortBindings[nat.Port(port+"/tcp")]
		if len(bindings) == 0 || strings.TrimSpace(bindings[0].HostPort) == "" {
			return ""
		}
		host := strings.TrimSpace(spec.EndpointHost)
		if host == "" || host == "0.0.0.0" || host == "::" {
			host = "127.0.0.1"
		}
		if ip := net.ParseIP(host); ip != nil && strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		return fmt.Sprintf("%s://%s:%s", scheme, host, bindings[0].HostPort)
	}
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

func clonePortMap(in nat.PortMap) nat.PortMap {
	if len(in) == 0 {
		return nil
	}
	out := make(nat.PortMap, len(in))
	for port, bindings := range in {
		out[port] = append([]nat.PortBinding(nil), bindings...)
	}
	return out
}

func stringMapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		if bv, ok := b[k]; !ok || av != bv {
			return false
		}
	}
	return true
}

func stringMapContainsAll(have, want map[string]string) bool {
	for key, value := range want {
		if have == nil {
			return false
		}
		if got, ok := have[key]; !ok || got != value {
			return false
		}
	}
	return true
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func envContainsRequiredEntries(have, want []string) bool {
	if len(want) == 0 {
		return true
	}

	actualKV := make(map[string]string, len(have))
	actualBare := make(map[string]struct{}, len(have))
	for _, entry := range have {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			actualBare[entry] = struct{}{}
			continue
		}
		actualKV[key] = value
	}

	for _, entry := range want {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			if _, exists := actualBare[entry]; !exists {
				return false
			}
			continue
		}
		if got, exists := actualKV[key]; !exists || got != value {
			return false
		}
	}
	return true
}

func portSetsEqual(a, b nat.PortSet) bool {
	if len(a) != len(b) {
		return false
	}
	for port := range a {
		if _, ok := b[port]; !ok {
			return false
		}
	}
	return true
}

func healthchecksEqual(a, b *container.HealthConfig) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return stringSlicesEqual(a.Test, b.Test) &&
		a.Interval == b.Interval &&
		a.Timeout == b.Timeout &&
		a.StartPeriod == b.StartPeriod &&
		a.Retries == b.Retries
}

func restartPoliciesEqual(a, b container.RestartPolicy) bool {
	return a.Name == b.Name && a.MaximumRetryCount == b.MaximumRetryCount
}

func mountsEqual(a, b []mount.Mount) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Type != b[i].Type ||
			a[i].Source != b[i].Source ||
			a[i].Target != b[i].Target ||
			a[i].ReadOnly != b[i].ReadOnly ||
			a[i].Consistency != b[i].Consistency {
			return false
		}
	}
	return true
}

func portMapsEqual(a, b nat.PortMap) bool {
	if len(a) != len(b) {
		return false
	}
	for port, aBindings := range a {
		bBindings, ok := b[port]
		if !ok || len(aBindings) != len(bBindings) {
			return false
		}
		for i := range aBindings {
			if aBindings[i].HostIP != bBindings[i].HostIP || aBindings[i].HostPort != bBindings[i].HostPort {
				return false
			}
		}
	}
	return true
}
