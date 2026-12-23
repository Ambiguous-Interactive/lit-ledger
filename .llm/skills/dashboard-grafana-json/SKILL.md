---
name: "dashboard-grafana-json"
description: "Edit and reprovision the Grafana JSON dashboards under docker/otel/dashboards — OTEL semantic-convention to Prometheus metric name mapping, add-panel checklist, and datasource UIDs"
metadata:
  trigger: "grafana dashboard json, docker/otel/dashboards, prometheus metric names, http_server_request_duration, loki, tempo, provisioning, otel-lgtm, docker compose restart"
  category: "feature"
---

# Skill: Dashboard Grafana JSON

Parent skill: [dashboard-composition](SKILL.md)

**Trigger**: Adding or editing a panel in the provisioned Grafana JSON
dashboards under `docker/otel/dashboards/`.

---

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

## Code References

- [`docker/otel/dashboards/`](../../../docker/otel/dashboards) —
  provisioned Grafana JSON.
- [`docker/otel/grafana-provisioning/`](../../../docker/otel/grafana-provisioning) —
  datasource + dashboard provisioning config.
- [`docker/otel/README.md`](../../../docker/otel/README.md) — operator
  notes (anonymous viewer posture, port bindings).
