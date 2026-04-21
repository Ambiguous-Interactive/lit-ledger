import type { ReactElement, ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { render, type RenderOptions } from "@testing-library/react";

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
}: {
  children: ReactNode;
  queryClient: QueryClient;
  initialEntries: string[];
  routePath?: string;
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
  return (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={initialEntries}>{routed}</MemoryRouter>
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
    ...rtlOptions
  }: RenderWithProvidersOptions = {},
) {
  const result = render(ui, {
    wrapper: ({ children }) => (
      <AllProviders
        queryClient={queryClient}
        initialEntries={initialEntries}
        routePath={routePath}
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
