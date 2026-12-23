---
name: "otel-first-logging-instrumentation"
description: "How to instrument with OTEL: create histograms and spans from the Providers struct in internal/observability/otel.go, semantic-convention naming, activity correlation via services.WithActivity, and the steps to add a new metric for the in-app/Grafana dashboard. Use when adding a counter, histogram, span, or dashboard panel to existing code."
metadata:
  trigger: "Float64Histogram, tracer.Start, semantic conventions, lit-ledger.<subsystem>, WithActivity, activity attributes, new metric, dashboard panel, Counter, UpDownCounter, Histogram"
  category: "feature"
---

# Skill: OTEL-First Logging — Instrumentation

Child of [otel-first-logging](../otel-first-logging/SKILL.md); the logging rule and env
vars live in the parent.

## Metrics + Spans

Both come from the providers in
[`internal/observability/otel.go`](../../../internal/observability/otel.go).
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

## Activity correlation

`services.WithActivity(ctx, kind, id)` (re-exports
`observability.WithActivity`) tags every log/span emitted under that ctx
with `lit_ledger.activity.{kind,id}` via the slog shim in
`internal/observability/activity_slog_handler.go`. Long-running services
surfacing in `ActivityService` MUST tag their entrypoint context;
`/api/otel/{logs,spans,events}?activityKind=&activityId=` exposes
drill-down. Backed by `internal/services/*_activity_attrs_test.go` +
`internal/deps/dep_activity_attrs_test.go`.

## Adding a New Metric for the Dashboard

1. Emit with the OTEL semantic-convention name where one exists; LGTM
   auto-translates dots to underscores (`http.server.request.duration`
   → `http_server_request_duration_seconds_*`).
2. Pick the instrument: `Counter` (monotonic), `UpDownCounter`
   (in-flight gauges), `Histogram` (distributions).
3. Add a panel — see
   [dashboard-composition](../dashboard-composition/SKILL.md) for the in-app
   and Grafana JSON flows.

## Related Skills

- [otel-first-logging](../otel-first-logging/SKILL.md) — parent skill: the logging rule and
  env var defaults.
- [dashboard-composition](../dashboard-composition/SKILL.md) — how new
  metrics surface in-app and in Grafana.
- [realtime-by-default](../realtime-by-default/SKILL.md) — bus events also
  fan out through OTEL meters; the same `Providers` struct holds both.
