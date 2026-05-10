// Companion to supervisor_compose_contract_test.go: a pure YAML parse that
// pins down the bundled grafana/otel-lgtm sidecar's wiring in
// docker-compose.yml. Runs in every CI job (no docker daemon required) so
// a refactor that breaks the OTEL plumbing fails fast with a focused
// diagnostic instead of silently dropping observability data at runtime.
//
// Specifically asserted:
//
//  1. The `lit-ledger-otel` service exists. The bundled stack is always-on
//     by default (no profile guard) so a fresh `docker compose up` produces
//     a working /admin/observability story end-to-end.
//  2. The image is pinned to a specific grafana/otel-lgtm semver tag
//     (`X.Y.Z`), never `latest` or a floating tag like `dev`. Reproducible
//     builds matter: a silent upstream bump can flip dashboard panel APIs
//     (Tempo/Loki query schemas in particular have evolved across 0.x
//     releases) and would surface as "panels go blank after restart".
//     Bumping the version requires a deliberate edit to docker-compose.yml.
//  3. Ports 3000 (Grafana UI) and 4318 (OTLP HTTP) are published. 4317
//     (OTLP gRPC) and 9090 (Prometheus query API) are intentionally NOT
//     published: the Go app uses HTTP and operators who need PromQL can
//     reach it through Grafana Explore.
//  4. The dashboards provider YAML is bind-mounted directly at the top
//     level of Grafana's provisioning dashboards dir under a non-colliding
//     filename (the provisioner reads that dir non-recursively, so subdir
//     mounts are silently ignored), and the dashboard JSON dir is mounted
//     at /etc/dashboards. Datasource provisioning is intentionally NOT
//     overridden — the upstream image already ships Prometheus/Loki/Tempo/
//     Pyroscope datasources with the stable UIDs used by our dashboards.
//  5. The `lit-ledger` service environment includes
//     OTEL_EXPORTER_OTLP_ENDPOINT pointing at the bundled service over
//     OTLP HTTP, so the app and the bundled collector agree on the
//     transport without operator-side wiring.
//  6. The `lit-ledger` service depends on `lit-ledger-otel` with
//     `condition: service_started` (NOT service_healthy): observability
//     must not gate the app, and the in-process ring buffer covers the
//     gap before the OTLP collector is ready.
//  7. The `lit-ledger-otel` healthcheck uses a GET-style readiness probe
//     (not `wget --spider`/HEAD) to avoid false unhealthy states that break
//     `docker compose --wait` despite the stack being up.
//
// Helpers (`parseCompose`, `composeFilePath`, `requireService`,
// `extractEnv`, `volumeMountedAt`, `asMap`, `asString`) are shared with
// supervisor_compose_contract_test.go in the same package.
package docker

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// portPublished reports whether the named service publishes a `host:container`
// port mapping for the given container port. It accepts both short-form
// strings ("3000:3000", "3000:3000/tcp") and the long-form map
// (target/published) — the compose file currently uses short-form, but
// this test should not break when an operator switches forms.
func portPublished(svc map[string]any, container string) bool {
	portsRaw, ok := svc["ports"]
	if !ok {
		return false
	}
	ports, ok := portsRaw.([]any)
	if !ok {
		return false
	}
	for _, p := range ports {
		switch entry := p.(type) {
		case string:
			// Strip optional `/tcp` or `/udp` protocol suffix before split.
			s := entry
			if i := strings.IndexByte(s, '/'); i >= 0 {
				s = s[:i]
			}
			parts := strings.Split(s, ":")
			// Last segment is the container port for both `H:C` and `IP:H:C`.
			if len(parts) == 0 {
				continue
			}
			if parts[len(parts)-1] == container {
				return true
			}
		case map[string]any:
			// Long-form: target = container port (yaml.v3 may decode as int).
			switch t := entry["target"].(type) {
			case int:
				if strconv.FormatInt(int64(t), 10) == container {
					return true
				}
			case int64:
				if strconv.FormatInt(t, 10) == container {
					return true
				}
			case string:
				if t == container {
					return true
				}
			}
		}
	}
	return false
}

// hostPathMountedAt scans services.<svc>.volumes for a bind mount whose
// host path equals (or has the suffix) hostSuffix and whose container
// target equals targetPath. Bind paths are written relative to the
// compose file directory (e.g. `./otel/dashboards`), so we match on
// suffix to avoid coupling the test to absolute-path normalization.
func hostPathMountedAt(svc map[string]any, hostSuffix, targetPath string) bool {
	volsRaw, ok := svc["volumes"]
	if !ok {
		return false
	}
	vols, ok := volsRaw.([]any)
	if !ok {
		return false
	}
	for _, v := range vols {
		switch entry := v.(type) {
		case string:
			// Short-form: `src:/dst[:opts]`. Use SplitN(2) so a `:ro`
			// option suffix is grouped with the target+opts portion,
			// then split off again to compare just the target.
			parts := strings.SplitN(entry, ":", 2)
			if len(parts) != 2 {
				continue
			}
			src := parts[0]
			rest := parts[1]
			tgt := rest
			if i := strings.LastIndex(rest, ":"); i >= 0 {
				// `:ro` / `:rw` / `:Z` style options trail the target.
				maybeOpts := rest[i+1:]
				if maybeOpts == "ro" || maybeOpts == "rw" || maybeOpts == "z" || maybeOpts == "Z" || maybeOpts == "delegated" || maybeOpts == "cached" {
					tgt = rest[:i]
				}
			}
			if strings.HasSuffix(src, hostSuffix) && tgt == targetPath {
				return true
			}
		case map[string]any:
			src, _ := entry["source"].(string)
			tgt, _ := entry["target"].(string)
			tp, _ := entry["type"].(string)
			if tp != "" && tp != "bind" {
				continue
			}
			if strings.HasSuffix(src, hostSuffix) && tgt == targetPath {
				return true
			}
		}
	}
	return false
}

// dependsOnCondition returns the `condition` value for the given dep on
// the named service, plus a bool reporting whether the dep was found.
// Compose accepts both short-form (`depends_on: [a, b]`) and long-form
// (`depends_on: { a: { condition: service_healthy } }`) — only the long
// form encodes a condition, so the short form cannot satisfy this test
// even if the dep is named.
func dependsOnCondition(svc map[string]any, depName string) (string, bool) {
	depsRaw, ok := svc["depends_on"]
	if !ok {
		return "", false
	}
	deps, ok := depsRaw.(map[string]any)
	if !ok {
		// Short-form list (no condition encoded).
		return "", false
	}
	depRaw, ok := deps[depName]
	if !ok {
		return "", false
	}
	dep, ok := depRaw.(map[string]any)
	if !ok {
		return "", false
	}
	cond, ok := dep["condition"].(string)
	if !ok {
		return "", false
	}
	return cond, true
}

// healthcheckCommand extracts services.<svc>.healthcheck.test as a shell
// command string. Compose supports both short string and list forms.
// For list forms, we flatten all string tokens (e.g.
// ["CMD-SHELL", "..."] or ["CMD", "wget", ...]) so callers can match
// behavior-level invariants independent of exact array shape.
func healthcheckCommand(svc map[string]any) (string, bool) {
	hcRaw, ok := svc["healthcheck"]
	if !ok {
		return "", false
	}
	hc, ok := hcRaw.(map[string]any)
	if !ok {
		return "", false
	}
	testRaw, ok := hc["test"]
	if !ok {
		return "", false
	}
	switch test := testRaw.(type) {
	case string:
		if strings.TrimSpace(test) == "" {
			return "", false
		}
		return test, true
	case []any:
		if len(test) == 0 {
			return "", false
		}
		parts := make([]string, 0, len(test))
		for _, tokenRaw := range test {
			token, ok := tokenRaw.(string)
			if !ok {
				return "", false
			}
			token = strings.TrimSpace(token)
			if token == "" {
				continue
			}
			parts = append(parts, token)
		}
		if len(parts) == 0 {
			return "", false
		}
		return strings.Join(parts, " "), true
	default:
		return "", false
	}
}

func TestOTelComposeContract(t *testing.T) {
	t.Parallel()
	path := composeFilePath(t)
	doc := parseCompose(t, path)

	// 1. lit-ledger-otel service exists.
	otel := requireService(t, doc, "lit-ledger-otel",
		"lit-ledger-otel sidecar contract — the bundled grafana/otel-lgtm container is required by default; if you intentionally removed it, also remove OTEL_EXPORTER_OTLP_ENDPOINT and the depends_on entry from the lit-ledger service")

	// 2. Image starts with `grafana/otel-lgtm:` and the tag matches semver
	//    (X.Y.Z). Floating tags like `latest`, `dev`, `0.26`, or branch
	//    names are rejected — bumping the pinned version is a deliberate
	//    operator action that requires editing docker-compose.yml.
	t.Run("image pinned to a specific grafana/otel-lgtm semver tag", func(t *testing.T) {
		t.Parallel()
		imgRaw, ok := otel["image"]
		if !ok {
			t.Fatalf("services.lit-ledger-otel.image missing — pin to a specific grafana/otel-lgtm tag (e.g. grafana/otel-lgtm:0.26.0); never use `latest` for reproducibility")
		}
		img, ok := imgRaw.(string)
		if !ok {
			t.Fatalf("services.lit-ledger-otel.image: expected string, got %T", imgRaw)
		}
		const prefix = "grafana/otel-lgtm:"
		if !strings.HasPrefix(img, prefix) {
			t.Fatalf("services.lit-ledger-otel.image=%q — must start with %q (the bundled LGTM stack is the only supported image; if you replaced it, update this contract test deliberately)", img, prefix)
		}
		tag := strings.TrimPrefix(img, prefix)
		if tag == "" {
			t.Fatalf("services.lit-ledger-otel.image=%q has no tag — pin to a specific semver tag like %q for reproducible builds; never use `latest`", img, prefix+"0.26.0")
		}
		// Strict semver `MAJOR.MINOR.PATCH` (no pre-release / build
		// metadata). This rejects `latest`, `dev`, `0.26`, branch names,
		// and any other floating reference. Bumping the pinned version
		// requires a deliberate edit here AND in docker-compose.yml.
		semver := regexp.MustCompile(`^\d+\.\d+\.\d+$`)
		if !semver.MatchString(tag) {
			t.Fatalf("services.lit-ledger-otel.image=%q — tag %q must match semver `^\\d+\\.\\d+\\.\\d+$` (e.g. %q). Floating tags like `latest`, `dev`, or major.minor short forms are rejected because they silently move across upstream releases and break dashboard panel APIs; bumping requires a deliberate edit", img, tag, prefix+"0.26.0")
		}
	})

	// 3. Ports 3000 (Grafana UI) and 4318 (OTLP HTTP) are published. The
	//    Go app uses HTTP (4318) for OTLP, so 4317 (gRPC) is not exposed
	//    by default; 9090 (Prometheus query API) is also not exposed —
	//    operators who need PromQL can use Grafana Explore.
	t.Run("OTLP HTTP and Grafana ports published", func(t *testing.T) {
		t.Parallel()
		for _, port := range []string{"3000", "4318"} {
			if !portPublished(otel, port) {
				t.Errorf("services.lit-ledger-otel.ports does not publish container port %s — the bundled stack expects Grafana on 3000 and OTLP HTTP on 4318; without this mapping operators on the host cannot reach the dashboard or sanity-check OTLP ingest", port)
			}
		}
	})

	// 4. Bind mounts include the dashboards provider YAML (mounted at the
	//    top level of Grafana's provisioning dashboards dir under a
	//    non-colliding filename) and the dashboard JSON dir. Datasource
	//    provisioning is intentionally NOT overridden — the upstream image
	//    already ships Prometheus/Loki/Tempo/Pyroscope datasources with
	//    the stable UIDs (`prometheus`, `loki`, `tempo`, `pyroscope`)
	//    used by our dashboards.
	t.Run("dashboards provider + dashboards directory bind-mounted", func(t *testing.T) {
		t.Parallel()
		const dashboardsTarget = "/etc/dashboards"
		if !hostPathMountedAt(otel, "otel/dashboards", dashboardsTarget) {
			t.Errorf("services.lit-ledger-otel.volumes does not bind-mount ./otel/dashboards at %s — without it Grafana cannot load lit-ledger-overview.json / lit-ledger-jobs.json and the dashboard provider config has nothing to scan", dashboardsTarget)
		}
		// The dashboards provider YAML must be mounted DIRECTLY at the
		// top-level provisioning dashboards dir (not under a `custom/`
		// subdir, which the provisioner ignores) under a non-colliding
		// filename so the file is read alongside the upstream image's
		// own provider configs.
		const wantTargetPrefix = "/otel-lgtm/grafana/conf/provisioning/dashboards/"
		hasDashboardsProvider := false
		volsRaw, _ := otel["volumes"].([]any)
		for _, v := range volsRaw {
			s, ok := v.(string)
			if !ok {
				continue
			}
			// Short-form `src:tgt[:opts]`. The host suffix should be the
			// dashboards.yml file and the target should sit directly in
			// the provisioning dashboards dir (not in a subdir).
			parts := strings.SplitN(s, ":", 2)
			if len(parts) != 2 {
				continue
			}
			src := parts[0]
			rest := parts[1]
			tgt := rest
			if i := strings.LastIndex(rest, ":"); i >= 0 {
				maybeOpts := rest[i+1:]
				if maybeOpts == "ro" || maybeOpts == "rw" || maybeOpts == "z" || maybeOpts == "Z" || maybeOpts == "delegated" || maybeOpts == "cached" {
					tgt = rest[:i]
				}
			}
			if !strings.HasSuffix(src, "otel/grafana-provisioning/dashboards/dashboards.yml") {
				continue
			}
			if !strings.HasPrefix(tgt, wantTargetPrefix) {
				continue
			}
			// Reject mounts whose target is a subdir of the provisioning
			// dashboards dir (e.g. `.../dashboards/custom/foo.yaml`) —
			// Grafana's provisioner reads only the top level.
			tail := strings.TrimPrefix(tgt, wantTargetPrefix)
			if tail == "" || strings.Contains(tail, "/") {
				continue
			}
			hasDashboardsProvider = true
		}
		if !hasDashboardsProvider {
			t.Errorf("services.lit-ledger-otel.volumes does not bind-mount ./otel/grafana-provisioning/dashboards/dashboards.yml directly into %s<filename> — Grafana's provisioner reads that dir non-recursively, so subdir mounts (e.g. `/.../dashboards/custom/dashboards.yml`) are silently ignored and the auto-provisioned panels never appear", wantTargetPrefix)
		}
	})

	// 4b. Healthcheck probe must avoid HEAD (`wget --spider`) because
	//     Grafana can report non-2xx to HEAD on /api/health while a normal
	//     GET is healthy. That mismatch causes false unhealthy states and
	//     flakes `docker compose --wait` callers (dev-deps-up/dev.sh).
	t.Run("healthcheck uses a non-HEAD readiness probe", func(t *testing.T) {
		t.Parallel()
		cmd, ok := healthcheckCommand(otel)
		if !ok {
			t.Fatalf("services.lit-ledger-otel.healthcheck.test missing or unparsable — define a concrete shell probe command so compose --wait has deterministic readiness semantics")
		}
		lowerCmd := strings.ToLower(cmd)
		if strings.Contains(lowerCmd, "--spider") {
			t.Fatalf("services.lit-ledger-otel.healthcheck.test=%q uses wget --spider (HEAD) — replace with a GET-style probe to avoid false unhealthy states", cmd)
		}
		if !strings.Contains(lowerCmd, "/api/health") {
			t.Fatalf("services.lit-ledger-otel.healthcheck.test=%q does not probe /api/health — keep healthchecks anchored to Grafana's health endpoint", cmd)
		}

		usesWget := strings.Contains(lowerCmd, "wget")
		usesCurl := strings.Contains(lowerCmd, "curl")
		if !usesWget && !usesCurl {
			t.Fatalf("services.lit-ledger-otel.healthcheck.test=%q does not invoke wget or curl — expected an explicit HTTP GET probe", cmd)
		}
		if usesWget {
			hasDevNullSink := strings.Contains(lowerCmd, "/dev/null") &&
				(strings.Contains(lowerCmd, "-o") || strings.Contains(lowerCmd, "--output-document"))
			if !hasDevNullSink {
				t.Fatalf("services.lit-ledger-otel.healthcheck.test=%q runs wget without sending output to /dev/null (expected GET semantics via -O or --output-document)", cmd)
			}
		}

		if strings.Contains(lowerCmd, "--head") || strings.Contains(cmd, " -I") || strings.Contains(cmd, "\t-I") {
			t.Fatalf("services.lit-ledger-otel.healthcheck.test=%q uses an explicit HEAD probe; use GET semantics for readiness", cmd)
		}
	})

	// 5. lit-ledger service has OTEL_EXPORTER_OTLP_ENDPOINT pointing at
	//    the bundled collector.
	t.Run("lit-ledger ships to the bundled collector by default", func(t *testing.T) {
		t.Parallel()
		const want = "http://lit-ledger-otel:4318"
		main := requireService(t, doc, "lit-ledger", "OTEL_EXPORTER_OTLP_ENDPOINT contract")
		got, ok := extractEnv(t, main, "lit-ledger", "OTEL_EXPORTER_OTLP_ENDPOINT")
		if !ok {
			t.Fatalf("services.lit-ledger.environment.OTEL_EXPORTER_OTLP_ENDPOINT missing — set it to %q so the in-process exporter reaches the bundled collector over the lit-ledger-deps network", want)
		}
		if got != want {
			t.Fatalf("services.lit-ledger.environment.OTEL_EXPORTER_OTLP_ENDPOINT=%q — expected %q (bundled stack); to ship to an external collector instead, change this value, keep LIT_LEDGER_OTEL_BUNDLED=true so OTLP export stays enabled, and remove the lit-ledger-otel depends_on entry if disabling the bundled sidecar", got, want)
		}
	})

	// 5b. Bundled mode defaults on in compose when endpoint points at the
	//     bundled collector. Setting this false silently disables OTLP
	//     exporters even if OTEL_EXPORTER_OTLP_ENDPOINT is configured.
	t.Run("lit-ledger explicitly enables bundled OTEL mode", func(t *testing.T) {
		t.Parallel()
		main := requireService(t, doc, "lit-ledger", "LIT_LEDGER_OTEL_BUNDLED contract")
		got, ok := extractEnv(t, main, "lit-ledger", "LIT_LEDGER_OTEL_BUNDLED")
		if !ok {
			t.Fatalf("services.lit-ledger.environment.LIT_LEDGER_OTEL_BUNDLED missing — set it to \"true\" for bundled compose defaults so OTLP exporters are not silently disabled")
		}
		if strings.ToLower(got) != "true" {
			t.Fatalf("services.lit-ledger.environment.LIT_LEDGER_OTEL_BUNDLED=%q — expected \"true\" for bundled compose defaults; if set false, also remove bundled OTEL endpoint/dependency wiring", got)
		}
	})

	// 6. lit-ledger depends_on lit-ledger-otel with condition: service_started.
	//    Intentionally NOT service_healthy: observability must not gate the
	//    app, the LGTM image is large on first pull, and the in-process
	//    ring buffer covers the gap before the collector is ready.
	t.Run("lit-ledger does not let observability gate the app", func(t *testing.T) {
		t.Parallel()
		main := requireService(t, doc, "lit-ledger", "depends_on started contract")
		cond, ok := dependsOnCondition(main, "lit-ledger-otel")
		if !ok {
			t.Fatalf("services.lit-ledger.depends_on.lit-ledger-otel.condition missing — declare it as `service_started` so observability does not gate app startup; if the bundled stack is intentionally optional, also remove OTEL_EXPORTER_OTLP_ENDPOINT")
		}
		const want = "service_started"
		if cond != want {
			t.Fatalf("services.lit-ledger.depends_on.lit-ledger-otel.condition=%q — must be %q so a slow first pull or crash-looping LGTM container does not block lit-ledger from coming up; the OTLP exporter is async and the in-process ring buffer covers the gap", cond, want)
		}
	})
}
