---
name: "dashboard-in-app-panels"
description: "Build and maintain Recharts panels for the in-app /admin/observability dashboard — PanelShell wrapper, adding-panel checklist, fixed test dimensions, ExportMenu invariant, and activity drill-down"
metadata:
  trigger: "Observability.tsx, PanelShell, Recharts panel, ExportMenu, useRealtimeInvalidate, EventTailPanel, RequestRatePanel, LatencyPanel, ErrorsPanel, QueueDepthPanel, DependencyHealthPanel, activity drill-down, ActivityDetail"
  category: "feature"
---

# Skill: Dashboard In-App Panels

Parent skill: [dashboard-composition](SKILL.md)

**Trigger**: Adding or changing a panel in the in-app
`/admin/observability` dashboard or its drill-down pages.

---

## In-App Dashboard

Lives at
[`web/src/pages/Observability.tsx`](../../../web/src/pages/Observability.tsx)
with panel components under
[`web/src/components/observability/`](../../../web/src/components/observability).
The route is admin-gated via the standard guard.

Each panel uses **Recharts** (already a project dependency, React-19
compatible, ~95 kB gzipped). No other chart library is permitted —
see the parent skill's "Charting library boundary".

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
   [`internal/api/otel.go`](../../../internal/api/otel.go) and a
   matching client in `web/src/lib/observability-api.ts`.
3. **Write the panel component.** ~100-150 lines, wrap in
   `<PanelShell>`, expose props for `since` / filter when relevant.
4. **Register in the grid** in
   [`web/src/pages/Observability.tsx`](../../../web/src/pages/Observability.tsx).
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
([`web/src/components/observability/ExportMenu.tsx`](../../../web/src/components/observability/ExportMenu.tsx))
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

- [`web/src/pages/Observability.tsx`](../../../web/src/pages/Observability.tsx) —
  in-app dashboard route.
- [`web/src/components/observability/`](../../../web/src/components/observability) —
  panel components, `<PanelShell>`, and `<ExportMenu>`.
- [`internal/api/otel.go`](../../../internal/api/otel.go) —
  `/api/otel/{spans,metrics,logs,events}` ring-buffer read endpoints.
