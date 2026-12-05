package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/wallstop/lit-ledger/internal/db/dialect"
)

// smokeChildEnv makes the test binary run main() instead of the tests, so the
// smoke test boots the real server and `migrate` command without a separate
// build.
const smokeChildEnv = "LIT_LEDGER_SMOKE_SERVER_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(smokeChildEnv) == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// smokeExpectedServerErrors lists GET routes that answer 5xx by design in the
// smoke environment, with the reason.
var smokeExpectedServerErrors = map[string]string{
	"/api/auth/oidc/start": "503 until an OIDC provider is configured",
}

// TestServerSmoke boots the server binary, runs `migrate` twice, drives a
// family flow (bootstrap, book CRUD, search, invitation, a member reading and
// syncing status, OPDS credentials), and sweeps every documented or
// allowlisted GET route. It runs on SQLite, and on Postgres when
// LIT_LEDGER_TEST_POSTGRES_DSN names a disposable server.
func TestServerSmoke(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		dataDir := t.TempDir()
		runServerSmoke(t, dialect.NameSQLite, []string{
			"DATA_DIR=" + dataDir,
			"DB_PATH=" + filepath.Join(dataDir, "smoke.db"),
		})
	})
	t.Run("postgres", func(t *testing.T) {
		dsn := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_POSTGRES_DSN"))
		if dsn == "" {
			t.Skip("set LIT_LEDGER_TEST_POSTGRES_DSN to a disposable Postgres server to boot the server on Postgres")
		}
		smokeDSN := createSmokePostgresDatabase(t, dsn)
		runServerSmoke(t, dialect.NamePostgres, []string{
			"DATA_DIR=" + t.TempDir(),
			"DB_DIALECT=postgres",
			"DATABASE_URL=" + smokeDSN,
		})
		assertSmokeRowsInPostgres(t, smokeDSN)
	})
}

func runServerSmoke(t *testing.T, dialectName string, env []string) {
	port := freeLoopbackPort(t)
	env = append(env, "PORT="+strconv.Itoa(port), "LIT_LEDGER_OTEL_BUNDLED=false")

	first := runSmokeChild(t, env, "migrate")
	if !strings.Contains(first, "migrate: "+dialectName+" schema is current; applied ") || strings.Contains(first, "applied 0 migrations") {
		t.Fatalf("first migrate run did not apply the schema:\n%s", first)
	}
	if second := runSmokeChild(t, env, "migrate"); !strings.Contains(second, "applied 0 migrations") {
		t.Fatalf("second migrate run was not idempotent:\n%s", second)
	}

	base := startSmokeServer(t, env, port)
	client := smokeClient{t: t, base: base}

	bootstrap := client.do(http.MethodPost, "/api/auth/bootstrap", "", map[string]any{"displayName": "Smoke Admin"}, http.StatusCreated)
	admin := smokeString(t, bootstrap, "sessionToken")
	libraries := client.list("/api/libraries", admin)
	if len(libraries) == 0 {
		t.Fatal("GET /api/libraries returned no default library")
	}
	library := smokeInt(t, libraries[0], "id")

	book := smokeInt(t, client.do(http.MethodPost, "/api/books", admin, map[string]any{"title": "Smoke Signals", "libraryId": library}, http.StatusCreated), "id")
	bookPath := fmt.Sprintf("/api/books/%d", book)
	client.do(http.MethodPut, bookPath, admin, map[string]any{"title": "Smoke Signals Revised", "libraryId": library}, http.StatusOK)
	if hits := client.list("/api/search?q=Revised", admin); len(hits) != 1 {
		t.Errorf("GET /api/search?q=Revised returned %d books, want 1", len(hits))
	}
	client.do(http.MethodPut, bookPath+"/reading-status", admin, map[string]any{"status": "reading"}, http.StatusOK)
	client.do(http.MethodPut, bookPath+"/rating", admin, map[string]any{"rating": 4}, http.StatusOK)
	client.do(http.MethodPut, bookPath+"/review", admin, map[string]any{"reviewText": "Worth a reread"}, http.StatusOK)
	client.do(http.MethodPost, "/api/tags", admin, map[string]any{"name": "smoke"}, http.StatusCreated)
	client.do(http.MethodPost, "/api/authors", admin, map[string]any{"name": "Smoke Author"}, http.StatusCreated)
	client.do(http.MethodPost, "/api/contacts", admin, map[string]any{"name": "Smoke Contact"}, http.StatusCreated)
	collection := smokeInt(t, client.do(http.MethodPost, "/api/collections", admin, map[string]any{"libraryId": library, "name": "Smoke Shelf"}, http.StatusCreated), "id")
	client.do(http.MethodPut, "/api/collection-books", admin, map[string]any{"collectionId": collection, "bookId": book}, http.StatusOK)

	invitation := client.do(http.MethodPost, "/api/auth/invitations", admin, map[string]any{
		"role":         "reader",
		"label":        "Family",
		"libraryScope": fmt.Sprintf("library:%d", library),
	}, http.StatusCreated)
	redeemed := client.do(http.MethodPost, "/api/auth/invitations/redeem", "", map[string]any{
		"invitationToken": smokeString(t, invitation, "invitationToken"),
		"displayName":     "Family Member",
	}, http.StatusCreated)
	member := smokeString(t, redeemed, "sessionToken")
	client.do(http.MethodGet, bookPath, member, nil, http.StatusOK)
	client.do(http.MethodPut, bookPath+"/reading-status", member, map[string]any{"status": "read"}, http.StatusOK)
	if statuses := client.list("/api/reading-status", member); len(statuses) != 1 {
		t.Errorf("member GET /api/reading-status returned %d rows, want 1", len(statuses))
	}
	client.do(http.MethodPost, "/api/opds-credentials", member, map[string]any{"libraryId": library, "label": "e-reader", "progressSync": true}, http.StatusCreated)

	wantBackup := http.StatusCreated
	if dialectName == dialect.NamePostgres {
		wantBackup = http.StatusConflict
	}
	client.do(http.MethodPost, "/api/backups", admin, nil, wantBackup)

	sweepSmokeGetRoutes(t, client, admin)
	client.do(http.MethodDelete, bookPath, admin, nil, http.StatusNoContent)
}

// sweepSmokeGetRoutes requests every GET route in docs/openapi.yaml and the
// undocumented-route allowlist, with each path parameter set to 1, and fails
// on any 5xx outside smokeExpectedServerErrors.
func sweepSmokeGetRoutes(t *testing.T, client smokeClient, token string) {
	t.Helper()
	routes := smokeGetRoutes(t)
	pathParam := regexp.MustCompile(`\{[^}]+\}|:[A-Za-z]+`)
	var failures []string
	for _, route := range routes {
		if _, ok := smokeExpectedServerErrors[route]; ok {
			continue
		}
		if status, body := client.getStatus(pathParam.ReplaceAllString(route, "1"), token); status >= http.StatusInternalServerError {
			failures = append(failures, fmt.Sprintf("GET %s -> %d %s", route, status, bytes.TrimSpace(body)))
		}
	}
	if len(failures) > 0 {
		t.Errorf("%d of %d GET routes failed:\n%s", len(failures), len(routes), strings.Join(failures, "\n"))
	}
	t.Logf("swept %d GET routes", len(routes))
}

func smokeGetRoutes(t *testing.T) []string {
	t.Helper()
	root := filepath.Join("..", "..")
	spec, err := os.ReadFile(filepath.Join(root, "docs", "openapi.yaml"))
	if err != nil {
		t.Fatalf("reading OpenAPI spec: %v", err)
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(spec, &doc); err != nil {
		t.Fatalf("parsing OpenAPI spec: %v", err)
	}
	var routes []string
	for route, operations := range doc.Paths {
		if _, ok := operations["get"]; ok && strings.HasPrefix(route, "/api/") {
			routes = append(routes, route)
		}
	}
	allowlist, err := os.ReadFile(filepath.Join(root, "internal", "api", "testdata", "openapi-undocumented-routes.txt"))
	if err != nil {
		t.Fatalf("reading undocumented-route allowlist: %v", err)
	}
	for line := range strings.Lines(string(allowlist)) {
		if route, ok := strings.CutPrefix(strings.TrimSpace(line), "GET "); ok {
			routes = append(routes, strings.TrimSpace(route))
		}
	}
	slices.Sort(routes)
	routes = slices.Compact(routes)
	if len(routes) < 100 {
		t.Fatalf("found %d GET routes, want at least 100; did the spec or allowlist format change?", len(routes))
	}
	return routes
}

type smokeClient struct {
	t    *testing.T
	base string
}

func (c smokeClient) request(method, path, token string, body any) (int, []byte) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			c.t.Fatalf("encoding %s %s body: %v", method, path, err)
		}
		reader = bytes.NewReader(encoded)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		c.t.Fatalf("building %s %s: %v", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatalf("reading %s %s response: %v", method, path, err)
	}
	return resp.StatusCode, payload
}

// getStatus returns a GET route's status without waiting for the whole body,
// because event-stream routes never finish. It reads a short body excerpt
// only to explain a server error.
func (c smokeClient) getStatus(path, token string) (int, []byte) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		c.t.Fatalf("building GET %s: %v", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < http.StatusInternalServerError {
		return resp.StatusCode, nil
	}
	excerpt, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	return resp.StatusCode, excerpt
}

// do sends the request, reports a status other than want, and returns the
// response's data object (nil for an empty or non-object body).
func (c smokeClient) do(method, path, token string, body any, want int) map[string]any {
	c.t.Helper()
	status, payload := c.request(method, path, token, body)
	if status != want {
		c.t.Fatalf("%s %s = %d, want %d: %s", method, path, status, want, bytes.TrimSpace(payload))
	}
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &envelope)
	}
	return envelope.Data
}

func (c smokeClient) list(path, token string) []map[string]any {
	c.t.Helper()
	status, payload := c.request(http.MethodGet, path, token, nil)
	if status != http.StatusOK {
		c.t.Fatalf("GET %s = %d, want 200: %s", path, status, bytes.TrimSpace(payload))
	}
	var envelope struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		c.t.Fatalf("decoding GET %s list: %v", path, err)
	}
	return envelope.Data
}

func smokeString(t *testing.T, data map[string]any, key string) string {
	t.Helper()
	value, ok := data[key].(string)
	if !ok || value == "" {
		t.Fatalf("response data has no %q string: %v", key, data)
	}
	return value
}

func smokeInt(t *testing.T, data map[string]any, key string) int64 {
	t.Helper()
	value, ok := data[key].(float64)
	if !ok || value < 1 {
		t.Fatalf("response data has no positive %q: %v", key, data)
	}
	return int64(value)
}

// smokeChildCommand returns the test binary re-invoked as the server with a
// minimal environment, so deployment settings in the caller's shell never
// leak into the smoke run.
func smokeChildCommand(t *testing.T, env []string, args ...string) *exec.Cmd {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("locating test binary: %v", err)
	}
	//#nosec G204 -- re-executes this test binary with the smoke's fixed subcommands.
	cmd := exec.Command(executable, args...)
	// A relative default such as DB_PATH=data/lit-ledger.db must never land in the source tree.
	cmd.Dir = t.TempDir()
	cmd.Env = []string{smokeChildEnv + "=1"}
	for _, key := range []string{"PATH", "HOME", "USERPROFILE", "SystemRoot", "WINDIR", "TEMP", "TMP", "TMPDIR", "LOCALAPPDATA", "APPDATA"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.Env = append(cmd.Env, env...)
	return cmd
}

func runSmokeChild(t *testing.T, env []string, args ...string) string {
	t.Helper()
	output, err := smokeChildCommand(t, env, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("lit-ledger %s failed: %v\n%s", strings.Join(args, " "), err, output)
	}
	return string(output)
}

// startSmokeServer starts the server and waits for /api/health. Cleanup
// interrupts it (kills it on Windows) and, where signals work, requires a
// clean exit.
func startSmokeServer(t *testing.T, env []string, port int) string {
	t.Helper()
	cmd := smokeChildCommand(t, env)
	output := &lockedBuffer{}
	cmd.Stdout = output
	cmd.Stderr = output
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting server: %v", err)
	}
	// done closes after Wait returns, so the readiness loop and cleanup can
	// both observe the exit; waitErr is safe to read once done is closed.
	var waitErr error
	done := make(chan struct{})
	go func() {
		waitErr = cmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		graceful := runtime.GOOS != "windows"
		if graceful {
			_ = cmd.Process.Signal(os.Interrupt)
		} else {
			_ = cmd.Process.Kill()
		}
		select {
		case <-done:
			if graceful && waitErr != nil {
				t.Errorf("server exited with %v after interrupt:\n%s", waitErr, output.String())
			}
		case <-time.After(30 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Errorf("server did not stop within 30s of an interrupt (killed: %v):\n%s", waitErr, output.String())
		}
	})

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			t.Fatalf("server exited before readiness: %v\n%s", waitErr, output.String())
		default:
		}
		resp, err := http.Get(base + "/api/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return base
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("server was not healthy within 60s:\n%s", output.String())
	return ""
}

// lockedBuffer collects a running child's output so a timeout can report it
// while os/exec is still copying into it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserving a loopback port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatalf("releasing loopback port: %v", err)
	}
	return port
}

// assertSmokeRowsInPostgres proves the server wrote to Postgres rather than
// to a SQLite file: the smoke's admin and family member are both there.
func assertSmokeRowsInPostgres(t *testing.T, dsn string) {
	t.Helper()
	conn, err := sql.Open(dialect.NewPostgres().DriverName(), dsn)
	if err != nil {
		t.Fatalf("opening smoke database: %v", err)
	}
	defer func() { _ = conn.Close() }()
	var users int
	if err := conn.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM users").Scan(&users); err != nil {
		t.Fatalf("counting smoke users in Postgres: %v", err)
	}
	if users != 2 {
		t.Fatalf("Postgres smoke database has %d users, want the admin and the family member", users)
	}
}

// createSmokePostgresDatabase creates a uniquely named database on the
// server adminDSN points at, drops it on cleanup, and returns its DSN.
func createSmokePostgresDatabase(t *testing.T, adminDSN string) string {
	t.Helper()
	name := fmt.Sprintf("lit_ledger_test_smoke_%d_%d", os.Getpid(), time.Now().UnixNano())
	admin, err := sql.Open(dialect.NewPostgres().DriverName(), adminDSN)
	if err != nil {
		t.Fatalf("opening Postgres admin connection: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("creating smoke database: %v", err)
	}
	// The server child has exited by the time this cleanup runs: t.Cleanup is LIFO.
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("dropping smoke database %s: %v", name, err)
		}
	})

	if !dialect.IsPostgresURL(adminDSN) {
		return strings.TrimSpace(adminDSN) + " dbname=" + name
	}
	parsed, err := url.Parse(strings.TrimSpace(adminDSN))
	if err != nil {
		t.Fatalf("parsing LIT_LEDGER_TEST_POSTGRES_DSN: %v", err)
	}
	parsed.Path = "/" + name
	return parsed.String()
}
