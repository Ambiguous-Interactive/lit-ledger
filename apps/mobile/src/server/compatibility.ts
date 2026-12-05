import { ApiError, getServerInfo } from "@lit-ledger/api-client";
import type { ServerInfoAuth, ServerInfoPayload } from "@lit-ledger/domain";

// The API version range follows the versioning policy in docs/openapi.yaml
// info.description: this app can use a server whose minClientApiVersion is
// at most `client` and whose apiVersion is at least `oldestServer`.
interface SupportedApiVersions {
  client: number;
  oldestServer: number;
}

const SUPPORTED_API_VERSIONS: SupportedApiVersions = {
  client: 1,
  oldestServer: 1,
};

type IncompatibleReason = "serverTooOld" | "serverTooNew" | "notLitLedger";

const INCOMPATIBLE_MESSAGES: Record<IncompatibleReason, string> = {
  serverTooOld:
    "This server runs an older Lit Ledger release than this app supports. Ask the server's operator to update it.",
  serverTooNew:
    "This server needs a newer version of the app. Update Lit Ledger, then try again.",
  notLitLedger:
    "This address did not answer as a Lit Ledger server. Check the server URL. If it is correct, the server may need an update.",
};

class IncompatibleServerError extends Error {
  readonly reason: IncompatibleReason;

  constructor(reason: IncompatibleReason) {
    super(INCOMPATIBLE_MESSAGES[reason]);
    this.name = "IncompatibleServerError";
    this.reason = reason;
  }
}

/**
 * Reads `GET /api/server-info` and returns it when this app can use the
 * server. An incompatible server rejects with an IncompatibleServerError
 * whose message tells the user what to change. Failures that may pass, such
 * as a network error, rate limiting or a 5xx, reject with a plain Error.
 */
export async function requireCompatibleServer(
  baseUrl: string,
  {
    fetch: baseFetch,
    supported = SUPPORTED_API_VERSIONS,
  }: {
    fetch?: typeof globalThis.fetch;
    supported?: SupportedApiVersions;
  } = {},
): Promise<ServerInfoPayload> {
  let status: number | null = null;
  const observingFetch: typeof globalThis.fetch = async (input, init) => {
    const response = await (baseFetch ?? globalThis.fetch)(input, init);
    status = response.status;
    return response;
  };

  let body: unknown;
  try {
    body = await getServerInfo({ baseUrl, fetch: observingFetch });
  } catch (caught) {
    throw discoveryFailure(status, caught);
  }
  return compatibleServerInfo(body, supported);
}

function discoveryFailure(status: number | null, caught: unknown): Error {
  if (status === null) {
    return new Error(
      "Could not reach this server. Check the server URL and your connection.",
    );
  }
  if (status === 429) {
    return new Error(
      "The server received too many requests. Wait a minute, then try again.",
    );
  }
  if (status >= 500) {
    return new Error(
      `The server reported a server error (HTTP ${status}). Try again later.`,
    );
  }
  if (caught instanceof ApiError || caught instanceof SyntaxError) {
    return new IncompatibleServerError("notLitLedger");
  }
  return caught instanceof Error
    ? caught
    : new Error("Could not check this server.");
}

function compatibleServerInfo(
  body: unknown,
  supported: SupportedApiVersions,
): ServerInfoPayload {
  const data = isRecord(body) ? body.data : undefined;
  if (!isRecord(data) || data.name !== "lit-ledger") {
    throw new IncompatibleServerError("notLitLedger");
  }
  const { apiVersion, minClientApiVersion } = data;
  if (
    !isPositiveInteger(apiVersion) ||
    !isPositiveInteger(minClientApiVersion)
  ) {
    throw new IncompatibleServerError("notLitLedger");
  }
  // The version range decides before the rest of the shape, so a server that
  // moved past this app reports "update the app" even if its document changed.
  if (minClientApiVersion > supported.client) {
    throw new IncompatibleServerError("serverTooNew");
  }
  if (apiVersion < supported.oldestServer) {
    throw new IncompatibleServerError("serverTooOld");
  }

  const { version, features } = data;
  const auth = serverInfoAuth(data.auth);
  if (
    typeof version !== "string" ||
    !isStringArray(features) ||
    auth === null
  ) {
    throw new IncompatibleServerError("notLitLedger");
  }
  return {
    name: "lit-ledger",
    version,
    apiVersion,
    minClientApiVersion,
    features: [...features],
    auth,
  };
}

function serverInfoAuth(value: unknown): ServerInfoAuth | null {
  if (!isRecord(value)) {
    return null;
  }
  const { oidc, nativeRedirect, invitations } = value;
  if (
    typeof oidc !== "boolean" ||
    typeof nativeRedirect !== "boolean" ||
    typeof invitations !== "boolean"
  ) {
    return null;
  }
  return { oidc, nativeRedirect, invitations };
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isPositiveInteger(value: unknown): value is number {
  return typeof value === "number" && Number.isInteger(value) && value >= 1;
}

function isStringArray(value: unknown): value is string[] {
  return (
    Array.isArray(value) && value.every((item) => typeof item === "string")
  );
}
