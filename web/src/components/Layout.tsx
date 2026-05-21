import { useState, useCallback, useEffect, useRef } from "react";
import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import {
  BookOpen,
  LayoutDashboard,
  Library,
  Users,
  ArrowLeftRight,
  Settings,
  Cable,
  ArrowUpFromLine,
  Sparkles,
  RefreshCw,
  BookMarked,
  Search,
  Plus,
  Menu,
  X,
  Activity,
  Gauge,
  LogOut,
} from "lucide-react";
import { cn } from "@/lib/utils";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { NotificationCenter } from "./NotificationCenter";
import { RealtimeStatusBadge } from "./RealtimeStatusBadge";
import { getConfig } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";

// Exported so tests can derive their parametrized path lists from the single
// source of truth — any new sidebar entry automatically gains active-state
// coverage without a second edit in the test file.
// eslint-disable-next-line react-refresh/only-export-components
export const navItems = [
  { to: "/", label: "Dashboard", icon: LayoutDashboard },
  { to: "/library", label: "Library", icon: Library },
  { to: "/contacts", label: "Contacts", icon: Users },
  { to: "/loans", label: "Loans", icon: ArrowLeftRight },
  { to: "/settings", label: "Settings", icon: Settings },
  { to: "/settings/sources", label: "Sources", icon: Cable },
  { to: "/recommendations", label: "Recommendations", icon: Sparkles },
  { to: "/activity", label: "Activity", icon: Activity },
  { to: "/admin/observability", label: "Observability", icon: Gauge },
  { to: "/import-export", label: "Import / Export", icon: ArrowUpFromLine },
  { to: "/sync", label: "Ebook Sync", icon: RefreshCw },
  { to: "/calibre/libraries", label: "Calibre", icon: BookMarked },
] as const;

const CALIBRE_NAV_PATHS = new Set<string>(["/calibre/libraries"]);

function SidebarContent({
  onNavigate,
  items,
}: {
  onNavigate?: () => void;
  items: ReadonlyArray<(typeof navItems)[number]>;
}) {
  return (
    <>
      <div className="flex items-center gap-3 px-4 py-6">
        <BookOpen className="h-7 w-7 text-primary" />
        <h1 className="text-xl font-bold text-sidebar-foreground">
          Lit Ledger
        </h1>
      </div>

      <nav className="flex flex-col gap-1 px-3">
        {items.map((item) => {
          const Icon = item.icon;
          return (
            <NavLink
              key={item.to}
              to={item.to}
              end
              onClick={onNavigate}
              className={({ isActive }) =>
                cn(
                  "flex items-center gap-3 rounded-lg px-3 py-2.5 text-sm font-medium transition-colors",
                  isActive
                    ? "bg-primary text-primary-foreground"
                    : "text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground",
                )
              }
            >
              <Icon className="h-5 w-5 shrink-0" />
              {item.label}
            </NavLink>
          );
        })}
      </nav>

      {/* Account control pinned to the bottom of the sidebar: shows who's
          signed in and exposes the sign-out action. `mt-auto` pushes it below
          the nav list inside the flex column. */}
      <AccountControl onNavigate={onNavigate} />
    </>
  );
}

function AccountControl({ onNavigate }: { onNavigate?: () => void }) {
  const { principal, logout } = useAuth();
  const [signingOut, setSigningOut] = useState(false);
  // Logout flips RequireAuth to `unauthenticated`, which unmounts this tree
  // mid-await. Guard the post-await setState so an unmounted update never warns.
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const handleSignOut = useCallback(async () => {
    setSigningOut(true);
    onNavigate?.();
    try {
      await logout();
    } finally {
      if (mountedRef.current) {
        setSigningOut(false);
      }
    }
  }, [logout, onNavigate]);

  // Defensive: inside RequireAuth `principal` is always present, but render a
  // graceful fallback rather than crashing if it is ever null.
  const displayName =
    principal?.user.displayName || principal?.user.email || "Account";

  return (
    <div className="mt-auto border-t border-sidebar-border px-3 py-4">
      <div
        className="truncate px-3 pb-2 text-sm font-medium text-sidebar-foreground"
        title={displayName}
        data-testid="account-display-name"
      >
        {displayName}
      </div>
      <Button
        variant="ghost"
        onClick={() => {
          void handleSignOut();
        }}
        disabled={signingOut}
        aria-label="Sign out"
        className="w-full justify-start gap-3 px-3 py-2.5 text-sm font-medium text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground"
      >
        <LogOut className="h-5 w-5 shrink-0" />
        Sign out
      </Button>
    </div>
  );
}

function Layout() {
  const [searchQuery, setSearchQuery] = useState("");
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const navigate = useNavigate();

  // Gate Calibre nav entries on the persisted `calibre_enabled` config flag.
  // While loading or if the lookup fails, keep them visible (optimistic) so a
  // config blip doesn't hide navigation from users who have it enabled.
  const calibreEnabledQuery = useQuery({
    queryKey: ["config", "calibre_enabled"],
    queryFn: () => getConfig("calibre_enabled"),
    retry: false,
    staleTime: 30_000,
  });
  const calibreDisabled =
    calibreEnabledQuery.isSuccess &&
    calibreEnabledQuery.data.data.value === "false";
  const visibleItems = calibreDisabled
    ? navItems.filter((item) => !CALIBRE_NAV_PATHS.has(item.to))
    : navItems;

  const closeMobileMenu = useCallback(() => {
    setMobileMenuOpen(false);
  }, []);

  // Form submit is the canonical hook for "go" actions — it covers desktop
  // Enter, mobile IME "go", and assistive-tech submit gestures uniformly.
  const submitSearch = useCallback(() => {
    const trimmed = searchQuery.trim();
    if (!trimmed) return;
    closeMobileMenu();
    void navigate(`/library?q=${encodeURIComponent(trimmed)}`);
    setSearchQuery("");
  }, [closeMobileMenu, searchQuery, navigate]);

  const handleSearchSubmit = useCallback(
    (e: React.FormEvent<HTMLFormElement>) => {
      e.preventDefault();
      submitSearch();
    },
    [submitSearch],
  );

  const handleAddBookClick = useCallback(() => {
    closeMobileMenu();
    void navigate("/books/new");
  }, [closeMobileMenu, navigate]);

  useEffect(() => {
    if (!mobileMenuOpen) {
      return;
    }

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        closeMobileMenu();
      }
    };

    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [closeMobileMenu, mobileMenuOpen]);

  return (
    <div className="flex min-h-screen bg-background text-foreground">
      {/* Desktop Sidebar */}
      <aside
        className="hidden w-64 shrink-0 border-r border-sidebar-border bg-sidebar md:block"
        aria-label="Desktop sidebar navigation"
      >
        <div className="sticky top-0 flex h-screen flex-col overflow-y-auto">
          <SidebarContent items={visibleItems} />
        </div>
      </aside>

      {/* Mobile Sidebar Overlay */}
      {mobileMenuOpen && (
        <>
          {/* Backdrop */}
          <div
            className="fixed inset-0 z-40 bg-black/50 md:hidden"
            onClick={closeMobileMenu}
            aria-hidden="true"
            data-testid="mobile-menu-backdrop"
          />

          {/* Slide-out Sidebar */}
          <aside
            className="fixed inset-y-0 left-0 z-50 w-64 border-r border-sidebar-border bg-sidebar shadow-lg md:hidden"
            aria-label="Mobile sidebar navigation"
            id="mobile-sidebar-navigation"
          >
            <div className="flex h-screen flex-col overflow-y-auto">
              <div className="flex items-center justify-end px-3 pt-4">
                <Button
                  variant="ghost"
                  size="icon"
                  onClick={closeMobileMenu}
                  aria-label="Close menu"
                >
                  <X className="h-5 w-5" />
                </Button>
              </div>
              <SidebarContent
                onNavigate={closeMobileMenu}
                items={visibleItems}
              />
            </div>
          </aside>
        </>
      )}

      {/* Main Content Area */}
      <div className="flex flex-1 flex-col">
        {/* Top Bar */}
        <header className="sticky top-0 z-30 flex h-16 items-center gap-4 border-b border-border bg-background px-4 md:px-6">
          {/* Mobile Menu Button */}
          <Button
            variant="ghost"
            size="icon"
            className="shrink-0 md:hidden"
            onClick={() => setMobileMenuOpen(true)}
            aria-label="Open menu"
            aria-expanded={mobileMenuOpen}
            aria-controls="mobile-sidebar-navigation"
          >
            <Menu className="h-5 w-5" />
          </Button>

          {/* Search */}
          <form
            onSubmit={handleSearchSubmit}
            className="relative flex-1 md:max-w-sm"
            role="search"
          >
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              placeholder="Search library..."
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              className="pl-9"
              aria-label="Search library"
            />
          </form>

          {/* Realtime bus status — purely presentational; the connect()
              lifecycle lives in <RealtimeBootstrap/> at the App root. The
              badge sits next to NotificationCenter so the two SSE-backed
              affordances share visual real estate. */}
          <RealtimeStatusBadge className="hidden sm:inline-flex" />

          {/* Notifications */}
          <NotificationCenter />

          {/* Add Book */}
          <Button
            onClick={handleAddBookClick}
            className="shrink-0"
            aria-label="Add Book"
          >
            <Plus className="h-4 w-4" />
            <span aria-hidden="true" className="hidden sm:inline">
              Add Book
            </span>
          </Button>
        </header>

        {/* Page Content */}
        <main className="flex-1 overflow-y-auto p-6">
          <Outlet />
        </main>
      </div>
    </div>
  );
}

export default Layout;
