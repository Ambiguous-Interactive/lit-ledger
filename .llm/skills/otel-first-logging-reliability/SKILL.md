---
name: "otel-first-logging-reliability"
description: "OTEL wiring reliability invariants: runtime-aware endpoint defaults (no docker-only hostnames on host-native launches), launchers auto-ensure the bundled collector, startup resilience when OTLP is unreachable, bounded SDK error noise, bundled collector startup must fail loud, and ring buffer guarantees (per-kind caps, restart loses history). Use when changing OTEL init, endpoint defaults, launcher OTEL bootstrap, or ring buffer capacity handling."
metadata:
  trigger: "OTEL reliability, runtime-aware endpoint, lit-ledger-otel, preflightOTLPEndpoint, LIT_LEDGER_OTEL_BUNDLED, dev.sh otel, dev-deps-up otel, ring buffer, ringbuf, RING_CAPACITY, startup resilience, error limiter"
  category: "feature"
---

# Skill: OTEL-First Logging — Reliability

Child of [otel-first-logging](../otel-first-logging/SKILL.md); the logging rule, logger
wiring, and env vars live in the parent.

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

## Ring Buffer Guarantees

The ring buffer is process-local and bounded. Defined in
[`internal/observability/ringbuf/ring.go`](../../../internal/observability/ringbuf/ring.go).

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

## Related Skills

- [otel-first-logging](../otel-first-logging/SKILL.md) — parent skill: the logging rule,
  logger wiring, and env var defaults.
- [supervisor-volume-hygiene](../supervisor-volume-hygiene/SKILL.md) — the
  bundled LGTM stack lives next to the supervisor in compose.
- [defensive-programming](../defensive-programming/SKILL.md) — observability
  failures must NEVER bubble to callers; init logs and continues.
