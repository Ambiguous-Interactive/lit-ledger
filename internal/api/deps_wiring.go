package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/wallstop/lit-ledger/internal/calibre"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/deps"
	depscalibre "github.com/wallstop/lit-ledger/internal/deps/calibre"
	depsollama "github.com/wallstop/lit-ledger/internal/deps/ollama"
	"github.com/wallstop/lit-ledger/internal/supervisor"
)

// supervisorSocketEnv is the operator-controllable env var for the
// supervisor's unix socket. Mirrors cmd/supervisor/main.go's default.
const supervisorSocketEnv = "SUPERVISOR_SOCKET_PATH"

// defaultSupervisorSocketPath is the canonical location matching
// docker/docker-compose.yml's shared socket mount.
const defaultSupervisorSocketPath = supervisor.DefaultSocketPath

// dbConfigReader adapts *db.ConfigRepository to deps/{calibre,ollama}'s
// narrow ConfigReader interface. ErrNotFound from the repo translates to
// found=false; any other error propagates so the manager surfaces a
// clear Health.Reason instead of silently misreporting.
type dbConfigReader struct {
	repo *db.ConfigRepository
}

func newDBConfigReader(repo *db.ConfigRepository) *dbConfigReader {
	return &dbConfigReader{repo: repo}
}

func (r *dbConfigReader) Get(ctx context.Context, key string) (string, bool, error) {
	row, err := r.repo.Get(ctx, key)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("reading config %q: %w", key, err)
	}
	if row == nil {
		return "", false, nil
	}
	return row.Value, true, nil
}

// calibreBinaryProbe satisfies deps/calibre.BinaryProbe by spawning
// `calibredb version` against the operator-configured path. The path is
// resolved per-probe via dep.calibre.binary_path so changes from the
// Settings UI take effect without a restart.
type calibreBinaryProbe struct {
	read func(ctx context.Context, key string) (string, bool, error)
}

func newCalibreBinaryProbe(read func(ctx context.Context, key string) (string, bool, error)) *calibreBinaryProbe {
	return &calibreBinaryProbe{read: read}
}

// IsAvailable runs `calibredb version` against the configured binary
// path (or PATH if unset). The bool reports availability; the version
// string is unused by this probe and is always empty.
func (p *calibreBinaryProbe) IsAvailable(ctx context.Context) (bool, string, error) {
	binPath := ""
	if p.read != nil {
		v, found, err := p.read(ctx, depscalibre.BinaryPathKey)
		if err != nil {
			return false, "", err
		}
		if found {
			binPath = strings.TrimSpace(v)
		}
	}
	w := calibre.NewWriter("")
	if binPath != "" {
		w.SetBinaryPath(binPath)
	}
	ok, err := w.IsAvailable(ctx)
	if err != nil {
		return false, "", err
	}
	if !ok {
		return false, "", nil
	}
	return true, "", nil
}

// ollamaHTTPProbe satisfies deps/ollama.HTTPProbe via a stateless GET
// against {baseURL}/api/tags. The probe never reuses an *llm.Client (the
// existing client binds baseURL at construction; the manager hands us a
// per-request URL).
type ollamaHTTPProbe struct {
	httpClient *http.Client
}

func newOllamaHTTPProbe(timeout time.Duration) *ollamaHTTPProbe {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &ollamaHTTPProbe{
		httpClient: &http.Client{Timeout: timeout},
	}
}

// IsAvailable does a one-shot GET on /api/tags and returns true on 2xx.
// The endpoint is the cheapest "is Ollama running" probe; full-model-list
// payloads are discarded.
func (p *ollamaHTTPProbe) IsAvailable(ctx context.Context, baseURL string) (bool, error) {
	if strings.TrimSpace(baseURL) == "" {
		return false, errors.New("baseURL is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/api/tags", nil)
	if err != nil {
		return false, fmt.Errorf("building Ollama probe request: %w", err)
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return false, fmt.Errorf("ollama probe to %q: %w", baseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, fmt.Errorf("ollama probe to %q returned status %d", baseURL, resp.StatusCode)
	}
	return true, nil
}

// supervisorSocketPath returns the operator-configured socket path or
// the canonical default. Centralized here so the wiring code, the wizard
// pre-flight surface, and any future RPC client share one source.
func supervisorSocketPath() string {
	if v := strings.TrimSpace(os.Getenv(supervisorSocketEnv)); v != "" {
		return v
	}
	return defaultSupervisorSocketPath
}

// registerDependencyManagers builds the supervisor.Client and registers
// the Calibre + Ollama managers on reg. Errors are wrapped per dep so
// startup logs identify which manager failed; the caller is expected to
// log-and-continue since dep failures must not abort server boot
// (per the plan: "each dep failure is non-fatal").
func registerDependencyManagers(reg *deps.Registry, configRepo *db.ConfigRepository) []error {
	cfgReader := newDBConfigReader(configRepo)
	supClient := supervisor.NewClient(supervisorSocketPath(), 30*time.Second)

	calibreMgr := depscalibre.New(
		cfgReader,
		supClient,
		newCalibreBinaryProbe(cfgReader.Get),
	)
	ollamaMgr := depsollama.New(
		cfgReader,
		supClient,
		newOllamaHTTPProbe(2*time.Second),
	)

	var errs []error
	if err := reg.Register(calibreMgr); err != nil {
		errs = append(errs, fmt.Errorf("registering calibre dep manager: %w", err))
	}
	if err := reg.Register(ollamaMgr); err != nil {
		errs = append(errs, fmt.Errorf("registering ollama dep manager: %w", err))
	}
	return errs
}
