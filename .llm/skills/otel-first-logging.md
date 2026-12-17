# Skill: OTEL-First Logging

<!-- trigger: otel, opentelemetry, slog, log.Printf, log.Fatal, slog.Default, observability, ring-buffer, tracer, meter, OTLP, LIT_LEDGER_OTEL, LIT_LEDGER_LOG_LEVEL | All logging, metrics, and spans flow through OTEL providers; no slog.Default() or log.* outside the init file | Feature -->

**Trigger**: Any new logging, metric, or span instrumentation; any
review of code that calls `log.*` or `slog.Default()`.

---

## When to Use

- Adding a logger to a new service or subsystem
- Adding a counter, histogram, or span to existing code
- Reviewing a PR that touches logging or instrumentation
- Wiring a new env var that controls observability behaviour

## When NOT to Use

- Test files — tests may use `t.Log` and `slog.New(...)` freely.
- The single OTEL init file (`internal/observability/otel.go`)
  itself, which IS the bridge.

---

## The Rule

NEVER call `log.Printf`, `log.Println`, `log.Fatal*`, `log.Print`, or
`slog.Default()` outside the OTEL init file. The default `log` package
writes to a process-global `os.Stderr` and bypasses the OTEL log
bridge — meaning the in-app dashboard, ring buffer, and Loki all miss
the record.

Locked in by:

- [`internal/contracts/log_default_contract_test.go`](../../internal/contracts/log_default_contract_test.go) —
  AST-bans the call sites across `cmd/...` and `internal/...`.
  Allowlist: this contract test, `internal/observability/otel.go`,
  and the existing Echo log-format contract.
- [`cmd/server/otel_init_contract_test.go`](../../cmd/server/otel_init_contract_test.go) —
  asserts `cmd/server/main.go` calls `observability.Init` BEFORE
  `api.RegisterRoutes` and that `middleware.RequestLoggerWithConfig`
  is absent.

## How to Get a Logger

Every service has a constructor-injected `*slog.Logger`. The default
is a discard logger:

```go
slog.New(slog.NewTextHandler(io.Discard, nil))
```

Production wires the OTEL-backed logger via the cross-service options
pattern in
[`internal/services/options.go`](../../internal/services/options.go):

```go
svc := services.NewBookService(repo,
    services.WithLogger(providers.Slog),
    services.WithBus(providers.Bus),
)
```

New services follow the `Option func(svc any)` pattern. Implement the
package-private `loggerSetter` interface (`setLogger(*slog.Logger)`)
so the same option slice composes uniformly across constructors at
the router layer.

## Metrics + Spans

Both come from the providers in
[`internal/observability/otel.go`](../../internal/observability/otel.go).
The init function returns a `Providers` struct holding `Tracer`,
`Meter`, and `Slog`.

```go
// New histogram for a subsystem
meter := providers.Meter.Meter("lit-ledger.enrichment")
hist, _ := meter.Float64Histogram("enrichment.merge.duration",
    metric.WithUnit("s"))

// New span
tracer := providers.Tracer.Tracer("lit-ledger.enrichment")
ctx, span := tracer.Start(ctx, "MergeMetadata")
defer span.End()
```

Use semantic-convention names where they exist
(`http.server.request.duration`, `db.client.connections.usage`); fall
back to `lit-ledger.<subsystem>.<noun>` for project-specific signals.

## Env Vars

Defaults documented in
[`docker/otel/README.md`](../../docker/otel/README.md).

| Variable                        | Default       | Effect                                                                                                                         |
| ------------------------------- | ------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `LIT_LEDGER_LOG_LEVEL`          | `info`        | Minimum slog level for the bridge logger                                                                                       |
| `LIT_LEDGER_OTEL_TRACE_RATIO`   | `1.0`         | ParentBased/TraceIDRatioBased sample fraction                                                                                  |
| `LIT_LEDGER_OTEL_RING_CAPACITY` | `1000`        | Per-kind ring-buffer capacity; clamped to `[100, 100000]`                                                                      |
| `LIT_LEDGER_OTEL_BUNDLED`       | `true`        | Enable OTLP export to the bundled LGTM stack                                                                                   |
| `OTEL_EXPORTER_OTLP_ENDPOINT`   | runtime-aware | OTLP HTTP endpoint URL (`http://lit-ledger-otel:4318` in containers, `http://127.0.0.1:4318` on host-native implicit defaults) |

Invalid numeric/log-level values (`LIT_LEDGER_OTEL_RING_CAPACITY`,
`LIT_LEDGER_OTEL_TRACE_RATIO`, `LIT_LEDGER_LOG_LEVEL`) log a warning
and fall back to defaults. `LIT_LEDGER_OTEL_BUNDLED` uses
`strconv.ParseBool`; invalid values fall back to `true` (same as
unset/empty). `OTEL_EXPORTER_OTLP_ENDPOINT` is stricter: when OTLP
export is enabled, empty/scheme-less/host-less values are hard startup
errors.

## OTEL Reliability Invariants

These invariants are mandatory for any OTEL wiring change.

- **Host-native defaults must not use docker-only hostnames.**
  Implicit endpoint defaults are runtime-aware: inside containers,
  keep `http://lit-ledger-otel:4318`; on host-native launches, rewrite
  that implicit default to `http://127.0.0.1:4318`. Explicit operator-
  supplied endpoints are never rewritten.
- **Launchers must auto-ensure bundled OTEL when Docker is reachable.**
  `scripts/dev.sh` should best-effort start `lit-ledger-otel` from
  `docker/docker-compose.yml` before backend launch (after optional
  deps-stack startup). `scripts/dev-deps-up.sh` should best-effort
  start the same service before launching the dev-deps compose stack.
  OTEL bootstrap failures are WARN-and-continue, not fatal startup
  blockers.
- **Startup resilience is required.**
  When OTLP export is enabled, the OTLP startup path must validate
  malformed endpoint strings as hard config errors. When OTLP export is
  disabled, endpoint validation is skipped. For syntactically valid
  endpoints, startup unreachability is degradable: disable OTLP
  exporters for this process, keep ring-buffer providers enabled, and
  continue startup.
- **Bound OTEL error noise.**
  Async OTEL SDK exporter errors must flow through a limiter that
  normalizes dynamic error keys, rate-limits repeats with cooldown, and
  caps high-cardinality key state to avoid unbounded log spam.

Locked in by:

- `internal/observability/otel_test.go`
  (`TestResolveOTLPEndpointForRuntimeMatrix`,
  `TestInit_OTLPPreflightUnreachableDoesNotFailStartup`,
  `TestOTELSDKErrorLimiter_DedupesWithinCooldown`,
  `TestOTELSDKErrorLimiter_BoundsHighCardinalityState`).
- `scripts/dev.test.sh`
  (`test_ensure_bundled_otel_compose_up_includes_service_target`,
  `test_ensure_bundled_otel_failure_is_fatal`).
- `scripts/dev-deps.test.sh`
  (`test_dev_deps_up_ensures_bundled_otel_service_target`,
  `test_dev_deps_up_otel_failure_is_fatal`).
- `scripts/dev-deps-otel-required.test.sh`
  (`otel_up_failure_aborts_with_nonzero_exit`).

## Bundled collector startup must fail loud

`scripts/dev.sh` and `scripts/dev-deps-up.sh` MUST treat a
`docker compose up lit-ledger-otel` failure as fatal unless the operator
opted out via `--no-otel` OR `LIT_LEDGER_OTEL_BUNDLED=false` (both
honored, flag wins). Silent fallback produces one warn line then weeks
of missing telemetry. `preflightOTLPEndpoint` retains graceful
degradation in production but demotes the unreachable-startup log to
INFO when the endpoint defaulted (env unset). Backed by
`scripts/dev.test.sh`, `scripts/dev-deps-otel-required.test.sh`, and
`internal/observability/otlp_warn_severity_contract_test.go`.

## Activity correlation

`services.WithActivity(ctx, kind, id)` (re-exports
`observability.WithActivity`) tags every log/span emitted under that ctx
with `lit_ledger.activity.{kind,id}` via the slog shim in
`internal/observability/activity_slog_handler.go`. Long-running services
surfacing in `ActivityService` MUST tag their entrypoint context;
`/api/otel/{logs,spans,events}?activityKind=&activityId=` exposes
drill-down. Backed by `internal/services/*_activity_attrs_test.go` +
`internal/deps/dep_activity_attrs_test.go`.

## Ring Buffer Guarantees

The ring buffer is process-local and bounded. Defined in
[`internal/observability/ringbuf/ring.go`](../../internal/observability/ringbuf/ring.go).

- Always-on, even when `LIT_LEDGER_OTEL_BUNDLED=false` — the in-app
  dashboard works without an external collector.
- Per-kind rings: spans, logs, metrics, events. Each capped at
  `LIT_LEDGER_OTEL_RING_CAPACITY` records.
- **Restart loses dashboard history.** Acceptable for self-hosted
  single-instance; for cross-restart history use the bundled Grafana
  LGTM stack.
- Capacity clamps to `[ringbuf.MinCapacity, ringbuf.MaxCapacity]` =
  `[100, 100000]`. Smaller silently drops almost every record;
  larger eats memory unpredictably.

## Operator Rules

- Outbound HTTP clients MUST go through
  `observability.NewProviderClient(name)` (or `NewProviderClientWithTimeout`)
  so spans carry a `provider` attribute. Static guard:
  [`scripts/lint-provider-tagged-clients.sh`](../../scripts/lint-provider-tagged-clients.sh).
  Escape hatch: `// observability-lint-allow: <reason>` near the
  construction site.
- Operator log filtering, the dashboard `Copy as text` shape, and the
  PII/secret risks of pasting ring exports are documented in
  [otel-export-formats](./otel-export-formats.md).

## Adding a New Metric for the Dashboard

1. Emit with the OTEL semantic-convention name where one exists; LGTM
   auto-translates dots to underscores (`http.server.request.duration`
   → `http_server_request_duration_seconds_*`).
2. Pick the instrument: `Counter` (monotonic), `UpDownCounter`
   (in-flight gauges), `Histogram` (distributions).
3. Add a panel — see
   [dashboard-composition](./dashboard-composition.md) for the in-app
   and Grafana JSON flows.

## Code References

- [`internal/observability/`](../../internal/observability/) — `Init`, exporters (OTLP + ring), span/log/metric processors.
- [`internal/observability/ringbuf/`](../../internal/observability/ringbuf/) — bounded ring records.
- [`cmd/server/main.go`](../../cmd/server/main.go) — `Init` wiring; the only place holding the `Providers` struct.
- [`internal/services/options.go`](../../internal/services/options.go) — `WithLogger`/`WithBus` cross-service options.
- [`docker/otel/README.md`](../../docker/otel/README.md) — operator view of the bundled LGTM stack.

---

## Related Skills

- [otel-export-formats](./otel-export-formats.md) — operator-pasted
  text format for ring exports, plus PII/secret risk disclosure.
- [realtime-by-default](./realtime-by-default.md) — bus events also
  fan out through OTEL meters; the same `Providers` struct holds
  both.
- [dashboard-composition](./dashboard-composition.md) — how new
  metrics surface in-app and in Grafana.
- [supervisor-volume-hygiene](./supervisor-volume-hygiene.md) — the
  bundled LGTM stack lives next to the supervisor in compose.
- [defensive-programming](./defensive-programming.md) — observability
  failures must NEVER bubble to callers; init logs and continues.
