# Skill: Realtime By Default

<!-- trigger: realtime, sse, eventbus, refetchInterval, useRealtimeInvalidate, KnownTopics, topics-parity, eventbus_emission, invalidate, queryClient, polling | Every UI page subscribes via useRealtimeInvalidate; every mutating service publishes to the eventbus | Feature -->

**Trigger**: Any UI work that displays live data, or any
service-layer change that mutates persistent state.

---

## When to Use

- Adding or modifying a page or component that fetches via TanStack Query
- Adding or modifying any entity-CRUD service (`Create`/`Update`/`Delete`/`Save`)
- Introducing a new domain topic (books, loans, jobs, …)

## When NOT to Use

- Pure read-only views of static config baked into the build
- One-shot derived computations that have no persistent state

---

## Frontend Rule: No `refetchInterval`

Pages and components MUST subscribe to realtime invalidation via
`useRealtimeInvalidate(["topic1", "topic2"])` instead of polling with
`refetchInterval`. The hook lives at
[`web/src/hooks/useRealtimeInvalidate.ts`](../../web/src/hooks/useRealtimeInvalidate.ts);
the singleton lives at
[`web/src/lib/realtime.ts`](../../web/src/lib/realtime.ts).
Authenticated streams use the bearer-session fetch in
[`web/src/lib/sse-source.ts`](../../web/src/lib/sse-source.ts). Exercise
a signed-in browser when changing the transport or session lifecycle. Hold
a successful renewal response and exercise a new tab, a buffered download,
and a write queued before an account switch. Protected requests use the
shared fetch path so they can check their login after the renewal wait.

Enforced by `web/src/__tests__/no-refetch-interval.contract.test.ts`,
which scans `web/src/pages/**/*.tsx` and
`web/src/components/**/*.tsx`. The allowlist is asserted IN THE TEST so
additions show up in diff review:

| Allowlisted file         | Reason                                                                        |
| ------------------------ | ----------------------------------------------------------------------------- |
| `NotificationCenter.tsx` | 30 s reconciliation for missed or dropped unread-count events                 |
| `Library.tsx`            | 2 s active-job belt-and-suspenders during the brief "queued → running" window |

Any new entry requires a comment naming the failure mode it covers.

## Backend Rule: Publish After Repo Write

Every entity-CRUD service that mutates persistent state MUST publish a
corresponding `eventbus.Event` AFTER the repo write succeeds. Order
matters:

1. Validate input.
2. Write to the repo (`tx.Commit()` returns nil).
3. `bus.Publish(eventbus.Event{...})` — no error from publish should
   roll back the write; the bus drops slow subscribers, not callers.

Locked in by `internal/contracts/eventbus_emission_contract_test.go`,
which AST-walks every `*_service.go` and asserts a
`Bus.Publish`/`Emit` call appears in the body of any
`Create`/`Update`/`Delete`/`Save` method. Read-only services live on
an explicit allowlist with rationale.

## Event Envelope (SSE)

```json
{
  "v": 1,
  "topic": "books",
  "action": "created",
  "resource": { "type": "book", "id": 42 },
  "invalidate": [["books"], ["books", 42], ["dashboard", "stats"]],
  "payload": { "title": "Dune" },
  "ts": "2026-04-29T12:34:56.789Z",
  "seq": 8421
}
```

- `v` — envelope version, currently `1`. Bump on breaking changes.
- `topic` — one of `eventbus.KnownTopics` (see below).
- `action` — `created` | `updated` | `deleted` | `progress`.
- `invalidate` — TanStack Query keys; the hook iterates and calls
  `queryClient.invalidateQueries({ queryKey })`.
- `payload` — small inline state, optional. Do NOT use as the source
  of truth — the client refetches.
- `seq` — monotonic per-process and emitted in the SSE `id:` line.
  Clients recover changes missed before or between connections by refetching
  active queries.

## SSE Test Readiness

API/contract stream tests must not sleep to let subscriptions register.
Open the real `httptest.Server` stream, read the initial `: keepalive`
frame emitted after `Subscribe`, then publish. Use `internal/testutil`
SSE helpers. Relevant service subscription relay tests are covered too.
Enforced by
`internal/api/sse_sleep_contract_test.go`.

## Topics

`internal/services/eventbus/topics.go` defines the canonical list:

```text
books                loans               contacts
jobs                 deps                system
notifications        config              schedules
calibre_libraries    ebook_sync          otel
```

The frontend `KNOWN_TOPICS` in
[`web/src/lib/realtime.ts`](../../web/src/lib/realtime.ts) MUST stay
in parity. Enforced by
[`web/src/lib/__tests__/topics-parity.contract.test.ts`](../../web/src/lib/__tests__/topics-parity.contract.test.ts).

## Adding a New Topic (Checklist)

1. Add the `Topic*` const in
   `internal/services/eventbus/topics.go` AND append to `KnownTopics`.
2. Add the matching string literal to `KNOWN_TOPICS` in
   `web/src/lib/realtime.ts`.
3. Re-run the parity test:
   `npx vitest run web/src/lib/__tests__/topics-parity.contract.test.ts`.
4. Ensure at least ONE service publishes on the new topic — the
   `topic_publisher_contract_test.go` fails on a topic that has no
   publisher anywhere in the tree.

## Slow-Subscriber Policy

The bus drops events for slow subscribers (per-subscriber bounded
channel; overflow → drop, log, increment counter). The frontend
must NOT treat the SSE stream as authoritative. Rely on:

- `staleTime` on each `useQuery` for in-window staleness.
- The authenticated app refetches active queries each time the stream opens
  to recover updates missed during the first connection or a handoff.
- `NotificationCenter` reconciles unread counts every 30 seconds.

## Code References

- [`internal/services/eventbus/`](../../internal/services/eventbus/) —
  bus, topics, SSE fanout, publisher contract test.
- [`web/src/lib/realtime.ts`](../../web/src/lib/realtime.ts) —
  singleton `EventSource`, exponential reconnect, `KNOWN_TOPICS`.
- [`web/src/hooks/useRealtimeInvalidate.ts`](../../web/src/hooks/useRealtimeInvalidate.ts) —
  per-page subscribe-and-invalidate hook.
- [`web/src/hooks/useRealtimeStatus.ts`](../../web/src/hooks/useRealtimeStatus.ts) —
  connection-state badge data source.

---

## Related Skills

- [otel-first-logging](./otel-first-logging.md) — bus events also
  fan out through OTEL meters and the ring buffer.
- [dashboard-composition](./dashboard-composition.md) — the
  observability dashboard dogfoods this architecture.
- [route-guards](./route-guards.md) — admin-gated routes still
  subscribe by topic; the guard wraps, not replaces, the hook.
- [supervisor-rpc-contract](./supervisor-rpc-contract.md) — `deps`
  topic events originate from the supervisor health watcher.
