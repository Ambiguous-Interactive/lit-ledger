import { getAuthToken, subscribe as subscribeToAuthToken } from "./auth-token";
import { openEventSource } from "./sse-source";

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
  "created" | "updated" | "deleted" | "progress" | "status";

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
  private eventSource: ReturnType<typeof openEventSource> | null = null;
  private unsubscribeAuth: (() => void) | null = null;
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
    this.stop();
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

  private reconcileFilterAfterUnsubscribe(): void {
    if (this.subscribers.size === 0) {
      this.stop();
      return;
    }
    if (
      this.intentionallyClosed ||
      this.computeTopicsKey() === this.currentTopicsKey
    ) {
      return;
    }
    this.closeSource();
    this.openOrReuse();
  }

  private stop(): void {
    this.unsubscribeAuth?.();
    this.unsubscribeAuth = null;
    this.closeSource();
    this.currentTopicsKey = "";
    this.reconnectAttempt = 0;
    this.setStatus("closed");
  }

  private closeSource(): void {
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    this.eventSource?.close();
    this.eventSource = null;
  }

  private openOrReuse(): void {
    this.unsubscribeAuth ??= subscribeToAuthToken((token) => {
      this.closeSource();
      this.reconnectAttempt = 0;
      if (token) {
        this.openOrReuse();
      } else {
        this.setStatus("closed");
      }
    });

    if (!getAuthToken()) return;
    const desiredKey = this.computeTopicsKey();
    if (this.eventSource && this.serverCoversDesired(desiredKey)) return;

    const recovering = this.status === "open" || this.status === "reconnecting";
    this.closeSource();
    this.currentTopicsKey = desiredKey;
    const es = openEventSource(this.buildUrl());
    this.eventSource = es;
    this.setStatus(recovering ? "reconnecting" : "connecting");

    es.onopen = () => {
      if (this.eventSource !== es) return;
      this.reconnectAttempt = 0;
      this.setStatus("open");
    };
    const onMessage = (ev: MessageEvent) => {
      if (this.eventSource === es) this.dispatchRawData(ev.data);
    };
    es.onmessage = onMessage;
    for (const topic of KNOWN_TOPICS) {
      es.addEventListener(topic, onMessage as EventListener);
    }
    es.onerror = () => {
      if (this.eventSource !== es) return;
      this.closeSource();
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

  private buildUrl(): URL {
    const url = new URL("/api/events", window.location.origin);
    const key = this.currentTopicsKey;
    if (key.length > 0) {
      url.searchParams.set("topics", key);
    }
    return url;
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
    this.stop();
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
