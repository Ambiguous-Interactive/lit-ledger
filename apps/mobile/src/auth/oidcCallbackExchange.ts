export interface OidcCallbackSearchParams {
  code?: string | string[];
  state?: string | string[];
}

export interface OidcCallbackExchangeParams {
  code: string | null;
  state: string | null;
}

export type OidcCallbackExchangeDecision =
  | { kind: "missing" }
  | { kind: "already-started" }
  | { kind: "ready"; code: string; state: string };

export interface OidcCallbackExchangeLock {
  current: boolean;
}

export function oidcCallbackExchangeParams(
  params: OidcCallbackSearchParams,
): OidcCallbackExchangeParams {
  return {
    code: firstQueryParam(params.code),
    state: firstQueryParam(params.state),
  };
}

export function prepareOidcCallbackExchange(
  params: OidcCallbackExchangeParams,
  exchangeStarted: OidcCallbackExchangeLock,
): OidcCallbackExchangeDecision {
  if (exchangeStarted.current) {
    return { kind: "already-started" };
  }
  if (!params.code || !params.state) {
    return { kind: "missing" };
  }
  exchangeStarted.current = true;
  return { kind: "ready", code: params.code, state: params.state };
}

function firstQueryParam(value: string | string[] | undefined): string | null {
  const first = Array.isArray(value) ? value[0] : value;
  if (!first) {
    return null;
  }
  return first;
}
