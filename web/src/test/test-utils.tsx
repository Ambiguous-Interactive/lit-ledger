import type { ReactElement, ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { render, type RenderOptions } from "@testing-library/react";

import { AuthProvider } from "@/lib/auth-context";
import { writeStoredSession } from "@/lib/session-storage";

/** Token seeded into localStorage by `renderWithProviders` when authenticated. */
export const TEST_SESSION_TOKEN = "test-session-token";

/**
 * Seeds an authenticated session token into localStorage so that a manually
 * constructed `<AuthProvider>` (tests that build their own provider tree
 * instead of using `renderWithProviders`) boots straight to `authenticated`
 * against the default MSW `GET /api/auth/me` success handler. The token's
 * expiry is far in the future so the proactive-refresh timer never fires.
 */
export function seedAuthenticatedSession(): void {
  writeStoredSession({
    token: TEST_SESSION_TOKEN,
    expiresAt: "2099-01-01T00:00:00Z",
    absoluteExpiresAt: "2099-06-01T00:00:00Z",
  });
}

export interface RenderWithProvidersOptions extends Omit<
  RenderOptions,
  "wrapper"
> {
  /** Initial router entries, defaults to `["/"]`. */
  initialEntries?: string[];
  /**
   * If provided, mount the UI at this path (useful for pages that read
   * `useParams`, e.g. `/books/:id`). The first entry of `initialEntries`
   * should match this pattern — if it doesn't, nothing will render, which
   * is intentional: it surfaces routing mistakes instead of silently falling
   * through to a catch-all.
   */
  routePath?: string;
  /** Optional pre-configured QueryClient; otherwise a fresh one is created. */
  queryClient?: QueryClient;
  /**
   * Wrap the UI in an authenticated `<AuthProvider>` (default `true`). When
   * true, a session token is seeded into localStorage before render so the
   * provider's boot resolves to `authenticated` via the default MSW
   * `GET /api/auth/me` success handler. App-content tests that render real
   * pages/components rely on this. Set `false` for tests that exercise the
   * unauthenticated boot themselves (e.g. RequireAuth / LoginPage) or that do
   * not depend on the auth context at all.
   */
  authenticated?: boolean;
}

/**
 * Creates a QueryClient configured for tests: no retries, no caching between
 * tests, no background refetching. Each test gets a brand-new instance.
 */
export function makeTestQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
        gcTime: 0,
        staleTime: 0,
        refetchOnMount: false,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
      },
      mutations: {
        retry: false,
      },
    },
  });
}

function AllProviders({
  children,
  queryClient,
  initialEntries,
  routePath,
  authenticated,
}: {
  children: ReactNode;
  queryClient: QueryClient;
  initialEntries: string[];
  routePath?: string;
  authenticated: boolean;
}) {
  // When `routePath` is set, mount ONLY at that path — no wildcard fallback.
  // A mismatched `initialEntries[0]` should render nothing so tests fail
  // loudly instead of silently passing against a catch-all.
  // When `routePath` is NOT set, render a single wildcard so children show
  // up under any URL (baseline "just render it" case).
  const routed = routePath ? (
    <Routes>
      <Route path={routePath} element={children} />
    </Routes>
  ) : (
    <Routes>
      <Route path="*" element={children} />
    </Routes>
  );
  // The AuthProvider needs both react-query and router hooks, so it sits
  // inside QueryClientProvider + MemoryRouter. When `authenticated` is true a
  // token has already been seeded into localStorage (see renderWithProviders)
  // so the provider boots straight to `authenticated`.
  const withAuth = authenticated ? (
    <AuthProvider>{routed}</AuthProvider>
  ) : (
    routed
  );
  return (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={initialEntries}>{withAuth}</MemoryRouter>
    </QueryClientProvider>
  );
}

/**
 * Render a component with the standard providers the app assumes:
 * QueryClientProvider + MemoryRouter. Individual tests can override the
 * initial URL and route template through `options`.
 */
export function renderWithProviders(
  ui: ReactElement,
  {
    initialEntries = ["/"],
    routePath,
    queryClient = makeTestQueryClient(),
    authenticated = true,
    ...rtlOptions
  }: RenderWithProvidersOptions = {},
) {
  // Seed a session token BEFORE render so the AuthProvider's boot effect reads
  // it synchronously and validates it against the default MSW
  // `GET /api/auth/me` success handler, landing on `authenticated`.
  if (authenticated) {
    writeStoredSession({
      token: TEST_SESSION_TOKEN,
      expiresAt: "2099-01-01T00:00:00Z",
      absoluteExpiresAt: "2099-06-01T00:00:00Z",
    });
  }
  const result = render(ui, {
    wrapper: ({ children }) => (
      <AllProviders
        queryClient={queryClient}
        initialEntries={initialEntries}
        routePath={routePath}
        authenticated={authenticated}
      >
        {children}
      </AllProviders>
    ),
    ...rtlOptions,
  });
  return { ...result, queryClient };
}

// Explicit, curated re-exports — don't `export *` from RTL because that
// would shadow `renderWithProviders` with RTL's `render` (which callers
// should not reach for directly).
export {
  act,
  cleanup,
  fireEvent,
  screen,
  waitFor,
  waitForElementToBeRemoved,
  within,
} from "@testing-library/react";
export { default as userEvent } from "@testing-library/user-event";

// Resilient interaction helpers that wait for controlled-state to flush before
// asserting/clicking — the cure for the slow-runner "typed but not registered"
// / "clicked a still-disabled button" flakiness class. See ./interactions.ts.
export { typeInto, clickWhenEnabled } from "./interactions";
