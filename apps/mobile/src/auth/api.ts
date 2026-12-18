import {
  completeOidcCallback as generatedCompleteOidcCallback,
  getAuthMe as generatedGetAuthMe,
  getAuthStatus as generatedGetAuthStatus,
  logout as generatedLogout,
  redeemInvitation as generatedRedeemInvitation,
  refreshSession as generatedRefreshSession,
  startNativeOidcLogin as generatedStartNativeOidcLogin,
  type ApiClientOptions,
} from "@lit-ledger/api-client";
import type {
  AuthPrincipalPayload,
  AuthStatusPayload,
  OidcCallbackPayload,
  OidcStartPayload,
  RedeemInvitationPayload,
  RefreshSessionPayload,
  StatusPayload,
} from "@lit-ledger/domain";

export function normalizeServerBaseUrl(value: string): string {
  const trimmed = value.trim();
  if (trimmed === "") {
    throw new Error("Enter your Lit Ledger server URL.");
  }

  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    throw new Error("Enter a valid server URL.");
  }

  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    throw new Error(
      "Server URL must start with https://, or http:// for localhost development.",
    );
  }
  if (parsed.protocol === "http:" && !isLoopbackServerHost(parsed.hostname)) {
    throw new Error(
      "Server URL must use https:// unless it points to localhost or loopback for development.",
    );
  }
  if (parsed.username !== "" || parsed.password !== "") {
    throw new Error("Server URL must not include credentials.");
  }
  if (parsed.search !== "") {
    throw new Error("Server URL must not include a query string.");
  }

  parsed.hash = "";
  parsed.pathname = parsed.pathname.replace(/\/+$/, "");
  return parsed.toString().replace(/\/$/, "");
}

function isLoopbackServerHost(hostname: string): boolean {
  const host = stripIPv6Brackets(hostname.trim().toLowerCase());
  if (host === "localhost" || host === "::1") {
    return true;
  }
  if (isIPv4Loopback(host)) {
    return true;
  }
  return isIPv4MappedLoopback(host);
}

function stripIPv6Brackets(hostname: string): string {
  if (hostname.startsWith("[") && hostname.endsWith("]")) {
    return hostname.slice(1, -1);
  }
  return hostname;
}

function isIPv4Loopback(host: string): boolean {
  const octets = host.split(".");
  if (octets.length !== 4) {
    return false;
  }
  const values = octets.map((octet) => {
    if (!/^\d+$/.test(octet)) {
      return Number.NaN;
    }
    return Number.parseInt(octet, 10);
  });
  return (
    values.every(
      (value) => Number.isInteger(value) && value >= 0 && value <= 255,
    ) && values[0] === 127
  );
}

function isIPv4MappedLoopback(host: string): boolean {
  const prefix = "::ffff:";
  const expandedPrefix = "0:0:0:0:0:ffff:";
  if (host.startsWith(prefix)) {
    return isIPv4MappedSuffixLoopback(host.slice(prefix.length));
  }
  if (host.startsWith(expandedPrefix)) {
    return isIPv4MappedSuffixLoopback(host.slice(expandedPrefix.length));
  }
  return false;
}

function isIPv4MappedSuffixLoopback(suffix: string): boolean {
  if (isIPv4Loopback(suffix)) {
    return true;
  }
  const hextets = suffix.split(":");
  if (hextets.length !== 2) {
    return false;
  }
  const high = parseHextet(hextets[0]);
  const low = parseHextet(hextets[1]);
  return high !== null && low !== null && high >= 0x7f00 && high <= 0x7fff;
}

function parseHextet(value: string): number | null {
  if (!/^[0-9a-f]{1,4}$/.test(value)) {
    return null;
  }
  return Number.parseInt(value, 16);
}

export async function getAuthStatus(
  baseUrl: string,
): Promise<AuthStatusPayload> {
  const response = await generatedGetAuthStatus({ baseUrl });
  return response.data;
}

export async function startNativeOidcLogin(
  baseUrl: string,
  redirectUri: string,
): Promise<OidcStartPayload> {
  const response = await generatedStartNativeOidcLogin(
    { redirectUri },
    { baseUrl },
  );
  return response.data;
}

export async function completeOidcCallback(
  baseUrl: string,
  code: string,
  state: string,
  nativeHandoffVerifier?: string,
): Promise<OidcCallbackPayload> {
  const response = await generatedCompleteOidcCallback(
    {
      code,
      state,
      ...(nativeHandoffVerifier ? { nativeHandoffVerifier } : {}),
    },
    { baseUrl },
  );
  return response.data;
}

export async function getAuthMe(
  baseUrl: string,
  token: string,
): Promise<AuthPrincipalPayload> {
  const response = await generatedGetAuthMe(
    withBearerHeaders(token, { baseUrl }),
  );
  return response.data;
}

export async function refreshSession(
  baseUrl: string,
  token: string,
): Promise<RefreshSessionPayload> {
  const response = await generatedRefreshSession(
    withBearerHeaders(token, { baseUrl }),
  );
  return response.data;
}

export async function redeemInvitationForSession(
  baseUrl: string,
  invitationToken: string,
): Promise<RedeemInvitationPayload> {
  const response = await generatedRedeemInvitation(
    { invitationToken },
    { baseUrl },
  );
  return response.data;
}

export async function logout(
  baseUrl: string,
  token: string,
): Promise<StatusPayload> {
  const response = await generatedLogout(withBearerHeaders(token, { baseUrl }));
  return response.data;
}

export function withBearerHeaders(
  token: string,
  options: ApiClientOptions,
): ApiClientOptions {
  const headers = headersToPlainObject(options.headers);
  setHeader(headers, "Authorization", `Bearer ${token}`);
  return { ...options, headers };
}

function headersToPlainObject(
  headers: HeadersInit | undefined,
): Record<string, string> {
  if (!headers) {
    return {};
  }
  if (Array.isArray(headers)) {
    return Object.fromEntries(headers);
  }
  if (typeof Headers !== "undefined" && headers instanceof Headers) {
    const result: Record<string, string> = {};
    headers.forEach((value, key) => {
      result[key] = value;
    });
    return result;
  }
  return { ...(headers as Record<string, string>) };
}

function setHeader(
  headers: Record<string, string>,
  name: string,
  value: string,
): void {
  const normalizedName = name.toLowerCase();
  for (const existingName of Object.keys(headers)) {
    if (existingName.toLowerCase() === normalizedName) {
      delete headers[existingName];
    }
  }
  headers[name] = value;
}
