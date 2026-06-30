import {
  bootstrapFirstAdmin as generatedBootstrapFirstAdmin,
  completeOidcCallback as generatedCompleteOidcCallback,
  createInvitation as generatedCreateInvitation,
  getAuthMe as generatedGetAuthMe,
  getAuthStatus as generatedGetAuthStatus,
  logout as generatedLogout,
  redeemInvitation as generatedRedeemInvitation,
  refreshSession as generatedRefreshSession,
  startOidcLogin as generatedStartOidcLogin,
  type ApiClientOptions,
} from "@lit-ledger/api-client";
import type {
  AuthPrincipalPayload,
  AuthStatusPayload,
  BootstrapAdminPayload,
  BootstrapAdminRequest,
  CreateInvitationPayload,
  CreateInvitationRequest,
  OidcCallbackPayload,
  OidcCallbackRequest,
  OidcStartPayload,
  RedeemInvitationPayload,
  RedeemInvitationRequest,
  RefreshSessionPayload,
  StatusPayload,
} from "@lit-ledger/domain";
import { headersToPlainObject, setHeader } from "@/lib/headers";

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

export async function createInvitation(
  token: string,
  payload: CreateInvitationRequest,
  options: ApiClientOptions = {},
): Promise<CreateInvitationPayload> {
  const response = await generatedCreateInvitation(
    payload,
    withBearerHeaders(token, options),
  );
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

export async function getAuthStatus(
  options: ApiClientOptions = {},
): Promise<AuthStatusPayload> {
  const response = await generatedGetAuthStatus(options);
  const payload = response.data;
  if (
    !payload ||
    typeof payload.bootstrapRequired !== "boolean" ||
    typeof payload.oidcEnabled !== "boolean"
  ) {
    throw new Error("Invalid auth status response");
  }
  return payload;
}

export async function startOidcLogin(
  options: ApiClientOptions = {},
): Promise<OidcStartPayload> {
  const response = await generatedStartOidcLogin(options);
  return response.data;
}

export async function completeOidcCallback(
  payload: OidcCallbackRequest,
  options: ApiClientOptions = {},
): Promise<OidcCallbackPayload> {
  const response = await generatedCompleteOidcCallback(payload, options);
  return response.data;
}
