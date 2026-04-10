import { useEffect } from "react";
import {
  BrowserRouter,
  Routes,
  Route,
  Navigate,
  useLocation,
} from "react-router-dom";
import {
  QueryClient,
  QueryClientProvider,
  useQuery,
} from "@tanstack/react-query";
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
import ImportExport from "@/pages/ImportExport";
import Recommendations from "@/pages/Recommendations";
import EbookSync from "@/pages/EbookSync";
import MegaLibraryBackup from "@/pages/MegaLibraryBackup";
import SetupWizard from "@/pages/SetupWizard";
import NotFound from "@/pages/NotFound";
import { getConfig } from "@/lib/api";
import { applyTheme, getDefaultTheme, parseTheme } from "@/lib/themes";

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

function WizardGuard() {
  const location = useLocation();
  const { data, isLoading, isError } = useQuery({
    queryKey: ["config", "wizard_completed"],
    queryFn: () => getConfig("wizard_completed"),
    retry: false,
  });

  // While loading or already on /setup, render nothing
  if (isLoading || location.pathname === "/setup") {
    return null;
  }

  // If wizard_completed key doesn't exist (404 -> isError), redirect to setup
  if (isError || data?.data?.value !== "true") {
    return <Navigate to="/setup" replace />;
  }

  return null;
}

function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <ThemeInitializer />
      <BrowserRouter>
        <WizardGuard />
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
            <Route path="import-export" element={<ImportExport />} />
            <Route path="recommendations" element={<Recommendations />} />
            <Route path="sync" element={<EbookSync />} />
            <Route path="mega-backup" element={<MegaLibraryBackup />} />
            <Route path="*" element={<NotFound />} />
          </Route>
        </Routes>
      </BrowserRouter>
    </QueryClientProvider>
  );
}

export default App;
