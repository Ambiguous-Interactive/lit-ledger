---
name: "otel-first-logging"
description: "All logging, metrics, and spans flow through OTEL providers; no slog.Default() or log.* outside the init file"
metadata:
  trigger: "otel, opentelemetry, slog, log.Printf, log.Fatal, slog.Default, observability, ring-buffer, tracer, meter, OTLP, LIT_LEDGER_OTEL, LIT_LEDGER_LOG_LEVEL"
  category: "feature"
---

# Skill: OTEL-First Logging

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

- [`internal/contracts/log_default_contract_test.go`](../../../internal/contracts/log_default_contract_test.go) —
  AST-bans the call sites across `cmd/...` and `internal/...`.
  Allowlist: this contract test, `internal/observability/otel.go`,
  and the existing Echo log-format contract.
- [`cmd/server/otel_init_contract_test.go`](../../../cmd/server/otel_init_contract_test.go) —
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
[`internal/services/options.go`](../../../internal/services/options.go):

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

## Env Vars

Defaults documented in
[`docker/otel/README.md`](../../../docker/otel/README.md).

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

## Operator Rules

- Outbound HTTP clients MUST go through
  `observability.NewProviderClient(name)` (or `NewProviderClientWithTimeout`)
  so spans carry a `provider` attribute. Static guard:
  [`scripts/lint-provider-tagged-clients.sh`](../../../scripts/lint-provider-tagged-clients.sh).
  Escape hatch: `// observability-lint-allow: <reason>` near the
  construction site.
- Operator log filtering, the dashboard `Copy as text` shape, and the
  PII/secret risks of pasting ring exports are documented in
  [otel-export-formats](../otel-export-formats/SKILL.md).

## Code References

- [`internal/observability/`](../../../internal/observability) — `Init`, exporters (OTLP + ring), span/log/metric processors.
- [`internal/observability/ringbuf/`](../../../internal/observability/ringbuf) — bounded ring records.
- [`cmd/server/main.go`](../../../cmd/server/main.go) — `Init` wiring; the only place holding the `Providers` struct.
- [`internal/services/options.go`](../../../internal/services/options.go) — `WithLogger`/`WithBus` cross-service options.
- [`docker/otel/README.md`](../../../docker/otel/README.md) — operator view of the bundled LGTM stack.

---

## Children

| Child                                                                                | Covers                                                                                               |
| ------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------- |
| [otel-first-logging-reliability](../otel-first-logging-reliability/SKILL.md)         | Runtime/launcher/startup reliability invariants, bundled collector fail-loud, ring buffer guarantees |
| [otel-first-logging-instrumentation](../otel-first-logging-instrumentation/SKILL.md) | Metrics + spans from providers, activity correlation, adding a new dashboard metric                  |

---

## Related Skills

- [otel-export-formats](../otel-export-formats/SKILL.md) — operator-pasted
  text format for ring exports, plus PII/secret risk disclosure.
- [realtime-by-default](../realtime-by-default/SKILL.md) — bus events also
  fan out through OTEL meters; the same `Providers` struct holds
  both.
- [dashboard-composition](../dashboard-composition/SKILL.md) — how new
  metrics surface in-app and in Grafana.
- [supervisor-volume-hygiene](../supervisor-volume-hygiene/SKILL.md) — the
  bundled LGTM stack lives next to the supervisor in compose.
- [defensive-programming](../defensive-programming/SKILL.md) — observability
  failures must NEVER bubble to callers; init logs and continues.
