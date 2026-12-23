---
name: "dashboard-composition"
description: "Add or change observability panels in the in-app dashboard or provisioned Grafana JSON"
metadata:
  trigger: "dashboard, observability, grafana, recharts, panel, PanelShell, prometheus, loki, tempo, /admin/observability, otel dashboards"
  category: "feature"
---

# Skill: Dashboard Composition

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

## Children

| Child                                                          | Covers                                                                                                          |
| -------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| [dashboard-in-app-panels](../dashboard-in-app-panels/SKILL.md) | Recharts panels in `/admin/observability`: PanelShell, adding-panel checklist, export menu, activity drill-down |
| [dashboard-grafana-json](../dashboard-grafana-json/SKILL.md)   | Provisioned Grafana JSON under `docker/otel/dashboards/`: OTEL→PromQL metric names, add-panel checklist         |

---

## Charting Library Boundary

**Recharts only.** Adding a second chart library (Chart.js, ECharts,
visx, …) is a hard "no" without a written rationale that explains why
Recharts cannot do it. The cost is bundle size, two API surfaces to
learn, and divergent styling.

If a panel needs something Recharts cannot draw (Sankey, force-directed
graph, geo), prefer raw SVG before reaching for a second library.

---

## Related Skills

- [otel-first-logging](../otel-first-logging/SKILL.md) — where the metrics
  and spans on the dashboard come from.
- [realtime-by-default](../realtime-by-default/SKILL.md) — the dashboard
  itself dogfoods the bus by subscribing to `system,otel,jobs`.
- [route-guards](../route-guards/SKILL.md) — the admin gate wrapping
  `/admin/observability`.
- [web-design-systems](../web-design-systems/SKILL.md) — Recharts panel
  styling boundaries vs. Tailwind/Radix.
