import { useEffect, type ReactNode } from "react";
import {
  BrowserRouter,
  Routes,
  Route,
  Navigate,
  useLocation,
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
import SearchPage from "@/pages/SearchPage";
import Contacts from "@/pages/Contacts";
import ContactDetail from "@/pages/ContactDetail";
import Loans from "@/pages/Loans";
import Settings from "@/pages/Settings";
import SourcesSettings from "@/pages/settings/Sources";
import ImportExport from "@/pages/ImportExport";
import Recommendations from "@/pages/Recommendations";
import EbookSync from "@/pages/EbookSync";
import CalibreLibraries from "@/pages/CalibreLibraries";
import CalibreLibraryDetail from "@/pages/CalibreLibraryDetail";
import CalibreLibraryBackup from "@/pages/CalibreLibraryBackup";
import CalibreOverlap from "@/pages/CalibreOverlap";
import CalibreBookHistory from "@/pages/CalibreBookHistory";
import SetupWizard from "@/pages/SetupWizard";
import NotFound from "@/pages/NotFound";
import { getConfig } from "@/lib/api";
import type { AppConfig, ItemResponse } from "@/lib/types";
import { applyTheme, getDefaultTheme, parseTheme } from "@/lib/themes";
import { useAsyncGate } from "@/hooks/useAsyncGate";

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 5 * 60 * 1000, // 5 minutes
      retry: 1,
    },
  },
});

function ThemeInitializer() {
  const { data, isError } = useQuery({
    queryKey: ["config", "theme"],
    queryFn: () => getConfig("theme"),
    retry: false,
  });

  useEffect(() => {
    if (data?.data?.value) {
      const theme = parseTheme(data.data.value);
      if (theme) {
        applyTheme(theme.colors);
        return;
      }
    }
    if (isError) {
      applyTheme(getDefaultTheme().colors);
    }
  }, [data, isError]);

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
    predicate: (data) => (data?.data?.value === "true" ? "pass" : "block"),
  });

  useEffect(() => {
    if (gate.status === "pass" && location.pathname === "/setup") {
      navigate("/", { replace: true });
    }
  }, [gate.status, location.pathname, navigate]);

  useEffect(() => {
    if (gate.status === "block" && location.pathname !== "/setup") {
      navigate("/setup", { replace: true });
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
    if (location.pathname === "/setup") {
      return <SetupWizard />;
    }
    return <GateLoader />;
  }

  return <>{children}</>;
}

function AppRoutes() {
  return (
    <Routes>
      <Route path="/setup" element={<SetupWizard />} />
      <Route path="/" element={<Layout />}>
        <Route index element={<Dashboard />} />
        <Route path="library" element={<Library />} />
        <Route path="books/new" element={<BookForm />} />
        <Route path="books/:id" element={<BookDetail />} />
        <Route path="books/:id/edit" element={<BookForm />} />
        <Route path="search" element={<SearchPage />} />
        <Route path="contacts" element={<Contacts />} />
        <Route path="contacts/:id" element={<ContactDetail />} />
        <Route path="loans" element={<Loans />} />
        <Route path="settings" element={<Settings />} />
        <Route path="settings/sources" element={<SourcesSettings />} />
        <Route path="import-export" element={<ImportExport />} />
        <Route path="recommendations" element={<Recommendations />} />
        <Route path="sync" element={<EbookSync />} />
        <Route path="backup/calibre" element={<CalibreLibraryBackup />} />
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
 * The routed body of the app, extracted from the default `App` export so
 * integration tests can mount the real gate + real routes under a
 * `MemoryRouter` + test `QueryClient`. Must be rendered inside a router
 * and a `QueryClientProvider`.
 */
export function AppBody() {
  return (
    <>
      <ThemeInitializer />
      <WizardGate>
        <AppRoutes />
      </WizardGate>
    </>
  );
}

function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <AppBody />
      </BrowserRouter>
    </QueryClientProvider>
  );
}

export default App;
