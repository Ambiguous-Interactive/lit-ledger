/**
 * Pure localStorage persistence for the web session token. This module is
 * intentionally framework-agnostic (no React) so the session layer can be
 * unit-tested without rendering.
 *
 * Design decisions (locked):
 *   - Key: `lit-ledger.session`.
 *   - Value: JSON `{ token, expiresAt?, absoluteExpiresAt? }` — ISO strings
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
  expiresAt?: string;
  absoluteExpiresAt?: string;
}

// In-memory fallback used when localStorage is unavailable or throws. This
// keeps the session usable for the lifetime of the page even in private mode.
let memoryFallback: StoredSession | null = null;
let lastStorageWriteFailed = false;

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
  if (typeof candidate.expiresAt === "string") {
    result.expiresAt = candidate.expiresAt;
  }
  if (typeof candidate.absoluteExpiresAt === "string") {
    result.absoluteExpiresAt = candidate.absoluteExpiresAt;
  }
  return result;
}

/** Reads the persisted session, or null when none exists / is corrupt. */
export function readStoredSession(): StoredSession | null {
  if (lastStorageWriteFailed) return memoryFallback;
  const storage = getStorage();
  if (!storage) {
    return memoryFallback;
  }
  try {
    return parseStoredSession(storage.getItem(SESSION_STORAGE_KEY));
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

/** Persists the session. Falls back to the in-memory store on failure. */
export function writeStoredSession(session: StoredSession): void {
  memoryFallback = session;
  const storage = getStorage();
  try {
    storage?.setItem(SESSION_STORAGE_KEY, JSON.stringify(session));
    lastStorageWriteFailed = !storage;
  } catch {
    lastStorageWriteFailed = true;
  }
}

/** Clears the persisted session from both storage and the fallback. */
export function clearStoredSession(): void {
  memoryFallback = null;
  const storage = getStorage();
  try {
    storage?.removeItem(SESSION_STORAGE_KEY);
    lastStorageWriteFailed = !storage;
  } catch {
    lastStorageWriteFailed = true;
  }
}
