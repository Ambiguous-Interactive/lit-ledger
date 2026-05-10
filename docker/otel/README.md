# Bundled Grafana LGTM stack

`docker/docker-compose.yml` ships with an always-on `lit-ledger-otel`
service running [`grafana/otel-lgtm`][upstream] — a single image bundling:

- OpenTelemetry Collector (OTLP gRPC `:4317`, OTLP HTTP `:4318`)
- Loki (logs) on `:3100`
- Tempo (traces) on `:3200`
- Pyroscope (profiling)
- Prometheus (metrics) on `:9090`
- Grafana (UI) on `:3000`

The dockerized lit-ledger service ships traces, metrics, and logs to it
by default via
`OTEL_EXPORTER_OTLP_ENDPOINT=http://lit-ledger-otel:4318`.
Host-native launches use a runtime-aware implicit default endpoint
(`http://127.0.0.1:4318`) and the dev launchers ensure the bundled
collector when Docker is reachable.

## Auth posture and security

> **Read this before publishing the stack on a remotely-accessible
> interface.** The upstream image enables anonymous access to Grafana
> by default, and its default anonymous role is **Admin**. We override
> that to **Viewer** in `docker-compose.yml`
> (`GF_AUTH_ANONYMOUS_ORG_ROLE=Viewer`), but Viewer is still
> unauthenticated read-only access to all dashboards, datasources, and
> any data you've sent to Loki/Tempo/Prometheus.

What the compose file actually publishes:

| Host port | Container port | Service              | Notes                                                                |
| --------- | -------------- | -------------------- | -------------------------------------------------------------------- |
| `3000`    | `3000`         | Grafana UI           | Anonymous Viewer; no admin login required to read dashboards.        |
| `4318`    | `4318`         | OTLP HTTP receiver   | Used by the lit-ledger app inside the bridge network by default.     |
| _(none)_  | `4317`         | OTLP gRPC receiver   | Intentionally NOT published; the Go app uses HTTP. Add deliberately. |
| _(none)_  | `9090`         | Prometheus query API | Intentionally NOT published; use Grafana Explore for ad-hoc PromQL.  |

**For typical self-hosted deployments**, bind these ports to
`127.0.0.1` rather than the default `0.0.0.0`:

```yaml
ports:
  - "127.0.0.1:3000:3000"
  - "127.0.0.1:4318:4318"
```

If you need remote access to Grafana, **front it with an authenticating
reverse proxy** (Caddy/nginx/Traefik with basic auth or OIDC). Do NOT
publish on `0.0.0.0` without auth in front of it — Viewer access still
exposes any dashboards you build, and downstream Loki/Tempo can leak
log/trace contents that your application considers sensitive.

If you need real Grafana logins, also set:

```yaml
environment:
  GF_AUTH_ANONYMOUS_ENABLED: "false"
  GF_SECURITY_ADMIN_PASSWORD: "<rotate-me>"
```

## What is provisioned

| Path                                             | Purpose                                                                                                                                                                                                                                                                    |
| ------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `grafana-provisioning/dashboards/dashboards.yml` | Tells Grafana to scan `/etc/dashboards` for JSON dashboards. Mounted directly at the top of the provisioning dashboards dir under a non-colliding filename (`lit-ledger-dashboards.yaml`) — Grafana reads that dir non-recursively, so subdir mounts are silently ignored. |
| `dashboards/lit-ledger-overview.json`            | HTTP request rate, latency, error rate, error logs, span counts.                                                                                                                                                                                                           |
| `dashboards/lit-ledger-jobs.json`                | Enrichment queue depth, in-flight by type, recent failures. Some panels require Phase 2 metrics.                                                                                                                                                                           |

Datasources are **NOT** provisioned by this repo: the upstream
`grafana/otel-lgtm` image already ships Prometheus, Loki, Tempo, and
Pyroscope datasources with the stable UIDs `prometheus`, `loki`,
`tempo`, and `pyroscope`. Our dashboard JSON references those UIDs
directly.

## Configuration environment variables

The lit-ledger app reads these at startup (see
`internal/observability/otel.go` for the canonical defaults). All are
optional; the bundled compose file sets `OTEL_EXPORTER_OTLP_ENDPOINT`
to the in-network bundled stack and leaves the rest at defaults.

| Variable                        | Default                                                                                                          | Purpose                                                                                                                                                                                                                                                                                                     |
| ------------------------------- | ---------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `LIT_LEDGER_OTEL_BUNDLED`       | `true`                                                                                                           | Toggles OTLP export to the bundled LGTM stack. `false` skips the OTLP exporters at startup; the in-process ring buffer (`/admin/observability`) keeps working.                                                                                                                                              |
| `OTEL_EXPORTER_OTLP_ENDPOINT`   | Runtime-aware implicit default: `http://lit-ledger-otel:4318` (container), `http://127.0.0.1:4318` (host-native) | OTLP HTTP endpoint URL. Explicit values are never rewritten. When OTLP export is enabled (`LIT_LEDGER_OTEL_BUNDLED=true`), startup validates empty / scheme-less / host-less values and fails boot rather than silently demoting to localhost. Point this at an external collector to ship outside compose. |
| `LIT_LEDGER_OTEL_RING_CAPACITY` | `1000`                                                                                                           | Per-kind capacity of the in-memory ring buffer powering `/admin/observability`. Four rings (logs / spans / metrics / events) each hold this many records before evicting oldest.                                                                                                                            |
| `LIT_LEDGER_OTEL_TRACE_RATIO`   | `1.0`                                                                                                            | ParentBased/TraceIDRatioBased sampling ratio in `[0, 1]`. `1.0` ships every span; lower values reduce OTLP volume on busy deployments. Values outside the range fall back to the default.                                                                                                                   |
| `LIT_LEDGER_LOG_LEVEL`          | `INFO`                                                                                                           | Minimum slog level for the OTEL slog bridge: `DEBUG` / `INFO` / `WARN` / `ERROR` (or any signed integer in `slog.Level` range). The level gate sits above the bridge handler so a `DEBUG` firehose can never saturate the OTLP pipeline.                                                                    |

`LIT_LEDGER_OTEL_RING_CAPACITY` and `LIT_LEDGER_OTEL_TRACE_RATIO`
emit a single warning to stderr at config-build time when the value
is malformed; the default is used in their place.

## Startup behavior and fallback semantics

- When OTLP export is enabled (`LIT_LEDGER_OTEL_BUNDLED=true`), OTLP
  endpoint strings are validated at startup. Empty/scheme-less/host-
  less values fail fast with a startup error.
- When OTLP export is disabled (`LIT_LEDGER_OTEL_BUNDLED=false`), OTLP
  endpoint validation and startup preflight are skipped for that
  process.
- With OTLP export enabled, syntactically valid but unreachable OTLP
  endpoints do NOT block app startup. The process logs one startup
  warning, disables OTLP exporters for that process, and keeps
  ring-buffer observability fully enabled.
- Async OTEL SDK exporter errors are bounded to prevent log storms:
  repeated errors are deduplicated by a normalized key, rate-limited by
  cooldown, and tracked in a bounded key set.

## Host-native launcher behavior

- `scripts/dev.sh` ensures `lit-ledger-otel` before backend launch when
  Docker is reachable. If the collector is already running, it is
  reused and left alone; if startup fails, the launcher fails loud with
  diagnostics and exits non-zero (use `--no-otel` or
  `LIT_LEDGER_OTEL_BUNDLED=false` to opt out intentionally).
- `scripts/dev-deps-up.sh` also ensures `lit-ledger-otel` before it
  starts the dev-deps supervisor stack. OTEL bootstrap failures are
  fatal in bundled mode (non-zero exit with remediation text) rather
  than warn-and-continue.
- When Docker is unavailable or unreachable, `scripts/dev.sh` skips OTEL
  bootstrap and continues host-native startup; the app still serves
  `/admin/observability` from the in-process ring buffer.
- `scripts/dev-deps-up.sh` is a docker-compose launcher and therefore
  requires Docker availability to bring up the dev-deps stack.

## Disabling the bundled stack

You have three options, in increasing order of permanence.

1. **Stop the container for this session:**

   ```bash
   docker compose stop lit-ledger-otel
   ```

The lit-ledger app falls back to its in-process ring buffer (last 1000
spans/logs/metrics/events — see `internal/observability/ringbuf`) that backs
`/admin/observability` in the SPA. OTLP export will fail until the
container is back up; that is logged but does not crash the app.
Because `depends_on` uses `condition: service_started` (not
`service_healthy`), stopping or scaling lit-ledger-otel never blocks
the main app from booting.

1. **Disable the OTLP exporter without stopping the container:**

   ```bash
   LIT_LEDGER_OTEL_BUNDLED=false docker compose up -d lit-ledger
   ```

   The app skips the OTLP exporter at startup; only the in-process ring
   buffer is populated. Grafana stays up but receives no new data from
   this app.

1. **Point at an external collector instead:**

   ```bash
   OTEL_EXPORTER_OTLP_ENDPOINT=http://otel.example.internal:4318 \
     docker compose up -d lit-ledger
   docker compose stop lit-ledger-otel
   ```

Keep `LIT_LEDGER_OTEL_BUNDLED=true` (the default) so OTLP exporters
stay enabled and the app ships to the configured external endpoint.

## Adding a new dashboard

1. Drop a Grafana dashboard JSON (export from the UI or hand-write) into
   `docker/otel/dashboards/`.
1. Pick a stable, descriptive `uid` and add `tags: ["lit-ledger",
"auto-provisioned"]` so the SPA's "open in Grafana" deep links can
   find it.
1. Reference data sources by UID — `prometheus`, `loki`, `tempo`,
   `pyroscope` — not by name; the upstream image ships those UIDs and
   our dashboards rely on them.
1. Use OTEL stable HTTP semantic-convention metric names. The OTLP-to-
   Prometheus translation produces, for example,
   `http_server_request_duration_seconds_count` /
   `http_server_request_duration_seconds_bucket` with the label
   `http_response_status_code` (NOT `http_status_code`, NOT
   `http_server_requests_total`).
1. Validate JSON locally:

   ```bash
   python3 -m json.tool docker/otel/dashboards/your-dashboard.json
   ```

1. Restart the otel service or wait up to `updateIntervalSeconds` (30 s)
   for Grafana to pick up the new file:

   ```bash
   docker compose restart lit-ledger-otel
   ```

## Why we don't bind `/var/run/docker.sock`

The bundled stack is a sibling service on the `lit-ledger-deps` bridge
network. It does not need Docker daemon access — only the
`lit-ledger-supervisor` sidecar mounts the docker socket, and the
`scripts/lint-no-docker-socket-in-main.sh` lint enforces that no other
service does. Adding the socket mount here would silently widen the
blast radius of an `ADMIN_TOKEN` leak.

## Upgrading the image

The compose file pins to a specific `grafana/otel-lgtm` semver tag
(currently `0.26.0`). The contract test in
`docker/otel_compose_contract_test.go` enforces a strict
`^\d+\.\d+\.\d+$` match — `latest`, `dev`, and major.minor short forms
are rejected so a bump is always a deliberate, reviewed edit. To bump:

1. Check upstream for the latest stable release at
   <https://hub.docker.com/r/grafana/otel-lgtm/tags>.
2. Edit the `image:` line in `docker/docker-compose.yml`.
3. Re-run `docker compose -f docker/docker-compose.yml config --quiet`
   plus the contract tests in this directory (`go test ./docker/...`).
4. Rebuild and bring the stack up to verify Grafana boots.

[upstream]: https://github.com/grafana/docker-otel-lgtm
