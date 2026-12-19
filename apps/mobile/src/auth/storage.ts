import * as SecureStore from "expo-secure-store";

export interface StoredMobileSession {
  baseUrl: string;
  token: string;
  expiresAt?: string;
  absoluteExpiresAt?: string;
}

export interface PendingOidcHandoff {
  baseUrl: string;
  nativeHandoffVerifier: string;
}

const SESSION_KEY = "lit-ledger.mobile.session.v1";
const SESSION_BASE_URL_KEY = "lit-ledger.mobile.session.baseUrl";
const SESSION_TOKEN_KEY = "lit-ledger.mobile.session.token";
const SESSION_EXPIRES_AT_KEY = "lit-ledger.mobile.session.expiresAt";
const SESSION_ABSOLUTE_EXPIRES_AT_KEY =
  "lit-ledger.mobile.session.absoluteExpiresAt";
const PENDING_OIDC_SERVER_KEY_PREFIX = "lit-ledger.mobile.oidc.server.";
const REMEMBERED_SERVERS_KEY = "lit-ledger.mobile.servers.v1";
const REMEMBERED_SERVER_LIMIT = 3;

export async function readStoredSession(): Promise<StoredMobileSession | null> {
  const serializedSession = await SecureStore.getItemAsync(SESSION_KEY);
  const session = parseStoredSession(serializedSession);
  if (session) {
    return session;
  }

  const [baseUrl, token, expiresAt, absoluteExpiresAt] = await Promise.all([
    SecureStore.getItemAsync(SESSION_BASE_URL_KEY),
    SecureStore.getItemAsync(SESSION_TOKEN_KEY),
    SecureStore.getItemAsync(SESSION_EXPIRES_AT_KEY),
    SecureStore.getItemAsync(SESSION_ABSOLUTE_EXPIRES_AT_KEY),
  ]);

  if (!baseUrl || !token) {
    return null;
  }
  return {
    baseUrl,
    token,
    ...(expiresAt ? { expiresAt } : {}),
    ...(absoluteExpiresAt ? { absoluteExpiresAt } : {}),
  };
}

export async function writeStoredSession(
  session: StoredMobileSession,
): Promise<void> {
  await Promise.all([
    SecureStore.setItemAsync(SESSION_KEY, JSON.stringify(session)),
    SecureStore.deleteItemAsync(SESSION_BASE_URL_KEY),
    SecureStore.deleteItemAsync(SESSION_TOKEN_KEY),
    SecureStore.deleteItemAsync(SESSION_EXPIRES_AT_KEY),
    SecureStore.deleteItemAsync(SESSION_ABSOLUTE_EXPIRES_AT_KEY),
  ]);
  // The remembered-server list is a convenience, never an authority: its
  // write must not reject a session write that already persisted.
  await rememberServer(session.baseUrl).catch(() => {});
}

export async function clearStoredSession(): Promise<void> {
  await Promise.all([
    SecureStore.deleteItemAsync(SESSION_KEY),
    SecureStore.deleteItemAsync(SESSION_BASE_URL_KEY),
    SecureStore.deleteItemAsync(SESSION_TOKEN_KEY),
    SecureStore.deleteItemAsync(SESSION_EXPIRES_AT_KEY),
    SecureStore.deleteItemAsync(SESSION_ABSOLUTE_EXPIRES_AT_KEY),
  ]);
}

function parseRememberedServers(serialized: string | null): string[] {
  if (!serialized) {
    return [];
  }
  try {
    const parsed: unknown = JSON.parse(serialized);
    if (!Array.isArray(parsed)) {
      return [];
    }
    return parsed
      .filter((entry): entry is string => typeof entry === "string")
      .map((entry) => entry.trim())
      .filter((entry) => entry.length > 0)
      .slice(0, REMEMBERED_SERVER_LIMIT);
  } catch {
    return [];
  }
}

/** The servers this device has signed in to, most recent first. */
export async function readRememberedServers(): Promise<string[]> {
  return parseRememberedServers(
    await SecureStore.getItemAsync(REMEMBERED_SERVERS_KEY),
  );
}

/**
 * Records a signed-in server for the sign-in screen's saved-server list.
 * Server URLs are not secrets, so the list lives in its own record; only
 * sign-in writes join it, and a server the user signs in to again moves
 * back to the front.
 */
async function rememberServer(baseUrl: string): Promise<void> {
  const remembered = await readRememberedServers();
  const next = [
    baseUrl,
    ...remembered.filter((entry) => entry !== baseUrl),
  ].slice(0, REMEMBERED_SERVER_LIMIT);
  await SecureStore.setItemAsync(REMEMBERED_SERVERS_KEY, JSON.stringify(next));
}

/**
 * Forgets one saved server ("Remove saved server"). Sign out keeps the
 * record so the user can switch back; removal is the explicit drop.
 */
export async function forgetRememberedServer(baseUrl: string): Promise<void> {
  const remembered = await readRememberedServers();
  if (!remembered.includes(baseUrl)) {
    return;
  }
  await SecureStore.setItemAsync(
    REMEMBERED_SERVERS_KEY,
    JSON.stringify(remembered.filter((entry) => entry !== baseUrl)),
  );
}

export async function writePendingOidcServer(
  state: string,
  handoff: PendingOidcHandoff,
): Promise<void> {
  await SecureStore.setItemAsync(
    pendingOidcServerKey(state),
    JSON.stringify(handoff),
  );
}

export async function readPendingOidcServer(
  state: string,
): Promise<PendingOidcHandoff | null> {
  const serialized = await SecureStore.getItemAsync(
    pendingOidcServerKey(state),
  );
  if (!serialized) {
    return null;
  }
  const parsed = parsePendingOidcHandoff(serialized);
  if (parsed) {
    return parsed;
  }
  return {
    baseUrl: serialized,
    nativeHandoffVerifier: "",
  };
}

export async function clearPendingOidcServer(state: string): Promise<void> {
  await SecureStore.deleteItemAsync(pendingOidcServerKey(state));
}

function parseStoredSession(value: string | null): StoredMobileSession | null {
  if (!value) {
    return null;
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(value);
  } catch {
    return null;
  }
  if (!isRecord(parsed)) {
    return null;
  }
  const { baseUrl, token, expiresAt, absoluteExpiresAt } = parsed;
  if (typeof baseUrl !== "string" || typeof token !== "string") {
    return null;
  }
  return {
    baseUrl,
    token,
    ...(typeof expiresAt === "string" ? { expiresAt } : {}),
    ...(typeof absoluteExpiresAt === "string" ? { absoluteExpiresAt } : {}),
  };
}

function parsePendingOidcHandoff(value: string): PendingOidcHandoff | null {
  let parsed: unknown;
  try {
    parsed = JSON.parse(value);
  } catch {
    return null;
  }
  if (!isRecord(parsed)) {
    return null;
  }
  const { baseUrl, nativeHandoffVerifier } = parsed;
  if (
    typeof baseUrl !== "string" ||
    typeof nativeHandoffVerifier !== "string"
  ) {
    return null;
  }
  return { baseUrl, nativeHandoffVerifier };
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function pendingOidcServerKey(state: string): string {
  return `${PENDING_OIDC_SERVER_KEY_PREFIX}${encodeURIComponent(state)}`;
}
