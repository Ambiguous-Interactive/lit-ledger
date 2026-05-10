# Skill: Dashboard Composition

<!-- trigger: dashboard, observability, grafana, recharts, panel, PanelShell, prometheus, loki, tempo, /admin/observability, otel dashboards | Add or change observability panels in the in-app dashboard or provisioned Grafana JSON | Feature -->

**Trigger**: Adding or changing observability panels — either in the
in-app `/admin/observability` page or in the provisioned Grafana
JSON dashboards under `docker/otel/dashboards/`.

---

## When to Use

- Surfacing a new metric, log query, or trace span in an admin view
- Splitting an existing panel that has grown unwieldy
- Translating an in-app panel into a Grafana dashboard for cross-restart
  history (or vice versa)

## When NOT to Use

- One-off ad-hoc PromQL via Grafana Explore — that is the right
  surface for transient investigation.
- Per-user dashboards — `/admin/observability` is admin-gated and
  process-wide, not per-tenant.

---

## In-App Dashboard

Lives at
[`web/src/pages/Observability.tsx`](../../web/src/pages/Observability.tsx)
with panel components under
[`web/src/components/observability/`](../../web/src/components/observability/).
The route is admin-gated via the standard guard.

Each panel uses **Recharts** (already a project dependency, React-19
compatible, ~95 kB gzipped). No other chart library is permitted —
see "Charting library boundary" below.

Panel files target ~100-150 lines each. They wrap their content in
`<PanelShell>` (located in the same directory) which provides:

- Skeleton loading state
- Error state with retry affordance
- Empty state with operator-readable explanation
- Title + optional "open in Grafana" deep-link

### Adding an In-App Panel (Checklist)

1. **Pick the data source.** Either a bus topic (subscribed via
   `useRealtimeInvalidate`) or one of the existing
   `/api/otel/{spans,metrics,logs,events}` endpoints. Do NOT add a
   new endpoint unless there is no existing query that fits.
2. **Wire the data hook.** If a new endpoint is needed, add it under
   [`internal/api/otel.go`](../../internal/api/otel.go) and a
   matching client in `web/src/lib/observability-api.ts`.
3. **Write the panel component.** ~100-150 lines, wrap in
   `<PanelShell>`, expose props for `since` / filter when relevant.
4. **Register in the grid** in
   [`web/src/pages/Observability.tsx`](../../web/src/pages/Observability.tsx).
5. **Test it.** Tests use FIXED dimensions
   (`width={400} height={200}`) — JSDOM does not lay out 0×0
   containers, so Recharts renders nothing without explicit sizes.
   Cover loading, error, empty, and populated states.
6. **Drill-down + axis discipline.** Latency / rate / count panels MUST
   support drill-down by primary span attribute (`http.route`, `provider`,
   span name) and MUST NOT hardcode the percentile set — expose a
   configurable selector. Y-axis MUST use an explicit
   `domain={[0, niceScale(max).domainMax]}` and `ticks`; never rely on
   Recharts auto-scale when a single bucket can dominate the range.

### Existing panels (for style reference)

`RequestRatePanel`, `LatencyPanel`, `ErrorsPanel`, `QueueDepthPanel`,
`DependencyHealthPanel`, `EventTailPanel`. The `EventTailPanel`
dogfoods the bus by subscribing to `system,otel,jobs`.

### Export Affordance Invariant

Every panel that renders raw observability rows (logs, events, spans,
metrics) MUST surface an `Export ▾` dropdown via the shared
`<ExportMenu>` primitive
([`web/src/components/observability/ExportMenu.tsx`](../../web/src/components/observability/ExportMenu.tsx))
wired into the `actions` slot of `<PanelShell>`. The menu's three items
are fixed: **Download JSON**, **Download CSV**, **Copy as text** — wiring
to the corresponding `/api/otel/{logs,events,spans,metrics}/export`
endpoint via `web/src/lib/observability-api.ts`.

Why: pasted snapshots into LLM debugging sessions are the canonical
"send me the logs" path for self-hosted operators. Inventing a per-panel
export shape forks the muscle memory and makes the LLM-side prompt
template fragile. New panels skip the menu only when the underlying data
isn't paste-friendly (a sparkline-only summary, an aggregated count). In
that case, the panel's PR description must explain why.

Aggregating panels (e.g. `ErrorsPanel`, which is a level-filtered view
of the logs ring) reuse the corresponding kind's export endpoint with the
same filter the panel already passes to its main query — the export
output matches the rendered table by construction. Pure live-stream
panels (`EventTailPanel`) MUST set the `tooltip` prop to flag that the
export comes from the ring buffer (a snapshot) rather than the
in-component live tail, so users don't expect a one-for-one match.

## Grafana Dashboards

Provisioned JSON lives at `docker/otel/dashboards/*.json`. Datasources
(`prometheus`, `loki`, `tempo`) are upstream-provisioned by
`grafana/otel-lgtm` — refer to them by those exact UIDs.

PromQL uses OTEL semantic-convention metric names with `.` substituted
for `_`. Example label/metric pairs:

| OTEL name                      | Prometheus metric                        | Notable label               |
| ------------------------------ | ---------------------------------------- | --------------------------- |
| `http.server.request.duration` | `http_server_request_duration_seconds_*` | `http_response_status_code` |
| `http.server.active_requests`  | `http_server_active_requests`            | `http_request_method`       |
| `db.client.connections.usage`  | `db_client_connections_usage`            | `state` (idle/used)         |

### Adding a Grafana Panel (Checklist)

1. **Write the panel JSON.** Easiest path: build it in the running
   Grafana UI, then copy the JSON model out via the share/export
   dialog with "Export for sharing externally" disabled (we want our
   real datasource UIDs).
2. **Add it to a dashboard file** under
   `docker/otel/dashboards/`. Existing dashboards:
   `lit-ledger-overview.json`, `lit-ledger-jobs.json`. Pick the
   right home rather than spawning a new file unless the topic is
   genuinely orthogonal.
3. **Reprovision.** `docker compose restart lit-ledger-otel` re-reads
   the provisioning directory; dashboard edits made through the UI
   are NOT persisted across restarts unless they round-trip into the
   JSON file.
4. **Validate.** `python3 -m json.tool docker/otel/dashboards/<file>.json`
   catches malformed JSON before compose chokes.

## Charting Library Boundary

**Recharts only.** Adding a second chart library (Chart.js, ECharts,
visx, …) is a hard "no" without a written rationale that explains why
Recharts cannot do it. The cost is bundle size, two API surfaces to
learn, and divergent styling.

If a panel needs something Recharts cannot draw (Sankey, force-directed
graph, geo), prefer raw SVG before reaching for a second library.

## Activity drill-down

Clicking an activity row in `JobsPanel` navigates to
`/activity/:kind/:id` (`web/src/pages/ActivityDetail.tsx`). The page
renders a header (title/status/progress/ETA from a `/api/activity`
snapshot) and three tabs (Logs / Spans / Events) each fetching
`/api/otel/{logs,spans,events}?activityKind=&activityId=`. Polling at
2s while activity is in-flight; stops on terminal status. This is the
canonical pattern for any future "what is this background job actually
doing right now" UI — extend by adding a new `kind` to `ActivityEntry`
and tagging the producer's ctx with
`services.WithActivity(ctx, kind, id)`.

## Code References

- [`web/src/pages/Observability.tsx`](../../web/src/pages/Observability.tsx) —
  in-app dashboard route.
- [`web/src/components/observability/`](../../web/src/components/observability/) —
  panel components and `<PanelShell>`.
- [`internal/api/otel.go`](../../internal/api/otel.go) —
  `/api/otel/{spans,metrics,logs,events}` ring-buffer read endpoints.
- [`docker/otel/dashboards/`](../../docker/otel/dashboards/) —
  provisioned Grafana JSON.
- [`docker/otel/grafana-provisioning/`](../../docker/otel/grafana-provisioning/) —
  datasource + dashboard provisioning config.
- [`docker/otel/README.md`](../../docker/otel/README.md) — operator
  notes (anonymous viewer posture, port bindings).

---

## Related Skills

- [otel-first-logging](./otel-first-logging.md) — where the metrics
  and spans on the dashboard come from.
- [realtime-by-default](./realtime-by-default.md) — the dashboard
  itself dogfoods the bus by subscribing to `system,otel,jobs`.
- [route-guards](./route-guards.md) — the admin gate wrapping
  `/admin/observability`.
- [web-design-systems](./web-design-systems.md) — Recharts panel
  styling boundaries vs. Tailwind/Radix.
