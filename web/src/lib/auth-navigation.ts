const DEFAULT_AUTH_DESTINATION = "/";
const OIDC_RETURN_DESTINATION_PREFIX = "lit-ledger.oidcReturnDestination.";

interface FromLocation {
  pathname?: unknown;
  search?: unknown;
  hash?: unknown;
}

interface FromState {
  from?: FromLocation;
}

function normalizePathname(pathname: unknown): string | null {
  if (typeof pathname !== "string" || pathname === "") {
    return null;
  }
  if (!pathname.startsWith("/") || pathname.startsWith("//")) {
    return null;
  }
  return pathname;
}

function normalizeUrlSuffix(value: unknown, prefix: "?" | "#"): string {
  if (typeof value !== "string" || value === "") {
    return "";
  }
  return value.startsWith(prefix) ? value : `${prefix}${value}`;
}

function normalizeDestination(value: unknown): string | null {
  if (typeof value !== "string") {
    return null;
  }
  try {
    const parsed = new URL(value, window.location.origin);
    if (parsed.origin !== window.location.origin) {
      return null;
    }
    return `${parsed.pathname}${parsed.search}${parsed.hash}`;
  } catch {
    return null;
  }
}

export function authDestinationFromState(state: unknown): string {
  if (!state || typeof state !== "object" || !("from" in state)) {
    return DEFAULT_AUTH_DESTINATION;
  }
  const from = (state as FromState).from;
  const pathname = normalizePathname(from?.pathname);
  if (!pathname) {
    return DEFAULT_AUTH_DESTINATION;
  }
  const search = normalizeUrlSuffix(from?.search, "?");
  const hash = normalizeUrlSuffix(from?.hash, "#");
  return `${pathname}${search}${hash}`;
}

export function authStateForDestination(destination: string): FromState {
  const parsed = new URL(destination, window.location.origin);
  return {
    from: {
      pathname: parsed.pathname,
      search: parsed.search,
      hash: parsed.hash,
    },
  };
}

export function persistOidcReturnDestination(
  authorizationUrl: string,
  destination: string,
): void {
  const oidcState = oidcStateFromAuthorizationUrl(authorizationUrl);
  if (!oidcState) {
    return;
  }
  try {
    window.sessionStorage.setItem(
      `${OIDC_RETURN_DESTINATION_PREFIX}${oidcState}`,
      destination,
    );
  } catch {
    // Storage can be unavailable in private browsing or tests; the callback
    // will safely fall back to the default destination.
  }
}

export function readOidcReturnDestination(oidcState: string): string | null {
  try {
    return normalizeDestination(
      window.sessionStorage.getItem(
        `${OIDC_RETURN_DESTINATION_PREFIX}${oidcState}`,
      ),
    );
  } catch {
    return null;
  }
}

export function consumeOidcReturnDestination(oidcState: string): string | null {
  const destination = readOidcReturnDestination(oidcState);
  try {
    window.sessionStorage.removeItem(
      `${OIDC_RETURN_DESTINATION_PREFIX}${oidcState}`,
    );
  } catch {
    // Storage access can fail even after reading the return destination.
  }
  return destination;
}

function oidcStateFromAuthorizationUrl(
  authorizationUrl: string,
): string | null {
  try {
    return new URL(authorizationUrl).searchParams.get("state");
  } catch {
    return null;
  }
}
