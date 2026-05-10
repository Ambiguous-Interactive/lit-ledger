/**
 * Singleton EventSource manager for the realtime invalidation bus.
 *
 * Architecture (see plan: Universal Realtime UI):
 *   - One process-wide `EventSource` open at `/api/events`.
 *   - All UI components subscribe via the manager; the manager merges every
 *     subscriber's topic filter into a single `?topics=` query param. When the
 *     merged set changes the underlying EventSource is dropped and re-opened
 *     so the server-side filter is correct in BOTH directions: widening
 *     (someone subscribed to a new topic) AND narrowing (the last subscriber
 *     for a topic left, so the server should stop sending it).
 *   - On disconnect we reconnect with exponential backoff capped at 30 s plus
 *     ±20% random jitter so a reconnecting cohort doesn't form a thundering
 *     herd. A successful `open` resets the delay to 1 s.
 *   - Subscribers receive only events whose `topic` is in their filter (or
 *     every event when their filter is empty).
 *
 * SSE event-listening strategy:
 *   `EventSource` does not support a wildcard listener — `onmessage` only
 *   receives events with no explicit `event:` field, and `addEventListener`
 *   needs a concrete name. We therefore enumerate every known topic from
 *   `KNOWN_TOPICS` and `addEventListener(topic, ...)` for each, plus
 *   `onmessage` for the (rare) default-event case where the server omits the
 *   `event:` field. Adding a new server-side topic requires extending
 *   `RealtimeTopic` + `KNOWN_TOPICS`; a contract test in
 *   `__tests__/topics-parity.contract.test.ts` enforces parity with the Go
 *   constants in `internal/services/eventbus/topics.go`.
 *
 * HMR safety:
 *   Vite re-evaluates this module on every dev save. Without explicit care
 *   each save would construct a fresh `RealtimeManager` and a fresh
 *   `EventSource`, leaking the previous one. We mitigate two ways:
 *     1. The singleton is hung off `globalThis` so a reload reuses the
 *        already-open instance.
 *     2. `import.meta.hot.dispose` calls `disconnect()` on the outgoing
 *        instance before the next module evaluation runs.
 */

/** Topic names emitted by the server-side eventbus.
 *
 * Keep this list in sync with the Go constants in
 * `internal/services/eventbus/topics.go`. Adding a new topic on the server
 * without extending this union means clients silently miss those events. The
 * contract test `topics-parity.contract.test.ts` enforces this at CI time.
 */
export type RealtimeTopic =
  | "books"
  | "loans"
  | "contacts"
  | "jobs"
  | "deps"
  | "system"
  | "notifications"
  | "config"
  | "schedules"
  | "calibre_libraries"
  | "ebook_sync"
  | "otel";

/** Concrete enumeration used to wire `addEventListener` per known topic. */
export const KNOWN_TOPICS: readonly RealtimeTopic[] = [
  "books",
  "loans",
  "contacts",
  "jobs",
  "deps",
  "system",
  "notifications",
  "config",
  "schedules",
  "calibre_libraries",
  "ebook_sync",
  "otel",
] as const;

export type RealtimeAction =
  | "created"
  | "updated"
  | "deleted"
  | "progress"
  | "status";

export interface RealtimeEvent {
  v: number;
  topic: RealtimeTopic;
  action: RealtimeAction;
  resource?: { type: string; id: string };
  invalidate?: ReadonlyArray<ReadonlyArray<string>>;
  payload?: unknown;
  ts: string;
  seq: number;
}

export type RealtimeStatus = "connecting" | "open" | "closed" | "reconnecting";

type EventHandler = (event: RealtimeEvent) => void;
type StatusHandler = (status: RealtimeStatus) => void;

interface Subscriber {
  topics: ReadonlySet<RealtimeTopic>;
  /** `true` means "every topic" (subscriber passed `[]`). */
  all: boolean;
  handler: EventHandler;
}

const BACKOFF_SCHEDULE_MS = [1000, 2000, 4000, 8000, 16000, 30000] as const;
const MAX_BACKOFF_MS = 30000;
/** ±20% jitter on each backoff delay to break up reconnect cohorts. */
const BACKOFF_JITTER_RATIO = 0.2;

/** Wide-typed setTimeout return so the same code compiles in node + browser. */
type TimerHandle = ReturnType<typeof setTimeout>;

/**
 * Singleton manager. Exported as a default instance — modules import the
 * instance directly and never construct their own. Vite HMR reuses the
 * module, so `connect()` must be idempotent against a hot-reloaded singleton.
 */
class RealtimeManager {
  private eventSource: EventSource | null = null;
  private status: RealtimeStatus = "closed";
  private subscribers = new Set<Subscriber>();
  private statusHandlers = new Set<StatusHandler>();
  private reconnectAttempt = 0;
  private reconnectTimer: TimerHandle | null = null;
  /** Topic set the current EventSource was opened with. Re-open if drifted. */
  private currentTopicsKey = "";
  /** Set when `disconnect()` was called explicitly; suppresses auto-reconnect. */
  private intentionallyClosed = false;

  /**
   * Open the EventSource if it is not already open. Idempotent. Any pending
   * backoff timer is short-circuited and the attempt counter reset, because
   * an explicit user-driven open should not inherit the failure history of
   * the previous attempt — otherwise a long backoff window can leave the bus
   * in `reconnecting` long after the user has navigated to a new page.
   */
  connect(): void {
    if (typeof window === "undefined") return;
    this.intentionallyClosed = false;
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
      this.reconnectAttempt = 0;
    }
    this.openOrReuse();
  }

  /** Close the EventSource and cancel any pending reconnect. */
  disconnect(): void {
    this.intentionallyClosed = true;
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    if (this.eventSource) {
      this.eventSource.close();
      this.eventSource = null;
    }
    this.currentTopicsKey = "";
    this.reconnectAttempt = 0;
    this.setStatus("closed");
  }

  /**
   * Subscribe to events. Pass `[]` to receive every topic (used by the
   * dashboard). The returned function tears the subscription down. When the
   * last subscriber for some set of topics leaves, the manager re-opens the
   * EventSource with the narrower filter (or closes it entirely when no
   * subscribers remain) so the server stops streaming work nobody asked for.
   */
  subscribe(topics: RealtimeTopic[], handler: EventHandler): () => void {
    const sub: Subscriber = {
      topics: new Set(topics),
      all: topics.length === 0,
      handler,
    };
    this.subscribers.add(sub);
    // Lazy-connect on first subscriber so importing the module is side-effect
    // free under SSR and tests that never call connect() explicitly.
    if (typeof window !== "undefined" && !this.intentionallyClosed) {
      this.openOrReuse();
    }
    return () => {
      this.subscribers.delete(sub);
      this.reconcileFilterAfterUnsubscribe();
    };
  }

  getStatus(): RealtimeStatus {
    return this.status;
  }

  onStatusChange(handler: StatusHandler): () => void {
    this.statusHandlers.add(handler);
    // Push the current value synchronously so a freshly-mounted badge can
    // render the right colour without waiting for the next transition.
    handler(this.status);
    return () => {
      this.statusHandlers.delete(handler);
    };
  }

  // --------------------------------------------------------------------- //
  // Internal: connection lifecycle
  // --------------------------------------------------------------------- //

  /**
   * After a subscriber leaves, decide whether the live server filter should
   * narrow. Three cases:
   *   1. No subscribers remain → close the EventSource and reset state. The
   *      next `subscribe()` will re-open with whatever filter it needs.
   *   2. Some subscribers remain and the merged desired filter is strictly
   *      narrower than what the server is currently sending → re-open with
   *      the narrower filter so we stop receiving events nobody wants.
   *   3. The merged desired filter is the same as (or wider than) what the
   *      server already sends → no-op; reuse the existing connection.
   */
  private reconcileFilterAfterUnsubscribe(): void {
    if (this.subscribers.size === 0) {
      if (this.reconnectTimer !== null) {
        clearTimeout(this.reconnectTimer);
        this.reconnectTimer = null;
      }
      if (this.eventSource) {
        this.eventSource.close();
        this.eventSource = null;
      }
      this.currentTopicsKey = "";
      this.reconnectAttempt = 0;
      this.setStatus("closed");
      return;
    }
    const desiredKey = this.computeTopicsKey();
    if (desiredKey === this.currentTopicsKey) return;
    // The current key is "" only when the server is streaming all topics. If
    // the desired key is non-empty, that's a strict narrowing — re-open.
    // Otherwise compare set membership: if every current topic is still
    // desired, no narrowing happened and we keep the connection.
    if (this.currentTopicsKey === "" && desiredKey === "") return;
    if (this.currentTopicsKey !== "" && desiredKey !== "") {
      const desired = new Set(desiredKey.split(","));
      const current = this.currentTopicsKey.split(",");
      const narrowed = current.some((t) => !desired.has(t));
      if (!narrowed) return;
    }
    // Re-open with the narrower filter. We can't go through `openOrReuse`'s
    // "server already covers desired" early return — the current filter is a
    // *superset* of desired, which would otherwise be considered a valid
    // reuse. Force the close so the new connection carries the narrower
    // `?topics=` query.
    if (this.eventSource) {
      this.eventSource.close();
      this.eventSource = null;
    }
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    this.openOrReuse();
  }

  private openOrReuse(): void {
    if (typeof window === "undefined") return;
    const desiredKey = this.computeTopicsKey();
    if (
      this.eventSource &&
      this.serverCoversDesired(desiredKey) &&
      this.serverIsNotWiderThan(desiredKey)
    ) {
      // The server filter exactly matches what subscribers want. Reuse.
      return;
    }
    if (this.eventSource && this.serverCoversDesired(desiredKey)) {
      // Server is sending a superset and we have not been asked to narrow
      // (e.g. a brand-new subscriber whose topics are a subset of the live
      // filter). Reuse without churn.
      return;
    }
    if (this.eventSource) {
      this.eventSource.close();
      this.eventSource = null;
    }
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    this.currentTopicsKey = desiredKey;
    const url = this.buildUrl();
    this.setStatus(this.reconnectAttempt > 0 ? "reconnecting" : "connecting");
    // `withCredentials: true` ensures cookies are forwarded for cross-origin
    // deployments. The current production build serves the API and the SPA
    // from the same origin so cookies would be sent regardless, but the flag
    // is forward-compat for split-origin deployments and costs nothing on
    // same-origin.
    const es = new EventSource(url, { withCredentials: true });
    this.eventSource = es;

    es.onopen = () => {
      // Only the *current* EventSource gets to clear backoff. A stale handler
      // from an instance we already replaced must not leak success state into
      // the new connection.
      if (this.eventSource !== es) return;
      this.reconnectAttempt = 0;
      this.setStatus("open");
    };

    es.onmessage = (ev: MessageEvent) => {
      // Default-event case (no `event:` field). Comment lines like
      // `: keepalive` never reach here — the SSE parser drops them before
      // dispatch — so we don't need to filter them out explicitly. We still
      // guard against an empty `data` defensively.
      if (this.eventSource !== es) return;
      this.dispatchRawData(ev.data);
    };

    for (const topic of KNOWN_TOPICS) {
      es.addEventListener(topic, (ev: Event) => {
        if (this.eventSource !== es) return;
        const messageEvent = ev as MessageEvent;
        this.dispatchRawData(messageEvent.data);
      });
    }

    es.onerror = () => {
      // EventSource auto-retries internally only if the server cleanly closes
      // the connection. We force our own backoff loop so a hard network drop
      // also reconnects, and so we get visibility into the retrying state.
      if (this.intentionallyClosed) return;
      // Guard against double-fire: a stale es whose owner has already been
      // replaced must not also schedule a reconnect.
      if (this.eventSource !== es) return;
      es.close();
      this.eventSource = null;
      this.scheduleReconnect();
    };
  }

  private dispatchRawData(raw: unknown): void {
    if (typeof raw !== "string" || raw.length === 0) return;
    let parsed: unknown;
    try {
      parsed = JSON.parse(raw);
    } catch {
      // Server invariably emits JSON; silently drop non-JSON frames so a
      // stray keepalive payload (should never happen, but be defensive)
      // doesn't crash subscribers.
      return;
    }
    if (!isRealtimeEvent(parsed)) return;
    const event = parsed;
    for (const sub of this.subscribers) {
      if (sub.all || sub.topics.has(event.topic)) {
        try {
          sub.handler(event);
        } catch (err) {
          // One bad subscriber must not stop the rest of the fan-out. We log
          // via console.error rather than throwing so test failures still
          // surface but production keeps the bus alive.
          console.error("realtime subscriber threw", err);
        }
      }
    }
  }

  private scheduleReconnect(): void {
    if (this.intentionallyClosed) return;
    const delay = backoffFor(this.reconnectAttempt);
    this.reconnectAttempt += 1;
    this.setStatus("reconnecting");
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      this.openOrReuse();
    }, delay);
  }

  private setStatus(status: RealtimeStatus): void {
    if (this.status === status) return;
    this.status = status;
    for (const handler of this.statusHandlers) {
      try {
        handler(status);
      } catch {
        // Ignore — status listeners should not throw, and if they do we
        // don't want to break the connection state machine.
      }
    }
  }

  /**
   * Returns true when the live server filter (`currentTopicsKey`) covers
   * every topic in `desiredKey`. An empty `currentTopicsKey` means "all
   * topics", which trivially covers any narrower set. A non-empty current
   * key covers `desiredKey` only when `desiredKey` is empty (server already
   * sending everything we'd ever want — never the case if a current key
   * exists) or every desired topic is a member of the current set.
   */
  private serverCoversDesired(desiredKey: string): boolean {
    if (this.currentTopicsKey === "") return true;
    if (desiredKey === "") return false;
    const have = new Set(this.currentTopicsKey.split(","));
    for (const t of desiredKey.split(",")) {
      if (!have.has(t)) return false;
    }
    return true;
  }

  /**
   * Returns true when the live server filter is no wider than `desiredKey`.
   * Used together with `serverCoversDesired` to detect "exact match"; if the
   * server is wider we may want to narrow it on unsubscribe.
   */
  private serverIsNotWiderThan(desiredKey: string): boolean {
    if (this.currentTopicsKey === "") return desiredKey === "";
    if (desiredKey === "") return false;
    const desired = new Set(desiredKey.split(","));
    for (const t of this.currentTopicsKey.split(",")) {
      if (!desired.has(t)) return false;
    }
    return true;
  }

  private computeTopicsKey(): string {
    // Empty string means "no filter / all topics". A single subscriber that
    // wants everything dominates the merged filter; otherwise we union all
    // requested topics in stable order so an unchanged set produces the
    // same key (and therefore doesn't churn the EventSource).
    let any = false;
    const merged = new Set<RealtimeTopic>();
    for (const sub of this.subscribers) {
      if (sub.all) {
        any = true;
        break;
      }
      for (const t of sub.topics) {
        merged.add(t);
      }
    }
    if (any) return "";
    if (merged.size === 0) return "";
    return [...merged].sort().join(",");
  }

  private buildUrl(): string {
    const url = new URL("/api/events", window.location.origin);
    const key = this.currentTopicsKey;
    if (key.length > 0) {
      url.searchParams.set("topics", key);
    }
    return url.toString();
  }

  // --------------------------------------------------------------------- //
  // Test-only helpers
  // --------------------------------------------------------------------- //

  /** Test seam: read the URL the manager would use right now. */
  __getCurrentUrl(): string | null {
    return this.eventSource?.url ?? null;
  }

  /** Test seam: read the merged topic key used by the URL. */
  __getCurrentTopicsKey(): string {
    return this.currentTopicsKey;
  }

  /** Test seam: read the current backoff attempt counter. */
  __getReconnectAttempt(): number {
    return this.reconnectAttempt;
  }

  /** Test seam: count active subscribers. */
  __getSubscriberCount(): number {
    return this.subscribers.size;
  }

  /** Test seam: report whether a live EventSource exists right now. */
  __hasEventSource(): boolean {
    return this.eventSource !== null;
  }

  /** Test seam: force a full reset (used by `beforeEach`). */
  __resetForTests(): void {
    this.subscribers.clear();
    this.statusHandlers.clear();
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    if (this.eventSource) {
      this.eventSource.close();
      this.eventSource = null;
    }
    this.reconnectAttempt = 0;
    this.currentTopicsKey = "";
    this.intentionallyClosed = false;
    this.status = "closed";
  }
}

/**
 * Compute the backoff delay for attempt `n` (0-indexed) with ±20% jitter.
 *
 * The base schedule doubles from 1 s and caps at 30 s. Each delay is
 * perturbed by a uniform random factor in `[1 - 0.2, 1 + 0.2]` so a fleet
 * of clients reconnecting at the same moment doesn't form a thundering
 * herd that hammers the server in lockstep.
 */
export function backoffFor(attempt: number): number {
  const base =
    attempt < BACKOFF_SCHEDULE_MS.length
      ? BACKOFF_SCHEDULE_MS[attempt]
      : MAX_BACKOFF_MS;
  // Jitter in `[-jitterMax, +jitterMax]` derived from a `[0, 1)` random.
  const jitter = (Math.random() - 0.5) * 2 * BACKOFF_JITTER_RATIO * base;
  return base + jitter;
}

function isRealtimeEvent(value: unknown): value is RealtimeEvent {
  if (typeof value !== "object" || value === null) return false;
  const v = value as Record<string, unknown>;
  return (
    typeof v.v === "number" &&
    typeof v.topic === "string" &&
    typeof v.action === "string" &&
    typeof v.ts === "string" &&
    typeof v.seq === "number"
  );
}

// --------------------------------------------------------------------- //
// HMR-safe singleton
// --------------------------------------------------------------------- //

/** Symbol-keyed slot on `globalThis` so HMR reuses the live manager rather
 *  than constructing a fresh one (and leaking the old EventSource) on every
 *  dev save. The browser/Node global is used because `import.meta` state is
 *  per-module-instance and doesn't survive re-evaluation.
 */
const HMR_GLOBAL_KEY = "__litLedgerRealtimeManager__" as const;

interface ManagerGlobal {
  [HMR_GLOBAL_KEY]?: RealtimeManager;
}

const globalSlot = globalThis as unknown as ManagerGlobal;

const managerInstance: RealtimeManager =
  globalSlot[HMR_GLOBAL_KEY] ?? new RealtimeManager();
globalSlot[HMR_GLOBAL_KEY] = managerInstance;

/** Singleton instance — import this, do not construct your own. */
export const realtimeManager: RealtimeManager = managerInstance;
export default realtimeManager;

/** Exported for tests that need to assert on class shape (e.g. instanceof). */
export type { RealtimeManager };

// Vite HMR: dispose the live EventSource before the next module evaluation
// runs. Without this, every dev save would leak one EventSource (and the
// associated reconnect timer if any). The new evaluation will pick the same
// instance back up via `globalSlot`, so this is belt-and-suspenders defence.
if (import.meta.hot) {
  import.meta.hot.dispose(() => {
    managerInstance.disconnect();
  });
}
