import {
  bootstrapFirstAdmin as generatedBootstrapFirstAdmin,
  getAuthMe as generatedGetAuthMe,
  logout as generatedLogout,
  redeemInvitation as generatedRedeemInvitation,
  refreshSession as generatedRefreshSession,
  type ApiClientOptions,
} from "@lit-ledger/api-client";
import type {
  AuthPrincipalPayload,
  BootstrapAdminPayload,
  BootstrapAdminRequest,
  RedeemInvitationPayload,
  RedeemInvitationRequest,
  RefreshSessionPayload,
  StatusPayload,
} from "@lit-ledger/domain";

export type AuthApiOptions = ApiClientOptions;

export function withBearerHeaders(
  token: string,
  options: ApiClientOptions = {},
): ApiClientOptions {
  const headers = headersToPlainObject(options.headers);
  setHeader(headers, "Authorization", `Bearer ${token}`);
  return { ...options, headers };
}

export async function bootstrapFirstAdmin(
  payload: BootstrapAdminRequest,
  options: ApiClientOptions = {},
): Promise<BootstrapAdminPayload> {
  const response = await generatedBootstrapFirstAdmin(payload, options);
  return response.data;
}

export async function redeemInvitation(
  payload: RedeemInvitationRequest,
  options: ApiClientOptions = {},
): Promise<RedeemInvitationPayload> {
  const response = await generatedRedeemInvitation(payload, options);
  return response.data;
}

export async function getAuthMe(
  token: string,
  options: ApiClientOptions = {},
): Promise<AuthPrincipalPayload> {
  const response = await generatedGetAuthMe(withBearerHeaders(token, options));
  return response.data;
}

export async function logout(
  token: string,
  options: ApiClientOptions = {},
): Promise<StatusPayload> {
  const response = await generatedLogout(withBearerHeaders(token, options));
  return response.data;
}

export async function refreshSession(
  token: string,
  options: ApiClientOptions = {},
): Promise<RefreshSessionPayload> {
  const response = await generatedRefreshSession(
    withBearerHeaders(token, options),
  );
  return response.data;
}

interface HeaderForEachLike {
  forEach(callback: (value: string, key: string) => void): void;
}

function headersToPlainObject(
  headers: HeadersInit | undefined,
): Record<string, string> {
  const result: Record<string, string> = {};
  if (!headers) {
    return result;
  }
  if (hasHeaderForEach(headers)) {
    headers.forEach((value, key) => {
      result[key] = value;
    });
    return result;
  }
  if (typeof Headers !== "undefined") {
    try {
      const normalizedHeaders = new Headers(headers);
      normalizedHeaders.forEach((value, key) => {
        result[key] = value;
      });
      return result;
    } catch {
      // Fall through to structural handling for non-standard HeadersInit shapes.
    }
  }
  if (Array.isArray(headers)) {
    for (const [key, value] of headers) {
      result[key] = value;
    }
    return result;
  }
  return { ...(headers as Record<string, string>) };
}

function hasHeaderForEach(headers: unknown): headers is HeaderForEachLike {
  return (
    !Array.isArray(headers) &&
    typeof (headers as { forEach?: unknown }).forEach === "function"
  );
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
