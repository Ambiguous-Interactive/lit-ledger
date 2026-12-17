package supervisor

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/mount"
	networktypes "github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// fakeDockerAPI is the test seam for DockerDriver; it pretends to be a
// Docker daemon and records the calls we made.
type fakeDockerAPI struct {
	mu sync.Mutex

	containers map[string]*container.Summary

	createCalls    []string
	createHostCfgs []*container.HostConfig
	containerCfgs  map[string]*container.Config
	hostCfgs       map[string]*container.HostConfig
	networkCfgs    map[string]*container.NetworkSettings
	inspectStates  map[string]*container.State
	restartCounts  map[string]int
	inspectMounts  map[string][]container.MountPoint
	logTails       map[string]string
	startCalls     []string
	stopCalls      []string
	stopOptions    []client.ContainerStopOptions
	restartCalls   []string
	restartOptions []client.ContainerStopOptions
	listCalls      int
	pingCalls      int
	pullCalls      []string
	inspectCalls   []string

	// images is the simulated local image store. Names present here cause
	// ImageInspect to succeed (cache hit); absent names produce a
	// cerrdefs.IsNotFound error so prePullImage falls through to
	// ImagePull. Default-zero (nil) → every inspect misses → every Ensure
	// goes through the pull branch (which the fake satisfies trivially).
	images   map[string]struct{}
	health   map[string]*container.Health
	pullBody string

	createErr  error
	startErr   error
	stopErr    error
	restartErr error
	listErr    error
	pingErr    error
	pullErr    error
	inspectErr error

	// createDelay is invoked inside ContainerCreate to let tests force
	// an interleaving between concurrent Ensure calls (I2 race test).
	createDelay time.Duration
}

func newFakeDockerAPI() *fakeDockerAPI {
	return &fakeDockerAPI{
		containers:    make(map[string]*container.Summary),
		containerCfgs: make(map[string]*container.Config),
		hostCfgs:      make(map[string]*container.HostConfig),
		networkCfgs:   make(map[string]*container.NetworkSettings),
		inspectStates: make(map[string]*container.State),
		restartCounts: make(map[string]int),
		inspectMounts: make(map[string][]container.MountPoint),
		logTails:      make(map[string]string),
		health:        make(map[string]*container.Health),
	}
}

func inspectNetworkSettings(netCfg *networktypes.NetworkingConfig) *container.NetworkSettings {
	settings := &container.NetworkSettings{Networks: map[string]*networktypes.EndpointSettings{}}
	if netCfg == nil {
		return settings
	}
	for name, endpoint := range netCfg.EndpointsConfig {
		settings.Networks[name] = endpoint
	}
	return settings
}

func expectedNetworkSettings(alias string) *container.NetworkSettings {
	return &container.NetworkSettings{
		Networks: map[string]*networktypes.EndpointSettings{
			networkName(): &networktypes.EndpointSettings{Aliases: []string{alias}},
		},
	}
}

func cloneInspectState(in *container.State) *container.State {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}

func mountPointsFromMounts(mounts []mount.Mount) []container.MountPoint {
	if len(mounts) == 0 {
		return nil
	}
	out := make([]container.MountPoint, 0, len(mounts))
	for _, m := range mounts {
		out = append(out, container.MountPoint{
			Type:        m.Type,
			Source:      m.Source,
			Destination: m.Target,
			RW:          !m.ReadOnly,
		})
	}
	return out
}

func cloneContainerConfig(in *container.Config) *container.Config {
	if in == nil {
		return nil
	}
	out := *in
	out.Env = append([]string(nil), in.Env...)
	out.Labels = cloneLabels(in.Labels)
	if len(in.ExposedPorts) > 0 {
		out.ExposedPorts = make(networktypes.PortSet, len(in.ExposedPorts))
		for port := range in.ExposedPorts {
			out.ExposedPorts[port] = struct{}{}
		}
	}
	if in.Healthcheck != nil {
		health := *in.Healthcheck
		health.Test = append([]string(nil), in.Healthcheck.Test...)
		out.Healthcheck = &health
	}
	return &out
}

func (f *fakeDockerAPI) ContainerCreate(_ context.Context, config *container.Config, hostCfg *container.HostConfig, netCfg *networktypes.NetworkingConfig, _ *ocispec.Platform, name string) (container.CreateResponse, error) {
	f.mu.Lock()
	delay := f.createDelay
	f.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return container.CreateResponse{}, f.createErr
	}
	// Reject duplicate names so (1) the I2 race test can detect a busted
	// lock and (2) the I8 squatter test triggers the conflict path. We
	// scan ALL containers, regardless of label, because docker rejects
	// name conflicts irrespective of who created the squatter.
	for _, c := range f.containers {
		for _, n := range c.Names {
			if strings.TrimPrefix(n, "/") == name {
				return container.CreateResponse{}, errors.New("Error response from daemon: Conflict. The container name is already in use")
			}
		}
	}
	f.createCalls = append(f.createCalls, name)
	f.createHostCfgs = append(f.createHostCfgs, hostCfg)
	id := "id-" + name
	f.containerCfgs[id] = cloneContainerConfig(config)
	f.hostCfgs[id] = hostCfg
	f.networkCfgs[id] = inspectNetworkSettings(netCfg)
	f.inspectMounts[id] = mountPointsFromMounts(hostCfg.Mounts)
	f.containers[id] = &container.Summary{
		ID:    id,
		Names: []string{"/" + name},
		Image: f.containerImageForName(name),
		State: "created",
		Labels: map[string]string{
			managedByLabel: managedByValue,
		},
	}
	return container.CreateResponse{ID: id}, nil
}

func (f *fakeDockerAPI) containerImageForName(name string) string {
	switch name {
	case "lit-ledger-calibre":
		return envOr("SUPERVISOR_IMAGE_CALIBRE", defaultCalibreImage)
	case "lit-ledger-ollama":
		return envOr("SUPERVISOR_IMAGE_OLLAMA", defaultOllamaImage)
	default:
		return ""
	}
}

func (f *fakeDockerAPI) ContainerInspect(_ context.Context, id string) (container.InspectResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.containers[id]; ok {
		state := cloneInspectState(f.inspectStates[id])
		if state == nil {
			state = &container.State{Status: c.State}
		}
		if state.Health == nil {
			state.Health = f.health[id]
		}
		return container.InspectResponse{
			ID:              c.ID,
			State:           state,
			HostConfig:      f.hostCfgs[id],
			RestartCount:    f.restartCounts[id],
			Config:          cloneContainerConfig(f.containerCfgs[id]),
			NetworkSettings: f.networkCfgs[id],
			Mounts:          append([]container.MountPoint(nil), f.inspectMounts[id]...),
		}, nil
	}
	return container.InspectResponse{}, errors.New("not found")
}

func (f *fakeDockerAPI) ContainerLogs(_ context.Context, id string, _ client.ContainerLogsOptions) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return io.NopCloser(strings.NewReader(f.logTails[id])), nil
}

func (f *fakeDockerAPI) ContainerList(_ context.Context, opts client.ContainerListOptions) ([]container.Summary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]container.Summary, 0, len(f.containers))
	// Honor name and label filters at least roughly so tests around
	// findContainer's substring-safety produce realistic results.
	wantName := ""
	wantLabel := ""
	for v := range opts.Filters["name"] {
		wantName = v
	}
	for v := range opts.Filters["label"] {
		wantLabel = v
	}
	for _, c := range f.containers {
		if wantName != "" {
			matched := false
			for _, n := range c.Names {
				if strings.Contains(strings.TrimPrefix(n, "/"), wantName) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		if wantLabel != "" {
			parts := strings.SplitN(wantLabel, "=", 2)
			if len(parts) == 2 {
				if got := c.Labels[parts[0]]; got != parts[1] {
					continue
				}
			}
		}
		out = append(out, *c)
	}
	return out, nil
}

func (f *fakeDockerAPI) ContainerStart(_ context.Context, id string, _ client.ContainerStartOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		err := f.startErr
		f.startErr = nil
		f.startCalls = append(f.startCalls, id)
		return err
	}
	f.startCalls = append(f.startCalls, id)
	if c, ok := f.containers[id]; ok {
		c.State = "running"
	}
	if state := f.inspectStates[id]; state != nil {
		state.Status = "running"
		state.Running = true
		state.Restarting = false
		state.ExitCode = 0
	}
	return nil
}

func (f *fakeDockerAPI) ContainerStop(_ context.Context, id string, opts client.ContainerStopOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopErr != nil {
		return f.stopErr
	}
	f.stopCalls = append(f.stopCalls, id)
	f.stopOptions = append(f.stopOptions, opts)
	if c, ok := f.containers[id]; ok {
		c.State = "exited"
	}
	if state := f.inspectStates[id]; state != nil {
		state.Status = "exited"
		state.Running = false
		state.Restarting = false
	}
	return nil
}

func (f *fakeDockerAPI) ContainerRestart(_ context.Context, id string, opts client.ContainerStopOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.restartErr != nil {
		return f.restartErr
	}
	f.restartCalls = append(f.restartCalls, id)
	f.restartOptions = append(f.restartOptions, opts)
	if c, ok := f.containers[id]; ok {
		c.State = "running"
	}
	f.restartCounts[id]++
	if state := f.inspectStates[id]; state != nil {
		state.Status = "running"
		state.Running = true
		state.Restarting = false
		state.ExitCode = 0
	}
	return nil
}

func (f *fakeDockerAPI) ContainerRemove(_ context.Context, id string, _ client.ContainerRemoveOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.containers, id)
	delete(f.containerCfgs, id)
	delete(f.hostCfgs, id)
	delete(f.networkCfgs, id)
	delete(f.inspectStates, id)
	delete(f.restartCounts, id)
	delete(f.inspectMounts, id)
	delete(f.logTails, id)
	return nil
}

func (f *fakeDockerAPI) ImageInspect(_ context.Context, ref string) (image.InspectResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inspectCalls = append(f.inspectCalls, ref)
	if f.inspectErr != nil {
		return image.InspectResponse{}, f.inspectErr
	}
	if _, ok := f.images[ref]; ok {
		return image.InspectResponse{ID: "sha256:" + ref}, nil
	}
	return image.InspectResponse{}, cerrdefs.ErrNotFound
}

func (f *fakeDockerAPI) ImagePull(_ context.Context, ref string, _ client.ImagePullOptions) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pullErr != nil {
		return nil, f.pullErr
	}
	f.pullCalls = append(f.pullCalls, ref)
	if f.images == nil {
		f.images = make(map[string]struct{})
	}
	f.images[ref] = struct{}{}
	return io.NopCloser(strings.NewReader(f.pullBody)), nil
}

func (f *fakeDockerAPI) Ping(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pingCalls++
	return f.pingErr
}

func (f *fakeDockerAPI) Close() error { return nil }

// addForeignContainer pretends an out-of-band container is squatting our
// canonical name (no managed-by label). Used by the I8 conflict test and
// by I7's substring-safety test.
func (f *fakeDockerAPI) addForeignContainer(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := "foreign-" + name
	f.containers[id] = &container.Summary{
		ID:     id,
		Names:  []string{"/" + name},
		State:  "running",
		Labels: nil,
	}
}

// TestMain pins the supervisor bind/storage envs for the entire package run.
// defaultServiceSpecs refuses to construct without them (post-cutover from
// the previous in-container *_PATH defaults). Setting them once via os.Setenv
// rather than t.Setenv inside newDriver lets tests stay t.Parallel().
func TestMain(m *testing.M) {
	_ = os.Unsetenv("SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH")
	if err := os.Setenv("SUPERVISOR_CALIBRE_CONFIG_HOST_PATH", "/srv/test/calibre-config"); err != nil {
		panic(err)
	}
	if err := os.Setenv("SUPERVISOR_OLLAMA_STORAGE_MODE", ollamaStorageModeBind); err != nil {
		panic(err)
	}
	if err := os.Setenv("SUPERVISOR_OLLAMA_DATA_HOST_PATH", "/srv/test/ollama"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func newDriver(t *testing.T) (*DockerDriver, *fakeDockerAPI) {
	t.Helper()
	api := newFakeDockerAPI()
	d, err := newDockerDriverWithClient(api)
	if err != nil {
		t.Fatalf("newDockerDriverWithClient: %v", err)
	}
	return d, api
}

func TestDockerDriver_RejectsUnknownDepID(t *testing.T) {
	t.Parallel()
	d, _ := newDriver(t)

	if _, _, _, err := d.Ensure(context.Background(), "evil"); err == nil {
		t.Fatal("Ensure should reject unknown depId")
	}
	if err := d.Stop(context.Background(), "evil"); err == nil {
		t.Fatal("Stop should reject unknown depId")
	}
	if err := d.Restart(context.Background(), "evil"); err == nil {
		t.Fatal("Restart should reject unknown depId")
	}
	if _, _, _, err := d.Status(context.Background(), "evil"); err == nil {
		t.Fatal("Status should reject unknown depId")
	}
}

func TestDockerDriver_EnsureCreatesNewContainer(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)

	running, version, endpoint, err := d.Ensure(context.Background(), CalibreDepID)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !running {
		t.Errorf("Running=false")
	}
	if version == "" {
		t.Errorf("Version is empty")
	}
	if endpoint == "" {
		t.Errorf("Endpoint is empty")
	}
	if len(api.createCalls) != 1 {
		t.Errorf("expected 1 create, got %d", len(api.createCalls))
	}
	if api.createCalls[0] != "lit-ledger-calibre" {
		t.Errorf("created %q want lit-ledger-calibre", api.createCalls[0])
	}
}

func TestDockerDriver_EnsureIsIdempotent(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)

	// First call creates and starts.
	if _, _, _, err := d.Ensure(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	creates := len(api.createCalls)
	starts := len(api.startCalls)

	// Second call should no-op (container already running).
	running, _, _, err := d.Ensure(context.Background(), CalibreDepID)
	if err != nil {
		t.Fatalf("second Ensure: %v", err)
	}
	if !running {
		t.Errorf("Running=false")
	}
	if len(api.createCalls) != creates {
		t.Errorf("Ensure created another container; calls=%v", api.createCalls)
	}
	if len(api.startCalls) != starts {
		t.Errorf("Ensure started container twice; calls=%v", api.startCalls)
	}
}

func TestDockerDriver_EnsureDoesNotRecreateForExtraEnvOrLabels(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)

	if _, _, _, err := d.Ensure(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("first Ensure: %v", err)
	}
	api.mu.Lock()
	cfg := cloneContainerConfig(api.containerCfgs["id-lit-ledger-calibre"])
	cfg.Env = append(cfg.Env,
		"HOME=/config",
		"DISPLAY=:1",
	)
	if cfg.Labels == nil {
		cfg.Labels = map[string]string{}
	}
	cfg.Labels["com.docker.compose.project"] = "lit-ledger"
	api.containerCfgs["id-lit-ledger-calibre"] = cfg
	api.mu.Unlock()

	creates := len(api.createCalls)
	starts := len(api.startCalls)
	running, _, endpoint, err := d.Ensure(context.Background(), CalibreDepID)
	if err != nil {
		t.Fatalf("second Ensure: %v", err)
	}
	if !running {
		t.Fatal("running=false")
	}
	if endpoint == "" {
		t.Fatal("endpoint empty")
	}
	if len(api.createCalls) != creates {
		t.Fatalf("Ensure recreated container for extra env/labels; createCalls=%v", api.createCalls)
	}
	if len(api.startCalls) != starts {
		t.Fatalf("Ensure restarted running container for extra env/labels; startCalls=%v", api.startCalls)
	}
}

func TestDockerDriver_EnsureRecreatesExistingContainerWithStaleNetwork(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	api.mu.Lock()
	api.containers["stale-calibre"] = &container.Summary{
		ID:    "stale-calibre",
		Names: []string{"/lit-ledger-calibre"},
		State: "exited",
		Labels: map[string]string{
			managedByLabel: managedByValue,
		},
	}
	api.containerCfgs["stale-calibre"] = cloneContainerConfig(&container.Config{
		Image:        d.services[CalibreDepID].Image,
		Env:          append([]string(nil), d.services[CalibreDepID].Env...),
		Labels:       cloneLabels(d.services[CalibreDepID].Labels),
		ExposedPorts: d.services[CalibreDepID].ExposedPorts,
		Healthcheck:  d.services[CalibreDepID].HealthCheck,
	})
	api.hostCfgs["stale-calibre"] = &container.HostConfig{
		NetworkMode:    container.NetworkMode(networkName()),
		PortBindings:   clonePortMap(d.services[CalibreDepID].PortBindings),
		ReadonlyRootfs: d.services[CalibreDepID].ReadOnlyRootFS,
		Tmpfs:          cloneStringMap(d.services[CalibreDepID].Tmpfs),
		Mounts:         append([]mount.Mount(nil), d.services[CalibreDepID].Mounts...),
		SecurityOpt:    append([]string(nil), d.services[CalibreDepID].SecurityOpt...),
		CapDrop:        append([]string(nil), d.services[CalibreDepID].CapDrop...),
		Privileged:     d.services[CalibreDepID].Privileged,
		ShmSize:        d.services[CalibreDepID].ShmSize,
		RestartPolicy:  container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
	}
	api.networkCfgs["stale-calibre"] = expectedNetworkSettings("lit-ledger-calibre")
	api.startErr = errors.New("Error response from daemon: failed to set up container networking: network 1022a33be01f1c167e9c9d941d893e708b5decb3255c3f57d016b62bee5aec66 not found")
	api.mu.Unlock()

	running, _, endpoint, err := d.Ensure(context.Background(), CalibreDepID)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !running {
		t.Fatal("Running=false")
	}
	if endpoint == "" {
		t.Fatal("endpoint empty after stale-network recreate")
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if _, ok := api.containers["stale-calibre"]; ok {
		t.Fatalf("stale container was not removed")
	}
	if len(api.createCalls) != 1 || api.createCalls[0] != "lit-ledger-calibre" {
		t.Fatalf("createCalls = %v, want one recreated calibre container", api.createCalls)
	}
	if len(api.startCalls) != 2 {
		t.Fatalf("startCalls = %v, want stale start attempt plus recreated start", api.startCalls)
	}
}

func TestDockerDriver_EnsureRecreatesExistingHostModeContainerWithoutPortBindings(t *testing.T) {
	t.Setenv("SUPERVISOR_ENDPOINT_MODE", "host")
	d, api := newDriver(t)
	api.mu.Lock()
	api.containers["old-ollama"] = &container.Summary{
		ID:    "old-ollama",
		Names: []string{"/lit-ledger-ollama"},
		State: "running",
		Labels: map[string]string{
			managedByLabel: managedByValue,
		},
	}
	api.hostCfgs["old-ollama"] = &container.HostConfig{
		NetworkMode:    container.NetworkMode(networkName()),
		ReadonlyRootfs: d.services[OllamaDepID].ReadOnlyRootFS,
		Tmpfs:          cloneStringMap(d.services[OllamaDepID].Tmpfs),
		Mounts:         append([]mount.Mount(nil), d.services[OllamaDepID].Mounts...),
		SecurityOpt:    append([]string(nil), d.services[OllamaDepID].SecurityOpt...),
		CapDrop:        append([]string(nil), d.services[OllamaDepID].CapDrop...),
		Privileged:     d.services[OllamaDepID].Privileged,
		ShmSize:        d.services[OllamaDepID].ShmSize,
	}
	api.networkCfgs["old-ollama"] = expectedNetworkSettings("lit-ledger-ollama")
	api.mu.Unlock()

	running, _, endpoint, err := d.Ensure(context.Background(), OllamaDepID)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !running {
		t.Fatal("Running=false")
	}
	if endpoint != "http://127.0.0.1:11434" {
		t.Fatalf("endpoint = %q, want host-mode endpoint", endpoint)
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if _, ok := api.containers["old-ollama"]; ok {
		t.Fatal("old container without port bindings was not removed")
	}
	if len(api.createCalls) != 1 || api.createCalls[0] != "lit-ledger-ollama" {
		t.Fatalf("createCalls = %v, want recreated ollama", api.createCalls)
	}
}

func TestDockerDriver_EnsureRecreatesRunningContainerAttachedToWrongNetwork(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	api.mu.Lock()
	api.containers["wrong-network-calibre"] = &container.Summary{
		ID:    "wrong-network-calibre",
		Names: []string{"/lit-ledger-calibre"},
		State: "running",
		Labels: map[string]string{
			managedByLabel: managedByValue,
		},
	}
	api.hostCfgs["wrong-network-calibre"] = &container.HostConfig{
		NetworkMode:    container.NetworkMode(networkName()),
		PortBindings:   clonePortMap(d.services[CalibreDepID].PortBindings),
		ReadonlyRootfs: d.services[CalibreDepID].ReadOnlyRootFS,
		Tmpfs:          cloneStringMap(d.services[CalibreDepID].Tmpfs),
		Mounts:         append([]mount.Mount(nil), d.services[CalibreDepID].Mounts...),
		SecurityOpt:    append([]string(nil), d.services[CalibreDepID].SecurityOpt...),
		CapDrop:        append([]string(nil), d.services[CalibreDepID].CapDrop...),
		Privileged:     d.services[CalibreDepID].Privileged,
		ShmSize:        d.services[CalibreDepID].ShmSize,
	}
	api.networkCfgs["wrong-network-calibre"] = &container.NetworkSettings{
		Networks: map[string]*networktypes.EndpointSettings{
			"wrong-network": &networktypes.EndpointSettings{},
		},
	}
	api.mu.Unlock()

	running, _, endpoint, err := d.Ensure(context.Background(), CalibreDepID)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !running {
		t.Fatal("Running=false")
	}
	if endpoint == "" {
		t.Fatal("endpoint empty after wrong-network recreate")
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if _, ok := api.containers["wrong-network-calibre"]; ok {
		t.Fatal("wrong-network container was not removed")
	}
	if len(api.createCalls) != 1 || api.createCalls[0] != "lit-ledger-calibre" {
		t.Fatalf("createCalls = %v, want recreated calibre", api.createCalls)
	}
}

func TestDockerDriver_EnsureRecreatesRunningContainerWithWrongNetworkMode(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	api.mu.Lock()
	api.containers["wrong-mode-calibre"] = &container.Summary{
		ID:    "wrong-mode-calibre",
		Names: []string{"/lit-ledger-calibre"},
		State: "running",
		Labels: map[string]string{
			managedByLabel: managedByValue,
		},
	}
	api.hostCfgs["wrong-mode-calibre"] = &container.HostConfig{
		NetworkMode:    container.NetworkMode("bridge"),
		PortBindings:   clonePortMap(d.services[CalibreDepID].PortBindings),
		ReadonlyRootfs: d.services[CalibreDepID].ReadOnlyRootFS,
		Tmpfs:          cloneStringMap(d.services[CalibreDepID].Tmpfs),
		Mounts:         append([]mount.Mount(nil), d.services[CalibreDepID].Mounts...),
		SecurityOpt:    append([]string(nil), d.services[CalibreDepID].SecurityOpt...),
		CapDrop:        append([]string(nil), d.services[CalibreDepID].CapDrop...),
		Privileged:     d.services[CalibreDepID].Privileged,
		ShmSize:        d.services[CalibreDepID].ShmSize,
	}
	api.networkCfgs["wrong-mode-calibre"] = expectedNetworkSettings("lit-ledger-calibre")
	api.mu.Unlock()

	if _, _, _, err := d.Ensure(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if _, ok := api.containers["wrong-mode-calibre"]; ok {
		t.Fatal("wrong-network-mode container was not removed")
	}
	if len(api.createCalls) != 1 || api.createCalls[0] != "lit-ledger-calibre" {
		t.Fatalf("createCalls = %v, want recreated calibre", api.createCalls)
	}
}

func TestDockerDriver_EnsureRecreatesRunningContainerWithStaleImage(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	api.mu.Lock()
	api.containers["old-image-calibre"] = &container.Summary{
		ID:    "old-image-calibre",
		Names: []string{"/lit-ledger-calibre"},
		Image: "linuxserver/calibre:old",
		State: "running",
		Labels: map[string]string{
			managedByLabel: managedByValue,
		},
	}
	api.hostCfgs["old-image-calibre"] = &container.HostConfig{
		NetworkMode:    container.NetworkMode(networkName()),
		PortBindings:   clonePortMap(d.services[CalibreDepID].PortBindings),
		ReadonlyRootfs: d.services[CalibreDepID].ReadOnlyRootFS,
		Tmpfs:          cloneStringMap(d.services[CalibreDepID].Tmpfs),
		Mounts:         append([]mount.Mount(nil), d.services[CalibreDepID].Mounts...),
		SecurityOpt:    append([]string(nil), d.services[CalibreDepID].SecurityOpt...),
		CapDrop:        append([]string(nil), d.services[CalibreDepID].CapDrop...),
		Privileged:     d.services[CalibreDepID].Privileged,
		ShmSize:        d.services[CalibreDepID].ShmSize,
	}
	api.networkCfgs["old-image-calibre"] = expectedNetworkSettings("lit-ledger-calibre")
	api.images = map[string]struct{}{d.services[CalibreDepID].Image: {}}
	api.mu.Unlock()

	if _, _, _, err := d.Ensure(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if _, ok := api.containers["old-image-calibre"]; ok {
		t.Fatal("old-image container was not removed")
	}
	if len(api.createCalls) != 1 || api.createCalls[0] != "lit-ledger-calibre" {
		t.Fatalf("createCalls = %v, want recreated calibre", api.createCalls)
	}
}

func TestDockerDriver_EnsureRecreatesContainerWhenHardeningProfileDrifts(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	api.mu.Lock()
	api.containers["old-hardening-calibre"] = &container.Summary{
		ID:    "old-hardening-calibre",
		Names: []string{"/lit-ledger-calibre"},
		Image: d.services[CalibreDepID].Image,
		State: "running",
		Labels: map[string]string{
			managedByLabel: managedByValue,
		},
	}
	api.hostCfgs["old-hardening-calibre"] = &container.HostConfig{
		NetworkMode:    container.NetworkMode(networkName()),
		PortBindings:   clonePortMap(d.services[CalibreDepID].PortBindings),
		ReadonlyRootfs: true,
		Tmpfs:          map[string]string{"/run": "rw,nosuid,nodev,noexec,size=8m"},
		Mounts:         []mount.Mount{{Type: mount.TypeBind, Source: "/srv/test/calibre-config", Target: "/config"}},
		SecurityOpt:    []string{"no-new-privileges"},
		RestartPolicy:  container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
	}
	api.networkCfgs["old-hardening-calibre"] = expectedNetworkSettings("lit-ledger-calibre")
	api.images = map[string]struct{}{d.services[CalibreDepID].Image: {}}
	api.mu.Unlock()

	running, _, endpoint, err := d.Ensure(context.Background(), CalibreDepID)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !running {
		t.Fatal("Running=false")
	}
	if endpoint == "" {
		t.Fatal("endpoint empty after hardening-profile recreate")
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if _, ok := api.containers["old-hardening-calibre"]; ok {
		t.Fatal("stale hardening-profile container was not removed")
	}
	if len(api.createCalls) != 1 || api.createCalls[0] != "lit-ledger-calibre" {
		t.Fatalf("createCalls = %v, want recreated calibre", api.createCalls)
	}
	if api.createHostCfgs[0].ReadonlyRootfs {
		t.Fatal("recreated calibre container kept read-only rootfs")
	}
	if len(api.createHostCfgs[0].Tmpfs) != 0 {
		t.Fatalf("recreated calibre tmpfs = %v, want none", api.createHostCfgs[0].Tmpfs)
	}
}

func TestDockerDriver_EnsureRecreatesContainerWhenNetworkAliasDrifts(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	spec := d.services[CalibreDepID]
	api.mu.Lock()
	api.containers["alias-drift-calibre"] = &container.Summary{
		ID:    "alias-drift-calibre",
		Names: []string{"/lit-ledger-calibre"},
		Image: spec.Image,
		State: "running",
		Labels: map[string]string{
			managedByLabel: managedByValue,
		},
	}
	api.containerCfgs["alias-drift-calibre"] = cloneContainerConfig(&container.Config{
		Image:        spec.Image,
		Env:          append([]string(nil), spec.Env...),
		Labels:       cloneLabels(spec.Labels),
		ExposedPorts: spec.ExposedPorts,
		Healthcheck:  spec.HealthCheck,
	})
	api.hostCfgs["alias-drift-calibre"] = &container.HostConfig{
		NetworkMode:    container.NetworkMode(networkName()),
		PortBindings:   clonePortMap(spec.PortBindings),
		ReadonlyRootfs: spec.ReadOnlyRootFS,
		Tmpfs:          cloneStringMap(spec.Tmpfs),
		Mounts:         append([]mount.Mount(nil), spec.Mounts...),
		SecurityOpt:    append([]string(nil), spec.SecurityOpt...),
		CapDrop:        append([]string(nil), spec.CapDrop...),
		Privileged:     spec.Privileged,
		ShmSize:        spec.ShmSize,
		RestartPolicy:  container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
	}
	api.networkCfgs["alias-drift-calibre"] = &container.NetworkSettings{
		Networks: map[string]*networktypes.EndpointSettings{
			networkName(): &networktypes.EndpointSettings{Aliases: []string{"wrong-alias"}},
		},
	}
	api.images = map[string]struct{}{spec.Image: {}}
	api.mu.Unlock()

	if _, _, _, err := d.Ensure(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if _, ok := api.containers["alias-drift-calibre"]; ok {
		t.Fatal("alias-drift container was not removed")
	}
	if len(api.createCalls) != 1 || api.createCalls[0] != "lit-ledger-calibre" {
		t.Fatalf("createCalls = %v, want recreated calibre", api.createCalls)
	}
}

func TestDockerDriver_RecreatePrePullsBeforeRemovingExistingContainer(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	api.mu.Lock()
	api.containers["old-image-calibre"] = &container.Summary{
		ID:    "old-image-calibre",
		Names: []string{"/lit-ledger-calibre"},
		Image: "linuxserver/calibre:old",
		State: "running",
		Labels: map[string]string{
			managedByLabel: managedByValue,
		},
	}
	api.hostCfgs["old-image-calibre"] = &container.HostConfig{
		NetworkMode:    container.NetworkMode(networkName()),
		PortBindings:   clonePortMap(d.services[CalibreDepID].PortBindings),
		ReadonlyRootfs: d.services[CalibreDepID].ReadOnlyRootFS,
		Tmpfs:          cloneStringMap(d.services[CalibreDepID].Tmpfs),
		Mounts:         append([]mount.Mount(nil), d.services[CalibreDepID].Mounts...),
		SecurityOpt:    append([]string(nil), d.services[CalibreDepID].SecurityOpt...),
		CapDrop:        append([]string(nil), d.services[CalibreDepID].CapDrop...),
		Privileged:     d.services[CalibreDepID].Privileged,
		ShmSize:        d.services[CalibreDepID].ShmSize,
	}
	api.networkCfgs["old-image-calibre"] = expectedNetworkSettings("lit-ledger-calibre")
	api.pullErr = errors.New("manifest unknown")
	api.mu.Unlock()

	_, _, _, err := d.Ensure(context.Background(), CalibreDepID)
	if err == nil {
		t.Fatal("expected pull failure")
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if _, ok := api.containers["old-image-calibre"]; !ok {
		t.Fatal("existing container was removed before replacement image was proven pullable")
	}
	if len(api.createCalls) != 0 {
		t.Fatalf("createCalls = %v, want no replacement create after failed pre-pull", api.createCalls)
	}
}

func TestDockerDriver_EnsureRecreatesHostModeContainerReusedUnderNetworkMode(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	api.mu.Lock()
	api.containers["old-host-ollama"] = &container.Summary{
		ID:    "old-host-ollama",
		Names: []string{"/lit-ledger-ollama"},
		State: "running",
		Labels: map[string]string{
			managedByLabel: managedByValue,
		},
	}
	api.hostCfgs["old-host-ollama"] = &container.HostConfig{
		NetworkMode: container.NetworkMode(networkName()),
		PortBindings: networktypes.PortMap{
			networktypes.MustParsePort("11434/tcp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "11434"}},
		},
		ReadonlyRootfs: d.services[OllamaDepID].ReadOnlyRootFS,
		Tmpfs:          cloneStringMap(d.services[OllamaDepID].Tmpfs),
		Mounts:         append([]mount.Mount(nil), d.services[OllamaDepID].Mounts...),
		SecurityOpt:    append([]string(nil), d.services[OllamaDepID].SecurityOpt...),
		CapDrop:        append([]string(nil), d.services[OllamaDepID].CapDrop...),
		Privileged:     d.services[OllamaDepID].Privileged,
		ShmSize:        d.services[OllamaDepID].ShmSize,
	}
	api.networkCfgs["old-host-ollama"] = expectedNetworkSettings("lit-ledger-ollama")
	api.mu.Unlock()

	running, _, endpoint, err := d.Ensure(context.Background(), OllamaDepID)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !running {
		t.Fatal("Running=false")
	}
	if endpoint == "" {
		t.Fatal("endpoint empty after host-mode-to-network recreate")
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if _, ok := api.containers["old-host-ollama"]; ok {
		t.Fatal("old host-mode container was not removed")
	}
	if len(api.createCalls) != 1 || api.createCalls[0] != "lit-ledger-ollama" {
		t.Fatalf("createCalls = %v, want recreated ollama", api.createCalls)
	}
	if got := len(api.createHostCfgs[0].PortBindings); got != 0 {
		t.Fatalf("recreated network-mode PortBindings length = %d, want 0", got)
	}
}

func TestDockerDriver_StopOnUnknownContainerNoOps(t *testing.T) {
	t.Parallel()
	d, _ := newDriver(t)
	if err := d.Stop(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}

func TestDockerDriver_StopRunningContainer(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	if _, _, _, err := d.Ensure(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if err := d.Stop(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if len(api.stopCalls) != 1 {
		t.Errorf("expected 1 stop, got %d", len(api.stopCalls))
	}
}

func TestDockerDriver_StatusReportsState(t *testing.T) {
	t.Parallel()
	d, _ := newDriver(t)

	running, version, endpoint, err := d.Status(context.Background(), CalibreDepID)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if running {
		t.Errorf("Running should be false before Ensure")
	}
	// N2: version is empty when no container exists; reporting spec.Image
	// would falsely advertise something we'd run, not what's running.
	if version != "" {
		t.Errorf("Version should be empty before any container exists; got %q", version)
	}
	if endpoint != "" {
		t.Errorf("Endpoint should be empty when not running, got %q", endpoint)
	}

	if _, _, _, err := d.Ensure(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Ensure: %v", err)
	}

	running, version, endpoint, err = d.Status(context.Background(), CalibreDepID)
	if err != nil {
		t.Fatalf("Status after Ensure: %v", err)
	}
	if !running {
		t.Errorf("Running should be true after Ensure")
	}
	if version == "" {
		t.Errorf("Version should be populated when a container exists")
	}
	if endpoint == "" {
		t.Errorf("Endpoint should be populated when running")
	}
}

func TestDockerDriver_RestartCreatesIfMissing(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)

	if err := d.Restart(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Restart on missing: %v", err)
	}
	if len(api.pullCalls) != 1 {
		t.Errorf("Restart on missing should pre-pull before create; got pulls=%v", api.pullCalls)
	}
	if len(api.createCalls) != 1 {
		t.Errorf("Restart on missing should create; got %d creates", len(api.createCalls))
	}

	if err := d.Restart(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Restart on existing: %v", err)
	}
	if len(api.restartCalls) != 1 {
		t.Errorf("Restart should hit restart path; got %d", len(api.restartCalls))
	}
}

func TestDockerDriver_AllowedDepIDsCoversBothPhase4Deps(t *testing.T) {
	t.Parallel()
	d, _ := newDriver(t)
	got := d.AllowedDepIDs()
	sort.Strings(got)
	want := []string{"calibre", "ollama"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("AllowedDepIDs() = %v want %v", got, want)
	}
}

func TestDockerDriver_DriverErrorBubblesUp(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	api.listErr = errors.New("daemon unreachable")
	if _, _, _, err := d.Ensure(context.Background(), CalibreDepID); err == nil {
		t.Fatal("expected error from list failure")
	}
}

func TestEndpointFor_PicksFirstTCPPort(t *testing.T) {
	t.Parallel()
	// SUPERVISOR_*_HOST_PATH envs are pinned globally by TestMain.
	specs, err := defaultServiceSpecs()
	if err != nil {
		t.Fatalf("defaultServiceSpecs: %v", err)
	}
	for id, spec := range specs {
		ep := endpointFor(spec)
		if ep == "" {
			t.Errorf("%s: endpoint is empty", id)
		}
	}
}

func TestEndpointFor_HostModeUsesLoopbackPortBinding(t *testing.T) {
	t.Setenv("SUPERVISOR_ENDPOINT_MODE", "host")
	t.Setenv("SUPERVISOR_HOST_BIND_IP", "0.0.0.0")
	t.Setenv("SUPERVISOR_ENDPOINT_HOST", "172.17.0.1")
	t.Setenv("SUPERVISOR_OLLAMA_HOST_PORT", "18080")
	specs, err := defaultServiceSpecs()
	if err != nil {
		t.Fatalf("defaultServiceSpecs: %v", err)
	}
	ollama := specs[OllamaDepID]
	if got := endpointFor(ollama); got != "http://172.17.0.1:18080" {
		t.Fatalf("endpointFor(ollama host mode) = %q, want configured endpoint host and published port", got)
	}
}

func TestDefaultServiceSpecsRejectsNonLiteralHostBindIP(t *testing.T) {
	t.Setenv("SUPERVISOR_ENDPOINT_MODE", "host")
	t.Setenv("SUPERVISOR_HOST_BIND_IP", "localhost")

	_, err := defaultServiceSpecs()
	if err == nil {
		t.Fatal("defaultServiceSpecs succeeded, want invalid host bind IP error")
	}
	if !strings.Contains(err.Error(), "SUPERVISOR_HOST_BIND_IP") ||
		!strings.Contains(err.Error(), "IP literal") {
		t.Fatalf("error = %q, want SUPERVISOR_HOST_BIND_IP IP literal diagnostic", err)
	}
}

func TestEndpointFor_HostModeBracketsIPv6EndpointHost(t *testing.T) {
	t.Setenv("SUPERVISOR_ENDPOINT_MODE", "host")
	t.Setenv("SUPERVISOR_HOST_BIND_IP", "::1")
	t.Setenv("SUPERVISOR_ENDPOINT_HOST", "::1")
	t.Setenv("SUPERVISOR_OLLAMA_HOST_PORT", "18082")
	specs, err := defaultServiceSpecs()
	if err != nil {
		t.Fatalf("defaultServiceSpecs: %v", err)
	}
	ollama := specs[OllamaDepID]
	if got := endpointFor(ollama); got != "http://[::1]:18082" {
		t.Fatalf("endpointFor(ollama host mode) = %q, want bracketed IPv6 URL", got)
	}
}

func TestDockerDriver_CreateUsesHostPortBindingsInHostEndpointMode(t *testing.T) {
	t.Setenv("SUPERVISOR_ENDPOINT_MODE", "host")
	t.Setenv("SUPERVISOR_OLLAMA_HOST_PORT", "18081")
	d, api := newDriver(t)
	if _, _, _, err := d.Ensure(context.Background(), OllamaDepID); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if len(api.createHostCfgs) != 1 {
		t.Fatalf("createHostCfgs = %d, want 1", len(api.createHostCfgs))
	}
	bindings := api.createHostCfgs[0].PortBindings[networktypes.MustParsePort("11434/tcp")]
	if len(bindings) != 1 {
		t.Fatalf("PortBindings[11434/tcp] = %#v, want one binding", bindings)
	}
	if bindings[0].HostIP != netip.MustParseAddr("127.0.0.1") || bindings[0].HostPort != "18081" {
		t.Fatalf("binding = %#v, want 127.0.0.1:18081", bindings[0])
	}
}

// I1: endpointFor must NEVER include credentials, paths, or queries —
// only http://<containerName>:<port>. The Endpoint field is on Status,
// and lit-ledger composes URLs against it; smuggling a path would let
// any future bug there hit a different URL than intended.
func TestEndpointFor_NoCredentialsOrPaths(t *testing.T) {
	t.Parallel()
	// SUPERVISOR_*_HOST_PATH envs are pinned globally by TestMain.
	specs, err := defaultServiceSpecs()
	if err != nil {
		t.Fatalf("defaultServiceSpecs: %v", err)
	}
	for id, spec := range specs {
		ep := endpointFor(spec)
		if ep == "" {
			t.Errorf("%s: endpoint empty", id)
			continue
		}
		if !strings.HasPrefix(ep, "http://") && !strings.HasPrefix(ep, "https://") {
			t.Errorf("%s: endpoint %q does not start with http:// or https://", id, ep)
		}
		if strings.Contains(ep, "@") {
			t.Errorf("%s: endpoint %q must not contain credentials (@)", id, ep)
		}
		// Strip the scheme and ensure what remains is exactly host:port.
		rest := strings.TrimPrefix(ep, "http://")
		rest = strings.TrimPrefix(rest, "https://")
		if strings.ContainsAny(rest, "/?#") {
			t.Errorf("%s: endpoint %q must not contain path/query/fragment", id, ep)
		}
		// Ensure no whitespace or shell metacharacters.
		if strings.ContainsAny(rest, " \t\r\n;|&$") {
			t.Errorf("%s: endpoint %q contains shell metacharacters", id, ep)
		}
	}
}

// B1: assert StopOptions.Timeout points at exactly 30 seconds.
func TestDockerDriver_StopOptionsTimeoutIs30(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	if _, _, _, err := d.Ensure(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if err := d.Stop(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if len(api.stopOptions) != 1 {
		t.Fatalf("expected 1 stop call; got %d", len(api.stopOptions))
	}
	opts := api.stopOptions[0]
	if opts.Timeout == nil {
		t.Fatal("StopOptions.Timeout is nil; supervisor must set an explicit deadline")
	}
	if *opts.Timeout != 30 {
		t.Errorf("StopOptions.Timeout = %d; want 30", *opts.Timeout)
	}

	// And Restart goes through the same path.
	if err := d.Restart(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Restart: %v", err)
	}
	if len(api.restartOptions) != 1 {
		t.Fatalf("expected 1 restart call; got %d", len(api.restartOptions))
	}
	if api.restartOptions[0].Timeout == nil || *api.restartOptions[0].Timeout != 30 {
		t.Errorf("Restart timeout != 30")
	}
}

// I2: 10 concurrent Ensure(calibre) calls must result in EXACTLY one
// ContainerCreate. Without the per-DepID lock, multiple goroutines all
// observe "no container" and racingly create — the second one fails and
// the supervisor's state diverges from docker's.
func TestDockerDriver_EnsureSerializesPerDepID(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	api.mu.Lock()
	api.createDelay = 5 * time.Millisecond
	api.mu.Unlock()

	const n = 10
	var wg sync.WaitGroup
	wg.Add(n)
	var failures atomic.Int32
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			if _, _, _, err := d.Ensure(context.Background(), CalibreDepID); err != nil {
				failures.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := failures.Load(); got != 0 {
		t.Errorf("%d Ensure calls returned errors; the per-DepID lock should serialize them", got)
	}
	if got := len(api.createCalls); got != 1 {
		t.Fatalf("expected exactly 1 ContainerCreate; got %d (per-DepID lock missing?)", got)
	}
}

// I7: ensure findContainer does NOT pick up a substring-matching foreign
// container. The container name is "lit-ledger-calibre" and an attacker
// could create "lit-ledger-calibre-evil" — the substring filter would
// surface it but our exact-name compare must reject it.
func TestDockerDriver_FindContainerSubstringSafety(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)

	// Inject a foreign container whose name SUBSTRING-matches but whose
	// full name does NOT equal the canonical name.
	api.mu.Lock()
	api.containers["evil-id"] = &container.Summary{
		ID:    "evil-id",
		Names: []string{"/lit-ledger-calibre-evil"},
		State: "running",
		Labels: map[string]string{
			managedByLabel: managedByValue,
		},
	}
	api.mu.Unlock()

	// Status should report the dep as missing (no exact match).
	running, _, _, err := d.Status(context.Background(), CalibreDepID)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if running {
		t.Errorf("Status picked up substring-match foreign container as our dep")
	}
}

// I8: a foreign container squatting the canonical name causes
// ContainerCreate to fail with a name conflict. The supervisor must
// translate that into a clear operator-facing error AND log a security
// event (we don't assert the log contents here; the production logger
// is line-prefixed).
func TestDockerDriver_NameConflictReturnsClearError(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)

	// Pre-create a container with the canonical name but no managed-by
	// label. findContainer (label filter) won't see it, so create() will
	// be called and ContainerCreate will fail with the SDK's conflict
	// signal (our fakeDockerAPI emits the same error string).
	api.addForeignContainer("lit-ledger-calibre")

	_, _, _, err := d.Ensure(context.Background(), CalibreDepID)
	if err == nil {
		t.Fatal("expected error when a foreign container squats the canonical name")
	}
	msg := err.Error()
	if !strings.Contains(msg, "lit-ledger-calibre") {
		t.Errorf("error %q must reference the squatted name", msg)
	}
	if !strings.Contains(msg, "investigate manually") {
		t.Errorf("error %q must guide the operator to investigate", msg)
	}
}

// I4: Ping reaches through the driver to the SDK.
func TestDockerDriver_PingCallsThrough(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	if err := d.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if api.pingCalls != 1 {
		t.Errorf("expected 1 Ping call; got %d", api.pingCalls)
	}
	api.mu.Lock()
	api.pingErr = errors.New("docker daemon down")
	api.mu.Unlock()
	if err := d.Ping(context.Background()); err == nil {
		t.Fatal("Ping should propagate fake error")
	}
}

// N2: Status returns empty Version when the container does not exist;
// reporting spec.Image would falsely advertise something we'd run, not
// something that's running.
func TestDockerDriver_StatusVersionEmptyWhenMissing(t *testing.T) {
	t.Parallel()
	d, _ := newDriver(t)
	running, version, endpoint, err := d.Status(context.Background(), CalibreDepID)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if running {
		t.Errorf("Running should be false")
	}
	if version != "" {
		t.Errorf("Version should be empty when no container exists; got %q", version)
	}
	if endpoint != "" {
		t.Errorf("Endpoint should be empty when no container exists")
	}
}

func TestDockerDriver_StatusRespectsContextWhileEnsureLockHeld(t *testing.T) {
	t.Parallel()
	d, _ := newDriver(t)
	lock := d.lockFor("calibre")
	if err := lock.Lock(context.Background()); err != nil {
		t.Fatalf("lock: %v", err)
	}
	defer lock.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, _, _, err := d.Status(ctx, "calibre")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Status error = %v, want context deadline exceeded", err)
	}
}

func TestDockerDriver_StatusReportsNotRunningContainerState(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	if _, _, _, err := d.Ensure(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	api.mu.Lock()
	api.containers["id-lit-ledger-calibre"].State = "exited"
	api.inspectStates["id-lit-ledger-calibre"] = &container.State{
		Status:     "exited",
		ExitCode:   126,
		Error:      "permission denied",
		StartedAt:  "2026-05-09T16:59:00Z",
		FinishedAt: "2026-05-09T16:59:01Z",
	}
	api.restartCounts["id-lit-ledger-calibre"] = 4
	api.logTails["id-lit-ledger-calibre"] = "/package/admin/s6-overlay-3.2.1.0/libexec/stage0: 87: exec: /run/s6/basedir/bin/init: Permission denied\n"
	api.mu.Unlock()

	running, _, _, err := d.Status(context.Background(), CalibreDepID)
	if err == nil {
		t.Fatal("Status succeeded, want non-running container diagnostic")
	}
	if running {
		t.Fatal("running = true, want false")
	}
	msg := err.Error()
	if !strings.Contains(msg, "not running") ||
		!strings.Contains(msg, "kind="+FailureKindRuntimeSpecIncompatible) ||
		!strings.Contains(msg, "state=exited") ||
		!strings.Contains(msg, "restartCount=4") ||
		!strings.Contains(msg, "exitCode=126") ||
		!strings.Contains(msg, `error="permission denied"`) ||
		!strings.Contains(msg, `logTail="/package/admin/s6-overlay-3.2.1.0/libexec/stage0: 87: exec: /run/s6/basedir/bin/init: Permission denied"`) ||
		!strings.Contains(msg, "/config") {
		t.Fatalf("error = %q, want enriched non-running state diagnostic", err)
	}
}

func TestDockerDriver_StatusReportsRestartingContainerState(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	if _, _, _, err := d.Ensure(context.Background(), CalibreDepID); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	api.mu.Lock()
	api.containers["id-lit-ledger-calibre"].State = "restarting"
	api.inspectStates["id-lit-ledger-calibre"] = &container.State{
		Status:     "restarting",
		Restarting: true,
		ExitCode:   126,
		StartedAt:  "2026-05-09T16:59:00Z",
		FinishedAt: "2026-05-09T16:59:01Z",
	}
	api.restartCounts["id-lit-ledger-calibre"] = 7
	api.mu.Unlock()

	running, _, _, err := d.Status(context.Background(), CalibreDepID)
	if err == nil {
		t.Fatal("Status succeeded, want restarting container diagnostic")
	}
	if running {
		t.Fatal("running = true, want false")
	}
	msg := err.Error()
	if !strings.Contains(msg, "is restarting") ||
		!strings.Contains(msg, "state=restarting") ||
		!strings.Contains(msg, "kind=restart-loop") ||
		!strings.Contains(msg, "restartCount=7") ||
		!strings.Contains(msg, "/config") {
		t.Fatalf("error = %q, want restart-loop style diagnostic", err)
	}
}

func TestDockerDriver_StatusReportsDockerHealthFailure(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	if _, _, _, err := d.Ensure(context.Background(), "calibre"); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	api.mu.Lock()
	api.health["id-lit-ledger-calibre"] = &container.Health{
		Status: container.Unhealthy,
		Log: []*container.HealthcheckResult{{
			ExitCode: 1,
			Output:   "connection refused\n",
		}},
	}
	api.restartCounts["id-lit-ledger-calibre"] = 2
	api.mu.Unlock()

	_, _, _, err := d.Status(context.Background(), "calibre")
	if err == nil {
		t.Fatal("expected unhealthy docker health to surface")
	}
	msg := err.Error()
	if !strings.Contains(msg, "health is unhealthy") ||
		!strings.Contains(msg, "connection refused") ||
		!strings.Contains(msg, "restartCount=2") ||
		!strings.Contains(msg, "/config") {
		t.Fatalf("error = %q, want enriched health diagnostic", err)
	}
}

func TestDockerDriver_StatusClassifiesDataDirUnwritableFromLogs(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	if _, _, _, err := d.Ensure(context.Background(), OllamaDepID); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	api.mu.Lock()
	api.containers["id-lit-ledger-ollama"].State = "restarting"
	api.inspectStates["id-lit-ledger-ollama"] = &container.State{
		Status:     "restarting",
		Restarting: true,
		ExitCode:   1,
		StartedAt:  "2026-05-09T16:59:00Z",
		FinishedAt: "2026-05-09T16:59:01Z",
	}
	api.restartCounts["id-lit-ledger-ollama"] = 2
	api.logTails["id-lit-ledger-ollama"] = "Error: open /root/.ollama/id_ed25519: permission denied\n"
	api.mu.Unlock()

	running, _, _, err := d.Status(context.Background(), OllamaDepID)
	if err == nil {
		t.Fatal("Status succeeded, want non-running container diagnostic")
	}
	if running {
		t.Fatal("running = true, want false")
	}
	msg := err.Error()
	if !strings.Contains(msg, "kind="+FailureKindDataDirUnwritable) ||
		!strings.Contains(msg, "restartCount=2") ||
		!strings.Contains(msg, `logTail="Error: open /root/.ollama/id_ed25519: permission denied"`) ||
		!strings.Contains(msg, "/root/.ollama") {
		t.Fatalf("error = %q, want data-dir diagnostic", err)
	}
}

// validateHostBindPath has its own dedicated test file
// (dockerspecs_test.go) which covers the post-cutover host-path
// rejection of /var/lib/lit-ledger/* in addition to the system-dir
// deny-list previously asserted here.

// errReadCloser drives the close/copy join path: Read returns readErr
// (or io.EOF when nil), Close returns closeErr. Used by
// TestPrePullImage_DrainAndCloseJoined to prove both diagnostics are
// preserved into the wrapped error.
type errReadCloser struct {
	readErr  error
	closeErr error
}

func (e *errReadCloser) Read(p []byte) (int, error) {
	if e.readErr != nil {
		return 0, e.readErr
	}
	return 0, io.EOF
}

func (e *errReadCloser) Close() error { return e.closeErr }

// recordHandler is a slog.Handler that captures every emitted record
// for assertions. Used by TestPrePullImage_LogsSuccess.
type recordHandler struct {
	mu      sync.Mutex
	records []slogRecord
}

type slogRecord struct {
	level slog.Level
	msg   string
	attrs map[string]any
}

func (h *recordHandler) Enabled(_ context.Context, _ slog.Level) bool { return true }
func (h *recordHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	rec := slogRecord{level: r.Level, msg: r.Message, attrs: map[string]any{}}
	r.Attrs(func(a slog.Attr) bool {
		rec.attrs[a.Key] = a.Value.Any()
		return true
	})
	h.records = append(h.records, rec)
	return nil
}
func (h *recordHandler) WithAttrs(_ []slog.Attr) slog.Handler { return h }
func (h *recordHandler) WithGroup(_ string) slog.Handler      { return h }

func TestPrePullImage_CacheHit(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	const ref = "linuxserver/calibre:9.7.0"
	api.mu.Lock()
	api.images = map[string]struct{}{ref: {}}
	api.mu.Unlock()

	if err := d.prePullImage(context.Background(), ref); err != nil {
		t.Fatalf("prePullImage cache hit: %v", err)
	}
	if len(api.pullCalls) != 0 {
		t.Errorf("ImagePull invoked on cache hit; got %v", api.pullCalls)
	}
	if len(api.inspectCalls) != 1 {
		t.Errorf("expected 1 ImageInspect call; got %d", len(api.inspectCalls))
	}
}

func TestPrePullImage_PullsOnNotFound(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	const ref = "linuxserver/calibre:9.7.0"

	if err := d.prePullImage(context.Background(), ref); err != nil {
		t.Fatalf("prePullImage: %v", err)
	}
	if len(api.pullCalls) != 1 || api.pullCalls[0] != ref {
		t.Errorf("ImagePull not invoked with %q; got %v", ref, api.pullCalls)
	}
}

func TestPrePullImage_InspectErrorWrapped(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	const ref = "linuxserver/calibre:9.7.0"
	api.mu.Lock()
	api.inspectErr = errors.New("daemon unreachable")
	api.mu.Unlock()

	err := d.prePullImage(context.Background(), ref)
	if err == nil {
		t.Fatal("expected non-NotFound inspect error to surface")
	}
	if !strings.Contains(err.Error(), "supervisor: image \""+ref+"\" not pullable:") {
		t.Errorf("error %q missing canonical wrap prefix", err)
	}
	if len(api.pullCalls) != 0 {
		t.Errorf("ImagePull should not run when inspect errors with non-NotFound; got %v", api.pullCalls)
	}
}

func TestPrePullImage_PullErrorWrapped(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	const ref = "linuxserver/calibre:9.7.0"
	api.mu.Lock()
	api.pullErr = errors.New("manifest unknown")
	api.mu.Unlock()

	err := d.prePullImage(context.Background(), ref)
	if err == nil {
		t.Fatal("expected pull error to surface")
	}
	if !strings.Contains(err.Error(), "supervisor: image \""+ref+"\" not pullable:") {
		t.Errorf("error %q missing canonical wrap prefix", err)
	}
	if !strings.Contains(err.Error(), "manifest unknown") {
		t.Errorf("error %q must preserve inner reason", err)
	}
}

func TestPrePullImage_DockerStreamErrorWrapped(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	const ref = "ollama/ollama:0.22.1"
	api.mu.Lock()
	api.pullBody = `{"errorDetail":{"message":"toomanyrequests: rate limit"},"error":"rate limited"}` + "\n"
	api.mu.Unlock()

	err := d.prePullImage(context.Background(), ref)
	if err == nil {
		t.Fatal("expected Docker stream error to surface")
	}
	if !strings.Contains(err.Error(), "toomanyrequests: rate limit") {
		t.Fatalf("error = %q, want Docker stream detail", err)
	}
}

// fakePullingDocker is a minimal dockerAPI shim that returns a custom
// io.ReadCloser from ImagePull. Used by TestPrePullImage_DrainAndCloseJoined
// to drive both copy and close error branches concurrently — the regular
// fakeDockerAPI returns io.NopCloser, which never errors.
type fakePullingDocker struct {
	*fakeDockerAPI
	body io.ReadCloser
}

func (f *fakePullingDocker) ImagePull(_ context.Context, ref string, _ client.ImagePullOptions) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pullCalls = append(f.pullCalls, ref)
	return f.body, nil
}

func TestPrePullImage_DrainAndCloseJoined(t *testing.T) {
	t.Parallel()
	const ref = "linuxserver/calibre:9.7.0"
	readErr := errors.New("pull stream broken")
	closeErr := errors.New("body close blocked")
	api := &fakePullingDocker{
		fakeDockerAPI: newFakeDockerAPI(),
		body:          &errReadCloser{readErr: readErr, closeErr: closeErr},
	}
	d, err := newDockerDriverWithClient(api)
	if err != nil {
		t.Fatalf("newDockerDriverWithClient: %v", err)
	}

	err = d.prePullImage(context.Background(), ref)
	if err == nil {
		t.Fatal("expected joined error from copy + close")
	}
	if !errors.Is(err, readErr) {
		t.Errorf("error %q must wrap copy err %q", err, readErr)
	}
	if !errors.Is(err, closeErr) {
		t.Errorf("error %q must wrap close err %q", err, closeErr)
	}
	if !strings.Contains(err.Error(), "supervisor: image \""+ref+"\" not pullable:") {
		t.Errorf("error %q missing canonical wrap prefix", err)
	}
}

func TestPrePullImage_LogsSuccess(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	handler := &recordHandler{}
	d.SetLogger(slog.New(handler))
	const ref = "linuxserver/calibre:9.7.0"

	if err := d.prePullImage(context.Background(), ref); err != nil {
		t.Fatalf("prePullImage: %v", err)
	}
	if len(api.pullCalls) != 1 {
		t.Fatalf("expected ImagePull to be called; got %v", api.pullCalls)
	}

	handler.mu.Lock()
	defer handler.mu.Unlock()
	infoHits := 0
	for _, r := range handler.records {
		if r.level != slog.LevelInfo {
			continue
		}
		if r.attrs["image"] == ref {
			infoHits++
		}
	}
	if infoHits < 2 {
		t.Errorf("expected at least 2 INFO records with image=%q; got %d (records=%+v)", ref, infoHits, handler.records)
	}
}

func TestPrePullImage_CtxCancelled(t *testing.T) {
	t.Parallel()
	d, api := newDriver(t)
	const ref = "linuxserver/calibre:9.7.0"
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := d.prePullImage(ctx, ref)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled; got %v", err)
	}
	if len(api.inspectCalls) != 0 {
		t.Errorf("ImageInspect must not run on pre-canceled ctx; got %v", api.inspectCalls)
	}
	if len(api.pullCalls) != 0 {
		t.Errorf("ImagePull must not run on pre-canceled ctx; got %v", api.pullCalls)
	}
}
