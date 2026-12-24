import { useState, useCallback, useEffect, useRef } from "react";
import { NavLink, Outlet, useLocation, useNavigate } from "react-router-dom";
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
  ShieldCheck,
  Flag,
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
// oxlint-disable-next-line react/only-export-components
export const navItems = [
  { to: "/", label: "Dashboard", icon: LayoutDashboard },
  { to: "/library", label: "Library", icon: Library },
  { to: "/contacts", label: "Contacts", icon: Users },
  { to: "/loans", label: "Loans", icon: ArrowLeftRight },
  { to: "/activity", label: "Activity", icon: Activity },
  { to: "/admin/observability", label: "Observability", icon: Gauge },
  { to: "/recommendations", label: "Recommendations", icon: Sparkles },
  { to: "/import-export", label: "Import / Export", icon: ArrowUpFromLine },
  { to: "/sync", label: "Ebook Sync", icon: RefreshCw },
  { to: "/settings/memberships", label: "Memberships", icon: ShieldCheck },
  { to: "/settings/reports", label: "Reports", icon: Flag },
  { to: "/settings/sources", label: "Sources", icon: Cable },
  { to: "/settings", label: "Settings", icon: Settings },
  { to: "/calibre/libraries", label: "Calibre", icon: BookMarked },
] as const;

const CALIBRE_NAV_PATHS = new Set<string>(["/calibre/libraries"]);
const TOOL_NAV_PATHS = new Set<string>([
  "/recommendations",
  "/import-export",
  "/sync",
  "/settings/memberships",
  "/settings/reports",
  "/settings/sources",
  "/settings",
  "/calibre/libraries",
]);

type MobileMenuCloseFocusTarget = "trigger" | "page";

function SidebarContent({
  onNavigate,
  items,
}: {
  onNavigate?: () => void;
  items: ReadonlyArray<(typeof navItems)[number]>;
}) {
  return (
    <>
      <div className="flex items-center gap-3 px-4 pb-4 pt-[18px]">
        <span className="grid h-[30px] w-[30px] place-items-center rounded-md bg-primary text-primary-foreground">
          <BookOpen className="h-[17px] w-[17px]" strokeWidth={1.8} />
        </span>
        <h1 className="ll-serif text-[1.2rem] font-semibold text-sidebar-foreground">
          Lit Ledger
        </h1>
      </div>

      <nav className="flex flex-1 flex-col gap-1 px-2.5" aria-label="Primary">
        {items
          .filter((item) => !TOOL_NAV_PATHS.has(item.to))
          .map((item) => {
            const Icon = item.icon;
            return (
              <NavLink
                key={item.to}
                to={item.to}
                end
                onClick={onNavigate}
                className={({ isActive }) =>
                  cn(
                    "flex items-center gap-3 rounded-md px-3 py-2 text-sm font-medium transition-colors",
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
        <div className="mx-1.5 mb-3 mt-4 h-px bg-sidebar-border" />
        <div className="ll-eyebrow px-3 pb-1">Tools</div>
        {items
          .filter((item) => TOOL_NAV_PATHS.has(item.to))
          .map((item) => {
            const Icon = item.icon;
            return (
              <NavLink
                key={item.to}
                to={item.to}
                end
                onClick={onNavigate}
                className={({ isActive }) =>
                  cn(
                    "flex items-center gap-3 rounded-md px-3 py-2 text-sm font-medium transition-colors",
                    isActive
                      ? "bg-primary text-primary-foreground"
                      : "text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground",
                  )
                }
              >
                <Icon className="h-4 w-4 shrink-0" />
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
  const roleLabel = principal?.instanceAdmin ? "Instance admin" : "Member";
  const accountSublabel = principal
    ? principal.user.email
      ? `${roleLabel} · ${principal.user.email}`
      : roleLabel
    : "Signed in";

  return (
    <div className="mt-auto border-t border-sidebar-border p-2.5">
      <div className="rounded-md px-3 py-2 hover:bg-sidebar-accent">
        <div
          className="truncate text-sm font-semibold text-sidebar-foreground"
          title={displayName}
          data-testid="account-display-name"
        >
          {displayName}
        </div>
        <div
          className="truncate text-xs text-muted-foreground"
          title={accountSublabel}
          data-testid="account-sublabel"
        >
          {accountSublabel}
        </div>
        <Button
          variant="ghost"
          asChild
          className="mt-2 h-8 w-full justify-start gap-2 px-0 text-xs text-muted-foreground hover:bg-transparent hover:text-foreground"
        >
          <NavLink to="/settings/reading-devices" onClick={onNavigate}>
            <BookOpen className="h-4 w-4 shrink-0" aria-hidden="true" />
            Reading devices
          </NavLink>
        </Button>
        <Button
          variant="ghost"
          onClick={() => {
            void handleSignOut();
          }}
          disabled={signingOut}
          aria-label="Sign out"
          className="mt-2 h-8 w-full justify-start gap-2 px-0 text-xs text-muted-foreground hover:bg-transparent hover:text-foreground"
        >
          <LogOut className="h-4 w-4 shrink-0" />
          Sign out
        </Button>
      </div>
    </div>
  );
}

function Layout() {
  const [searchQuery, setSearchQuery] = useState("");
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const mobileMenuButtonRef = useRef<HTMLButtonElement | null>(null);
  const mobileMenuCloseButtonRef = useRef<HTMLButtonElement | null>(null);
  const mainContentRef = useRef<HTMLElement | null>(null);
  const focusPageAfterMobileMenuCloseRef = useRef(false);
  const navigate = useNavigate();
  const location = useLocation();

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

  const closeMobileMenu = useCallback(
    (focusTarget: MobileMenuCloseFocusTarget) => {
      if (!mobileMenuOpen) {
        return;
      }
      if (focusTarget === "page") {
        focusPageAfterMobileMenuCloseRef.current = true;
      } else {
        mobileMenuButtonRef.current?.focus();
      }
      setMobileMenuOpen(false);
    },
    [mobileMenuOpen],
  );

  const dismissMobileMenu = useCallback(() => {
    closeMobileMenu("trigger");
  }, [closeMobileMenu]);

  const closeMobileMenuForNavigation = useCallback(() => {
    closeMobileMenu("page");
  }, [closeMobileMenu]);

  useEffect(() => {
    if (!mobileMenuOpen) {
      return;
    }
    focusPageAfterMobileMenuCloseRef.current = false;
    mobileMenuCloseButtonRef.current?.focus();
  }, [mobileMenuOpen]);

  useEffect(() => {
    if (mobileMenuOpen || !focusPageAfterMobileMenuCloseRef.current) {
      return;
    }
    focusPageAfterMobileMenuCloseRef.current = false;
    mainContentRef.current?.focus();
  }, [mobileMenuOpen, location.key]);

  // Form submit is the canonical hook for "go" actions — it covers desktop
  // Enter, mobile IME "go", and assistive-tech submit gestures uniformly.
  const submitSearch = useCallback(() => {
    const trimmed = searchQuery.trim();
    if (!trimmed) return;
    closeMobileMenuForNavigation();
    void navigate(`/library?q=${encodeURIComponent(trimmed)}`);
    setSearchQuery("");
  }, [closeMobileMenuForNavigation, searchQuery, navigate]);

  const handleSearchSubmit = useCallback(
    (e: React.FormEvent<HTMLFormElement>) => {
      e.preventDefault();
      submitSearch();
    },
    [submitSearch],
  );

  const handleAddBookClick = useCallback(() => {
    closeMobileMenuForNavigation();
    void navigate("/books/new");
  }, [closeMobileMenuForNavigation, navigate]);

  useEffect(() => {
    if (!mobileMenuOpen) {
      return;
    }

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        dismissMobileMenu();
      }
    };

    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [dismissMobileMenu, mobileMenuOpen]);

  return (
    <div className="flex min-h-screen bg-background text-foreground">
      {/* Desktop Sidebar */}
      <aside
        className="hidden w-[232px] shrink-0 border-r border-sidebar-border bg-sidebar md:block"
        aria-label="Desktop sidebar navigation"
      >
        <div className="ll-scroll sticky top-0 flex h-screen flex-col overflow-y-auto">
          <SidebarContent items={visibleItems} />
        </div>
      </aside>

      {/* Mobile Sidebar Overlay */}
      {mobileMenuOpen && (
        <>
          {/* Backdrop */}
          <div
            className="fixed inset-0 z-40 bg-black/50 md:hidden"
            onClick={dismissMobileMenu}
            aria-hidden="true"
            data-testid="mobile-menu-backdrop"
          />

          {/* Slide-out Sidebar */}
          <aside
            className="fixed inset-y-0 left-0 z-50 w-[232px] border-r border-sidebar-border bg-sidebar shadow-[var(--shadow-3)] md:hidden"
            aria-label="Mobile sidebar navigation"
            id="mobile-sidebar-navigation"
          >
            <div className="ll-scroll flex h-screen flex-col overflow-y-auto">
              <div className="flex items-center justify-end px-3 pt-4">
                <Button
                  ref={mobileMenuCloseButtonRef}
                  variant="ghost"
                  size="icon"
                  onClick={dismissMobileMenu}
                  aria-label="Close menu"
                >
                  <X className="h-5 w-5" />
                </Button>
              </div>
              <SidebarContent
                onNavigate={closeMobileMenuForNavigation}
                items={visibleItems}
              />
            </div>
          </aside>
        </>
      )}

      {/* Main Content Area */}
      <div className="flex min-w-0 flex-1 flex-col">
        {/* Top Bar */}
        <header className="sticky top-0 z-30 flex h-14 items-center gap-4 border-b border-border-subtle bg-background px-4 md:px-6">
          {/* Mobile Menu Button */}
          <Button
            ref={mobileMenuButtonRef}
            variant="ghost"
            size="icon"
            className="shrink-0 md:hidden"
            onClick={() => setMobileMenuOpen(true)}
            aria-label="Open menu"
            aria-expanded={mobileMenuOpen}
            aria-controls={
              mobileMenuOpen ? "mobile-sidebar-navigation" : undefined
            }
          >
            <Menu className="h-5 w-5" />
          </Button>

          {/* Search */}
          <form
            onSubmit={handleSearchSubmit}
            className="relative flex-1 md:max-w-md"
            role="search"
          >
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              placeholder="Search library, members, loans..."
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
        <main
          ref={mainContentRef}
          tabIndex={-1}
          className="ll-scroll min-w-0 flex-1 overflow-y-auto px-4 py-6 focus:outline-none md:px-8 md:py-7"
        >
          <Outlet />
        </main>
      </div>
    </div>
  );
}

export default Layout;
