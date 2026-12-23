---
name: "otel-export-formats"
description: "Operator-pasted text format for OTEL ring exports plus PII/secret risk disclosure"
metadata:
  trigger: "otel export, copy-as-text, OTLP export, ring window, pii export, secret scrubbing, /api/otel export, format=txt"
  category: "feature"
---

# Skill: OTEL Export Formats and Risk

**Trigger**: Reviewing or extending the dashboard's Export ▾ flows, the
`/api/otel/{kind}/export` endpoints, or any docs/UX around sharing OTEL
ring data outside the running process.

---

## When to Use

- Adding a new export format or new OTEL ring kind
- Touching `internal/api/otel_export.go` or its `format*Line` helpers
- Updating operator guidance about pasting OTEL text into LLMs / bug
  reports
- Reviewing a PR that widens what the export endpoints serve

## When NOT to Use

- Wiring a new metric/log/span emitter — see
  [otel-first-logging](../otel-first-logging/SKILL.md).
- Dashboard panel composition — see
  [dashboard-composition](../dashboard-composition/SKILL.md).

---

## Operator-Pasted Text Format

The dashboard's Export ▾ dropdowns expose a `Copy as text` action that
serves the ring window via `/api/otel/{kind}/export?format=txt` and
copies the body to the clipboard. The text format is the authoritative
"paste this into Claude" shape:

- Logs: `[<RFC3339Nano>] <SEVERITY> key=val key=val msg="<body>"`
- Events: `[ts] topic=<t> action=<a> resource=<type>/<id> seq=<N>`
- Spans: `[<start> -> <end> (<duration>ms)] <STATUS> name="..." trace=... span=... [error="..."]`
- Metrics: `[ts] <name>=<value> sorted-attr-pairs`

Sorted attribute order is mandatory (diff-based tooling compares
snapshots across runs; non-deterministic order surfaces as spurious
diffs). Whitespace/equals/quote-bearing values are `strconv.Quote`d so
lines round-trip through copy/paste. Locked in by the `format*Line`
helpers in
[`internal/api/otel_export.go`](../../../internal/api/otel_export.go) and
the `*_TXTLineFormat` contract tests.

## Export Risk Disclosure (PII / secrets)

The Export ▾ dropdowns serve the entire matching ring window as a flat
file (CSV / JSON / TXT). Pasting that file into an LLM (or sharing it
in a bug report) widens the blast radius of every sensitive value the
ring captured: Bearer tokens that landed in an Authorization header
attribute, password fragments echoed from a failed login, full
connection strings logged during a startup error.

Operators MUST scrub before sharing:

- Search for the `Bearer` prefix (followed by a space), `password=`, `secret`, `token`,
  `://.*:.*@` (URL-with-credentials), and project-specific API key
  prefixes before pasting.
- Prefer `?level=ERROR` (or `?status=ERROR`) when sharing with an LLM
  — the ERROR slice is small enough to eyeball; INFO/DEBUG is where
  ad-hoc credential leaks hide.
- No auto-redact (`?redact=true` is a deliberate follow-up); scrubbing
  is the operator's responsibility.

## Operator log filter contract

Operator log views MUST take a multi-severity filter (set semantics,
exact match), not a single-substring `level=`. Export endpoints honor
the same set so the downloaded file equals the rendered table by
construction.

---

## Related Skills

- [otel-first-logging](../otel-first-logging/SKILL.md) — the parent skill that
  establishes the OTEL bridge, env vars, and ring buffer guarantees.
- [dashboard-composition](../dashboard-composition/SKILL.md) — how new metrics
  surface in-app and in Grafana.
