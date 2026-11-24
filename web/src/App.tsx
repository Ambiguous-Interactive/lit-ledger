import { useEffect, type ReactNode } from "react";
import {
  BrowserRouter,
  Routes,
  Route,
  Navigate,
  useLocation,
  useMatch,
  useNavigate,
} from "react-router-dom";
import {
  QueryClient,
  QueryClientProvider,
  useQuery,
} from "@tanstack/react-query";
import { Loader2 } from "lucide-react";
import Layout from "@/components/Layout";
import Dashboard from "@/pages/Dashboard";
import Library from "@/pages/Library";
import BookDetail from "@/pages/BookDetail";
import BookForm from "@/pages/BookForm";
import Contacts from "@/pages/Contacts";
import ContactDetail from "@/pages/ContactDetail";
import Loans from "@/pages/Loans";
import Settings from "@/pages/Settings";
import ReadingDevices from "@/pages/ReadingDevices";
import Memberships from "@/pages/Memberships";
import SourcesSettings from "@/pages/settings/Sources";
import ImportExport from "@/pages/ImportExport";
import Recommendations from "@/pages/Recommendations";
import EnrichmentJobs from "@/pages/EnrichmentJobs";
import Activity from "@/pages/Activity";
import ActivityDetail from "@/pages/ActivityDetail";
import EbookSync from "@/pages/EbookSync";
import CalibreLibraries from "@/pages/CalibreLibraries";
import CalibreLibraryDetail from "@/pages/CalibreLibraryDetail";
import CalibreOverlap from "@/pages/CalibreOverlap";
import CalibreBookHistory from "@/pages/CalibreBookHistory";
import SetupWizard from "@/pages/SetupWizard";
import LibrarySeedWizard from "@/pages/LibrarySeedWizard";
import Observability from "@/pages/Observability";
import NotFound from "@/pages/NotFound";
import LoginPage from "@/pages/auth/LoginPage";
import OidcCallbackPage from "@/pages/auth/OidcCallbackPage";
import InviteRedeemPage from "@/pages/auth/InviteRedeemPage";
import RequireAuth from "@/components/RequireAuth";
import { AuthProvider, useAuth } from "@/lib/auth-context";
import { getBooks, getConfig } from "@/lib/api";
import type { AppConfig, Book, ItemResponse, ListResponse } from "@/lib/types";
import { applyTheme, getDefaultTheme, parseTheme } from "@/lib/themes";
import { consumeLibrarySeedTarget } from "@/lib/onboarding";
import { useAsyncGate } from "@/hooks/useAsyncGate";
import realtimeManager from "@/lib/realtime";

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 5 * 60 * 1000, // 5 minutes
      retry: 1,
    },
  },
});

/**
 * Opens the singleton realtime EventSource at app boot and tears it down on
 * unmount. The manager is idempotent (`connect()` short-circuits when an
 * EventSource is already live) and HMR-safe (the module bottom hooks
 * `import.meta.hot.dispose`), so this effect can re-run freely under
 * StrictMode's double-invoke without leaking connections.
 *
 * Pages that consume realtime events use `useRealtimeInvalidate(...)` which
 * subscribes through the same singleton — those subscriptions narrow / widen
 * the server topic filter on the fly; this bootstrap merely guarantees the
 * underlying connection is opened up front rather than at first-page-render.
 */
function RealtimeBootstrap() {
  useEffect(() => {
    realtimeManager.connect();
    return () => {
      realtimeManager.disconnect();
    };
  }, []);
  return null;
}

function ThemeInitializer() {
  const isSettings = useMatch("/settings") !== null;
  const { data, isError } = useQuery({
    queryKey: ["config", "theme"],
    queryFn: () => getConfig("theme"),
    retry: false,
  });

  useEffect(() => {
    // Settings applies its own preview while the editor is open.
    if (isSettings) return;
    if (data?.data.value) {
      const theme = parseTheme(data.data.value);
      if (theme) {
        applyTheme(theme.colors, theme.appearance);
        return;
      }
    }
    if (data || isError) {
      const fallback = getDefaultTheme();
      applyTheme(fallback.colors, fallback.appearance);
    }
  }, [data, isError, isSettings]);

  return null;
}

function GateLoader() {
  return (
    <div
      role="status"
      aria-live="polite"
      aria-busy="true"
      data-testid="wizard-gate-loading"
      className="flex min-h-screen items-center justify-center"
    >
      <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
      <span className="sr-only">Loading</span>
    </div>
  );
}

function isInternalPath(pathname: string, target: "/setup" | "/onboard") {
  const normalized = pathname.replace(/\/+$/, "").toLowerCase() || "/";
  return normalized === target;
}

function seedTargetPathname(target: string) {
  const suffixStart = target.search(/[?#]/);
  return suffixStart === -1 ? target : target.slice(0, suffixStart);
}

function completedLibrarySeedTarget(target: string | null) {
  if (!target || isInternalPath(seedTargetPathname(target), "/onboard")) {
    return "/";
  }
  return target;
}

/**
 * Blocking route gate that wraps the app routes. Reads the
 * `wizard_completed` config key and classifies through `useAsyncGate`.
 *
 * Invariants:
 *   - Exactly one mounted `<Routes>` subtree at any time. The blocked
 *     branch renders `<SetupWizard/>` directly (no nested `<Routes>`)
 *     to avoid unmounting the wizard mid-mutation when the gate flips
 *     from `block` to `pass`.
 *   - All navigation is imperative (`useNavigate` inside `useEffect`).
 *     Rendering `<Navigate>` synchronously during a transition race
 *     caused the original flash bug.
 *   - Wizard completion is write-once per installation; the query is
 *     marked non-stale and opts out of focus refetches so returning to
 *     the tab never unmounts the app behind a loader.
 */
function WizardGate({ children }: { children: ReactNode }) {
  const location = useLocation();
  const navigate = useNavigate();
  const query = useQuery<ItemResponse<AppConfig>>({
    queryKey: ["config", "wizard_completed"],
    queryFn: () => getConfig("wizard_completed"),
    retry: false,
    // Wizard completion is write-once; no need to refetch on focus.
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });

  const gate = useAsyncGate<ItemResponse<AppConfig>>({
    query,
    predicate: (data) => (data?.data.value === "true" ? "pass" : "block"),
  });

  useEffect(() => {
    if (gate.status === "pass" && isInternalPath(location.pathname, "/setup")) {
      void navigate("/", { replace: true });
    }
  }, [gate.status, location.pathname, navigate]);

  useEffect(() => {
    if (
      gate.status === "block" &&
      !isInternalPath(location.pathname, "/setup")
    ) {
      void navigate("/setup", { replace: true });
    }
  }, [gate.status, location.pathname, navigate]);

  if (gate.status === "loading") {
    return <GateLoader />;
  }

  if (gate.status === "block") {
    // Render the wizard directly — no nested <Routes> — so a gate flip
    // does not unmount the wizard subtree while its finish mutation is
    // still resolving. The imperative redirect above covers off-path
    // entries (e.g. /library) without an intermediate route tree.
    if (isInternalPath(location.pathname, "/setup")) {
      return <SetupWizard />;
    }
    return <GateLoader />;
  }

  if (isInternalPath(location.pathname, "/setup")) {
    return <GateLoader />;
  }

  return <>{children}</>;
}

/**
 * Stage-2 onboarding gate, composed inside `WizardGate`. Once initial config
 * is complete, this gate decides whether the user still needs to seed their
 * library (Add a book / Connect Calibre / Import) or can proceed to the
 * dashboard. The decision is `pass` when EITHER the explicit
 * `library_seeded` flag is `"true"` OR the books count is ≥ 1.
 *
 * Invariants mirror `WizardGate`:
 *   - Both queries must settle before any pass/block decision.
 *   - The blocked branch renders `<LibrarySeedWizard/>` directly when the
 *     URL is already `/onboard`; off-path entries get an imperative redirect.
 *   - The shared `wizard-gate-loading` testid is reused so existing
 *     flash-regression assertions cover both stages.
 */
function OnboardGate({ children }: { children: ReactNode }) {
  const location = useLocation();
  const navigate = useNavigate();

  const seededQuery = useQuery<ItemResponse<AppConfig>>({
    queryKey: ["config", "library_seeded"],
    queryFn: () => getConfig("library_seeded"),
    retry: false,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });

  const booksQuery = useQuery<ListResponse<Book>>({
    queryKey: ["books", "count-for-onboard-gate"],
    queryFn: () => getBooks({ limit: 1 }),
    retry: false,
    staleTime: 5 * 60 * 1000,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });

  const seededGate = useAsyncGate<ItemResponse<AppConfig>>({
    query: seededQuery,
    predicate: (data) => (data?.data.value === "true" ? "pass" : "block"),
  });

  const booksGate = useAsyncGate<ListResponse<Book>>({
    query: booksQuery,
    // A failed books query falls back to `block` so the user gets the
    // wizard (with a Skip escape) rather than hanging on a transient
    // list error. The wizard's Skip path lets them past regardless.
    predicate: (data, isError) => {
      if (isError) return "block";
      return (data?.meta.total ?? 0) > 0 ? "pass" : "block";
    },
  });

  // Pass-precedence rules (order matters):
  //   1. If `library_seeded === "true"` we are unconditionally past the
  //      seed gate — do NOT wait on the books count, otherwise a slow or
  //      hanging `GET /api/books` would freeze the dashboard for users
  //      who already explicitly opted past onboarding.
  //   2. If books returned ≥ 1 we are also past the gate — even without
  //      an explicit flag, a non-empty library means seeding is moot.
  //   3. Otherwise we still need the seed query to settle before we can
  //      block, so only enter `loading` when the seed query has not yet
  //      produced a value.
  const overallStatus: "loading" | "pass" | "block" =
    seededGate.status === "pass"
      ? "pass"
      : booksGate.status === "pass"
        ? "pass"
        : seededGate.status === "loading"
          ? "loading"
          : booksGate.status === "loading"
            ? "loading"
            : "block";

  useEffect(() => {
    if (
      overallStatus === "pass" &&
      isInternalPath(location.pathname, "/onboard")
    ) {
      void navigate(completedLibrarySeedTarget(consumeLibrarySeedTarget()), {
        replace: true,
      });
    }
  }, [overallStatus, location.pathname, navigate]);

  useEffect(() => {
    if (
      overallStatus === "block" &&
      !isInternalPath(location.pathname, "/onboard")
    ) {
      void navigate("/onboard", { replace: true });
    }
  }, [overallStatus, location.pathname, navigate]);

  if (overallStatus === "loading") {
    return <GateLoader />;
  }

  if (overallStatus === "block") {
    if (isInternalPath(location.pathname, "/onboard")) {
      return <LibrarySeedWizard />;
    }
    return <GateLoader />;
  }

  if (isInternalPath(location.pathname, "/onboard")) {
    return <GateLoader />;
  }

  return <>{children}</>;
}

/**
 * Legacy `/search?q=<term>` redirect target. The static `<Navigate to=…>`
 * helper does not forward the incoming query string, so we read the live
 * `location.search` and append it to `/library` by hand. A bare `/search`
 * (no query) resolves to `/library` — the filter-mode home — which keeps
 * old bookmarks working without landing on an empty search shell. Hash
 * fragments are dropped; no page in the app reads `location.hash` from
 * `/search`, and preserving it would require a second explicit append.
 */
function SearchRedirect() {
  const { search } = useLocation();
  return <Navigate to={`/library${search}`} replace />;
}

function AppRoutes({ isInstanceAdmin }: { isInstanceAdmin: boolean }) {
  return (
    <Routes>
      <Route
        path="/setup"
        element={
          isInstanceAdmin ? <SetupWizard /> : <Navigate to="/" replace />
        }
      />
      {/* The OnboardGate renders LibrarySeedWizard inline when the URL is
          /onboard and the gate is in `block` state, so this Route entry
          exists primarily for direct-link / refresh symmetry. */}
      <Route
        path="/onboard"
        element={
          isInstanceAdmin ? <LibrarySeedWizard /> : <Navigate to="/" replace />
        }
      />
      <Route path="/" element={<Layout />}>
        <Route index element={<Dashboard />} />
        <Route path="library" element={<Library />} />
        <Route path="books/new" element={<BookForm />} />
        <Route path="books/:id" element={<BookDetail />} />
        <Route path="books/:id/edit" element={<BookForm />} />
        <Route path="search" element={<SearchRedirect />} />
        <Route path="contacts" element={<Contacts />} />
        <Route path="contacts/:id" element={<ContactDetail />} />
        <Route path="loans" element={<Loans />} />
        <Route path="settings" element={<Settings />} />
        <Route path="settings/reading-devices" element={<ReadingDevices />} />
        <Route path="settings/memberships" element={<Memberships />} />
        <Route path="settings/sources" element={<SourcesSettings />} />
        <Route path="import-export" element={<ImportExport />} />
        <Route path="recommendations" element={<Recommendations />} />
        <Route path="enrichment/jobs" element={<EnrichmentJobs />} />
        <Route path="activity" element={<Activity />} />
        <Route path="activity/:kind/:id" element={<ActivityDetail />} />
        <Route path="admin/observability" element={<Observability />} />
        <Route path="sync" element={<EbookSync />} />
        {/* Phase 4 retired the standalone Calibre backup page; all backup
            management now lives inside `/settings#backups`. Legacy deep
            links resolve in one hop; any query string is intentionally
            dropped because the retiring page had no query-param surface
            to preserve. */}
        <Route
          path="backup/calibre"
          element={<Navigate to="/settings#backups" replace />}
        />
        <Route path="calibre/libraries" element={<CalibreLibraries />} />
        <Route
          path="calibre/libraries/:id"
          element={<CalibreLibraryDetail />}
        />
        <Route path="calibre/overlap" element={<CalibreOverlap />} />
        <Route
          path="calibre/books/:bookId/history"
          element={<CalibreBookHistory />}
        />
        {/* Legacy redirect: `/mega-backup` (and any deep-linked children)
            now resolve directly to `/calibre/libraries` in a single hop
            so bookmarks don't chain through an intermediate redirect. */}
        <Route
          path="mega-backup"
          element={<Navigate to="/calibre/libraries" replace />}
        />
        <Route
          path="mega-backup/*"
          element={<Navigate to="/calibre/libraries" replace />}
        />
        <Route path="*" element={<NotFound />} />
      </Route>
    </Routes>
  );
}

/**
 * The authenticated app subtree: theme + realtime bootstrap and the
 * wizard/onboard gates wrapping the real route tree. Rendered only once
 * `<RequireAuth>` has resolved the session to `authenticated`.
 */
function AuthenticatedApp() {
  const { isInstanceAdmin } = useAuth();
  const routes = <AppRoutes isInstanceAdmin={isInstanceAdmin} />;
  return (
    <>
      <ThemeInitializer />
      <RealtimeBootstrap />
      {isInstanceAdmin ? (
        <WizardGate>
          <OnboardGate>{routes}</OnboardGate>
        </WizardGate>
      ) : (
        routes
      )}
    </>
  );
}

/**
 * The routed body of the app, extracted from the default `App` export so
 * integration tests can mount the real gate + real routes under a
 * `MemoryRouter` + test `QueryClient`. Must be rendered inside a router, a
 * `QueryClientProvider`, and an `<AuthProvider>`.
 *
 * `/login`, `/auth/callback`, and `/invite` are PUBLIC — no auth gate, no
 * theme/realtime bootstrap, no wizard/onboard gates. Everything else routes
 * through the catch-all whose element is wrapped in `<RequireAuth>`; the
 * authenticated subtree then renders its own nested `<Routes>` (AppRoutes),
 * which is the React Router v7 descendant-routes pattern.
 */
export function AppBody() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/auth/callback" element={<OidcCallbackPage />} />
      <Route path="/invite" element={<InviteRedeemPage />} />
      <Route
        path="/*"
        element={
          <RequireAuth>
            <AuthenticatedApp />
          </RequireAuth>
        }
      />
    </Routes>
  );
}

function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <AuthProvider>
          <AppBody />
        </AuthProvider>
      </BrowserRouter>
    </QueryClientProvider>
  );
}

export default App;
