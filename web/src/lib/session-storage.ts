/**
 * Pure localStorage persistence for the web session token. This module is
 * intentionally framework-agnostic (no React) so the session layer can be
 * unit-tested without rendering.
 *
 * Design decisions (locked):
 *   - Key: `lit-ledger.session`.
 *   - Value: JSON `{ token, loginId?, renewing?, expiresAt?, absoluteExpiresAt? }` — ISO strings
 *     copied off the session payload. We do NOT persist the principal; the
 *     AuthProvider re-fetches it via `getAuthMe` on boot for freshness.
 *   - All storage access is wrapped in try/catch. When localStorage is
 *     unavailable or throws (Safari private mode, disabled storage), we fall
 *     back to a module-level in-memory store so the session still survives
 *     within a single page lifetime.
 *   - Corrupt JSON or a structurally-invalid value is treated as "no
 *     session" (returns null) rather than throwing.
 */

/** localStorage key for the persisted session. Exported so the React layer
 * can listen for cross-tab `storage` events scoped to this key. */
export const SESSION_STORAGE_KEY = "lit-ledger.session";

export interface StoredSession {
  token: string;
  /** The first validated session ID for this browser login, kept across renewals. */
  loginId?: number;
  /** The predecessor cannot be used until renewal's result is known. */
  renewing?: true;
  expiresAt?: string;
  absoluteExpiresAt?: string;
}

/** Serialize storage transitions independently of network renewal. */
export async function withSessionStorageLock<T>(run: () => T): Promise<T> {
  const locks = globalThis.navigator?.locks;
  return locks ? locks.request("lit-ledger.session-storage", run) : run();
}

/** A renewed token can replace its predecessor only within the same login. */
export function sameSessionLogin(a: StoredSession, b: StoredSession): boolean {
  return (
    a.token === b.token || (a.loginId !== undefined && a.loginId === b.loginId)
  );
}

// In-memory fallback used when localStorage is unavailable or throws. This
// keeps the session usable for the lifetime of the page even in private mode.
let memoryFallback: StoredSession | null = null;
let lastStorageWriteFailed = false;
// A failed metadata write can leave this exact bearer readable in other tabs.
let lastSharedToken: string | null = null;

function getStorage(): Storage | null {
  try {
    if (typeof window === "undefined") {
      return null;
    }
    // Touch the property inside the try: some environments throw on access.
    const storage = window.localStorage;
    if (!storage) {
      return null;
    }
    return storage;
  } catch {
    return null;
  }
}

/**
 * Validates a parsed value against the `StoredSession` shape. A non-empty
 * string `token` is the only hard requirement; the optional ISO fields are
 * accepted only when present as strings. Anything else → null.
 */
function parseStoredSession(raw: string | null): StoredSession | null {
  if (!raw) {
    return null;
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return null;
  }
  if (!parsed || typeof parsed !== "object") {
    return null;
  }
  const candidate = parsed as Record<string, unknown>;
  if (typeof candidate.token !== "string" || candidate.token === "") {
    return null;
  }
  const result: StoredSession = { token: candidate.token };
  if (
    typeof candidate.loginId === "number" &&
    Number.isSafeInteger(candidate.loginId) &&
    candidate.loginId > 0
  ) {
    result.loginId = candidate.loginId;
  }
  if (candidate.renewing === true) result.renewing = true;
  if (typeof candidate.expiresAt === "string") {
    result.expiresAt = candidate.expiresAt;
  }
  if (typeof candidate.absoluteExpiresAt === "string") {
    result.absoluteExpiresAt = candidate.absoluteExpiresAt;
  }
  return result;
}

function readSharedSession(storage: Storage): StoredSession | null {
  const session = parseStoredSession(storage.getItem(SESSION_STORAGE_KEY));
  lastSharedToken = session?.token ?? null;
  return session;
}

function writeSharedSession(
  storage: Storage | null,
  session: StoredSession,
): void {
  if (!storage) return;
  storage.setItem(SESSION_STORAGE_KEY, JSON.stringify(session));
  lastSharedToken = session.token;
}

/** Reads the persisted session, or null when none exists / is corrupt. */
export function readStoredSession(): StoredSession | null {
  if (lastStorageWriteFailed) return memoryFallback;
  const storage = getStorage();
  if (!storage) {
    return memoryFallback;
  }
  try {
    return readSharedSession(storage);
  } catch {
    return memoryFallback;
  }
}

/** Reads the current shared value after another tab changes the session. */
export function readSessionAfterStorageEvent(): StoredSession | null {
  lastStorageWriteFailed = false;
  memoryFallback = readStoredSession();
  return memoryFallback;
}

/** Persist a session, or keep it in memory if storage is unavailable. */
export function writeStoredSession(
  session: StoredSession,
  retiredToken?: string,
): boolean {
  const storage = getStorage();
  if (storage && retiredToken !== undefined) {
    try {
      const persisted = readSharedSession(storage);
      if (
        persisted &&
        (!persisted.renewing ||
          !sameSessionLogin(persisted, { ...session, token: retiredToken }))
      ) {
        return false;
      }
    } catch {
      memoryFallback = session;
      lastStorageWriteFailed = true;
      return true;
    }
  }

  memoryFallback = session;
  try {
    writeSharedSession(storage, session);
    lastStorageWriteFailed = !storage;
  } catch {
    lastStorageWriteFailed = true;
    if (storage && retiredToken !== undefined) {
      try {
        const current = readSharedSession(storage);
        if (current?.renewing && current.token === retiredToken) {
          storage.removeItem(SESSION_STORAGE_KEY);
          lastSharedToken = null;
        }
      } catch {
        // If removal fails, the recorded marker still fences the predecessor.
      }
    }
  }
  return true;
}

/** Fence a shared predecessor before starting a renewal that can retire it. */
export function markStoredSessionRenewing(session: StoredSession): boolean {
  let storage = getStorage();
  const canRenewInMemory =
    lastStorageWriteFailed && lastSharedToken !== session.token;
  if (!storage && !canRenewInMemory) return false;
  let persisted: StoredSession | null = null;
  try {
    if (storage) persisted = readSharedSession(storage);
  } catch {
    if (!canRenewInMemory) return false;
    // A login already kept in memory cannot overwrite unreadable storage.
    storage = null;
  }

  const persistedTokenMatches = persisted?.token === session.token;
  if (
    persisted &&
    (persistedTokenMatches
      ? persisted.renewing
      : !persisted.renewing || !sameSessionLogin(persisted, session))
  ) {
    return false;
  }

  const marked: StoredSession = { ...session, renewing: true };
  try {
    writeSharedSession(storage, marked);
    lastStorageWriteFailed = !storage;
  } catch {
    // Other tabs can still see an unmarked predecessor. Leave it valid.
    if (persistedTokenMatches) return false;
    lastStorageWriteFailed = true;
  }
  memoryFallback = marked;
  return true;
}

/** Clear the local session and delete shared storage only if it still matches. */
export function clearStoredSession(expectedToken?: string): void {
  memoryFallback = null;
  const storage = getStorage();
  try {
    const persisted =
      expectedToken !== undefined && storage
        ? readSharedSession(storage)
        : null;
    if (storage && (!persisted || persisted.token === expectedToken)) {
      storage.removeItem(SESSION_STORAGE_KEY);
      lastSharedToken = null;
    }
    lastStorageWriteFailed = !storage;
  } catch {
    lastStorageWriteFailed = true;
  }
}
