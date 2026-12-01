import {
  ApiError,
  bootstrapFirstAdmin as generatedBootstrapFirstAdmin,
  completeOidcCallback as generatedCompleteOidcCallback,
  createInvitation as generatedCreateInvitation,
  createOidcInvitation as generatedCreateOidcInvitation,
  getAuthMe as generatedGetAuthMe,
  getAuthStatus as generatedGetAuthStatus,
  logout as generatedLogout,
  redeemInvitation as generatedRedeemInvitation,
  refreshSession as generatedRefreshSession,
  startOidcInvitation as generatedStartOidcInvitation,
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

import { getAuthSession } from "@/lib/auth-token";
import { fetchSessionRequest } from "@/lib/session-request";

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
  payload: CreateInvitationRequest & { requireOidc?: boolean },
  options: ApiClientOptions = {},
): Promise<CreateInvitationPayload> {
  const { requireOidc, ...body } = payload;
  const session = getAuthSession();
  if (!session) {
    throw new Error("You must be signed in to create invitations.");
  }
  const requestOptions: ApiClientOptions = {
    ...options,
    fetch: async (input, init) =>
      (
        await fetchSessionRequest(session, input, init ?? {}, {
          transport: options.fetch,
        })
      ).response,
  };
  if (!requireOidc) {
    const response = await generatedCreateInvitation(body, requestOptions);
    return response.data;
  }

  const upgradeMessage =
    "The server did not confirm single sign-on for this invitation. Upgrade all server instances and try again.";
  const response = await generatedCreateOidcInvitation(
    body,
    requestOptions,
  ).catch((error: unknown) => {
    if (
      error instanceof ApiError &&
      (error.status === 404 || error.status === 405)
    ) {
      throw new Error(upgradeMessage);
    }
    throw error;
  });
  if (response?.data?.requireOidc !== true) {
    throw new Error(upgradeMessage);
  }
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

export async function startOidcInvitation(
  invitationToken: string,
  options: ApiClientOptions = {},
): Promise<OidcStartPayload> {
  const response = await generatedStartOidcInvitation(
    { invitationToken },
    options,
  );
  return response.data;
}

export async function completeOidcCallback(
  payload: OidcCallbackRequest,
  options: ApiClientOptions = {},
): Promise<OidcCallbackPayload> {
  const response = await generatedCompleteOidcCallback(payload, options);
  return response.data;
}
