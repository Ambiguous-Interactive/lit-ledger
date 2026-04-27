package supervisor

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	networktypes "github.com/docker/docker/api/types/network"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

// fakeDockerAPI is the test seam for DockerDriver; it pretends to be a
// Docker daemon and records the calls we made.
type fakeDockerAPI struct {
	mu sync.Mutex

	containers map[string]*container.Summary

	createCalls    []string
	startCalls     []string
	stopCalls      []string
	stopOptions    []container.StopOptions
	restartCalls   []string
	restartOptions []container.StopOptions
	listCalls      int
	pingCalls      int

	createErr  error
	startErr   error
	stopErr    error
	restartErr error
	listErr    error
	pingErr    error

	// createDelay is invoked inside ContainerCreate to let tests force
	// an interleaving between concurrent Ensure calls (I2 race test).
	createDelay time.Duration
}

func newFakeDockerAPI() *fakeDockerAPI {
	return &fakeDockerAPI{containers: make(map[string]*container.Summary)}
}

func (f *fakeDockerAPI) ContainerCreate(_ context.Context, _ *container.Config, _ *container.HostConfig, _ *networktypes.NetworkingConfig, _ *ocispec.Platform, name string) (container.CreateResponse, error) {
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
	id := "id-" + name
	f.containers[id] = &container.Summary{
		ID:    id,
		Names: []string{"/" + name},
		State: "created",
		Labels: map[string]string{
			managedByLabel: managedByValue,
		},
	}
	return container.CreateResponse{ID: id}, nil
}

func (f *fakeDockerAPI) ContainerInspect(_ context.Context, id string) (container.InspectResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c, ok := f.containers[id]; ok {
		return container.InspectResponse{ContainerJSONBase: &container.ContainerJSONBase{ID: c.ID, State: &container.State{Status: c.State}}}, nil
	}
	return container.InspectResponse{}, errors.New("not found")
}

func (f *fakeDockerAPI) ContainerList(_ context.Context, opts container.ListOptions) ([]container.Summary, error) {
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
	if opts.Filters.Len() > 0 {
		for _, v := range opts.Filters.Get("name") {
			wantName = v
		}
		for _, v := range opts.Filters.Get("label") {
			wantLabel = v
		}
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

func (f *fakeDockerAPI) ContainerStart(_ context.Context, id string, _ container.StartOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return f.startErr
	}
	f.startCalls = append(f.startCalls, id)
	if c, ok := f.containers[id]; ok {
		c.State = "running"
	}
	return nil
}

func (f *fakeDockerAPI) ContainerStop(_ context.Context, id string, opts container.StopOptions) error {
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
	return nil
}

func (f *fakeDockerAPI) ContainerRestart(_ context.Context, id string, opts container.StopOptions) error {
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
	return nil
}

func (f *fakeDockerAPI) ContainerRemove(_ context.Context, id string, _ container.RemoveOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.containers, id)
	return nil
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

// I1: endpointFor must NEVER include credentials, paths, or queries —
// only http://<containerName>:<port>. The Endpoint field is on Status,
// and lit-ledger composes URLs against it; smuggling a path would let
// any future bug there hit a different URL than intended.
func TestEndpointFor_NoCredentialsOrPaths(t *testing.T) {
	t.Parallel()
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
		if !strings.HasPrefix(ep, "http://") {
			t.Errorf("%s: endpoint %q does not start with http://", id, ep)
		}
		if strings.Contains(ep, "@") {
			t.Errorf("%s: endpoint %q must not contain credentials (@)", id, ep)
		}
		// Strip "http://" and ensure what remains is exactly host:port.
		rest := strings.TrimPrefix(ep, "http://")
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

// I6: validateBindPath refuses system directories. The denial list lives
// in dockerspecs.go; adding a path there must be reflected here.
func TestValidateBindPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		path    string
		wantErr string
	}{
		{"empty", "", "is empty"},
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
		{"trailing_dotdot_to_data", "/data/foo/..", ""},
		{"valid_var_lib", "/var/lib/lit-ledger/calibre", ""},
		{"valid_data", "/data/lit-ledger", ""},
		{"valid_home_user", "/home/appuser/calibre", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateBindPath("SUPERVISOR_TEST_PATH", tc.path)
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
