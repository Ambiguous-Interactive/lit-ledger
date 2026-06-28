// Shells — the chrome around prototype screens.
// - AdminShell: full admin app frame (sidebar + topbar)
// - UserShell: user-facing app frame (lighter top nav)
// - MobileChrome: tab bar + top nav for the iOS frames

// ── AdminShell ─────────────────────────────────────────────────────────────
function AdminShell({
  active,
  children,
  topbar,
  currentUser,
  status = "ok",
  showSearch = true,
}) {
  const navItems = [
    { id: "dashboard", label: "Dashboard", icon: "grid" },
    { id: "library", label: "Library", icon: "library" },
    { id: "contacts", label: "Contacts", icon: "users" },
    { id: "loans", label: "Loans", icon: "swap" },
    { id: "requests", label: "Requests", icon: "bookmark" },
    { id: "activity", label: "Activity", icon: "activity" },
    { id: "observability", label: "Observability", icon: "chart" },
  ];
  const tools = [
    { id: "recs", label: "Recommendations", icon: "sparkles" },
    { id: "import", label: "Import / Export", icon: "upload" },
    { id: "sync", label: "Ebook Sync", icon: "sync" },
    { id: "settings", label: "Settings", icon: "settings" },
  ];

  return (
    <div className="ll-root" style={{ display: "flex" }}>
      {/* sidebar */}
      <aside
        style={{
          width: 232,
          flex: "0 0 232px",
          background: "var(--bg-sidebar)",
          borderRight: "1px solid var(--border-subtle)",
          display: "flex",
          flexDirection: "column",
          height: "100%",
        }}
      >
        <div
          style={{
            padding: "18px 16px 16px",
            display: "flex",
            alignItems: "center",
            gap: 10,
          }}
        >
          <div
            style={{
              width: 30,
              height: 30,
              borderRadius: 7,
              background: "var(--accent)",
              color: "var(--fg-onaccent)",
              display: "grid",
              placeItems: "center",
            }}
          >
            <Icon name="book-open" size={17} strokeWidth={1.8} />
          </div>
          <div
            style={{
              fontFamily: "var(--font-serif)",
              fontSize: 19,
              fontWeight: 600,
              color: "var(--fg-1)",
              letterSpacing: "-0.01em",
            }}
          >
            Lit Ledger
          </div>
        </div>

        <nav
          style={{
            padding: "8px 10px",
            flex: 1,
            display: "flex",
            flexDirection: "column",
            gap: 1,
          }}
        >
          {navItems.map((n) => (
            <SidebarItem key={n.id} item={n} active={active === n.id} />
          ))}
          <div
            style={{
              height: 1,
              background: "var(--border-subtle)",
              margin: "16px 6px 12px",
            }}
          />
          <div className="ll-eyebrow" style={{ padding: "0 10px 6px" }}>
            Tools
          </div>
          {tools.map((n) => (
            <SidebarItem key={n.id} item={n} active={active === n.id} />
          ))}
        </nav>

        {/* current user */}
        <div
          style={{ padding: 10, borderTop: "1px solid var(--border-subtle)" }}
        >
          <div
            style={{
              display: "flex",
              alignItems: "center",
              gap: 10,
              padding: "8px 10px",
              borderRadius: "var(--r-sm)",
            }}
          >
            {currentUser ? (
              <Avatar user={currentUser} size={28} />
            ) : (
              <div
                style={{
                  width: 28,
                  height: 28,
                  borderRadius: 999,
                  background: "var(--accent)",
                }}
              />
            )}
            <div style={{ flex: 1, minWidth: 0 }}>
              <div
                style={{
                  fontSize: 12.5,
                  fontWeight: 600,
                  color: "var(--fg-1)",
                  overflow: "hidden",
                  textOverflow: "ellipsis",
                  whiteSpace: "nowrap",
                }}
              >
                {currentUser?.name || "Mega Library"}
              </div>
              <div
                style={{
                  fontSize: 10.5,
                  color: "var(--fg-3)",
                  overflow: "hidden",
                  textOverflow: "ellipsis",
                  whiteSpace: "nowrap",
                }}
              >
                {currentUser?.email || "Signed in"}
              </div>
            </div>
            <Icon name="log-out" size={15} style={{ color: "var(--fg-3)" }} />
          </div>
        </div>
      </aside>

      {/* main */}
      <div
        style={{
          flex: 1,
          minWidth: 0,
          display: "flex",
          flexDirection: "column",
        }}
      >
        {topbar !== false && (
          <header
            style={{
              height: 56,
              flex: "0 0 56px",
              background: "var(--bg-canvas)",
              borderBottom: "1px solid var(--border-subtle)",
              display: "flex",
              alignItems: "center",
              padding: "0 24px",
              gap: 16,
            }}
          >
            {showSearch && (
              <div style={{ flex: 1, maxWidth: 480 }}>
                <Input
                  icon="search"
                  placeholder="Search library, members, loans…"
                  full
                />
              </div>
            )}
            <div style={{ flex: 1 }} />
            <StatusPill status={status} />
            <button
              style={{
                background: "transparent",
                border: 0,
                padding: 8,
                cursor: "pointer",
                color: "var(--fg-2)",
                position: "relative",
              }}
            >
              <Icon name="bell" size={18} />
              <span
                style={{
                  position: "absolute",
                  top: 6,
                  right: 6,
                  width: 8,
                  height: 8,
                  background: "var(--accent)",
                  borderRadius: 999,
                  border: "2px solid var(--bg-canvas)",
                }}
              />
            </button>
            <Button icon="plus" size="md">
              Add Book
            </Button>
          </header>
        )}
        <main
          className="ll-scroll"
          style={{
            flex: 1,
            minHeight: 0,
            padding: "28px 32px",
            background: "var(--bg-canvas)",
          }}
        >
          {children}
        </main>
      </div>
    </div>
  );
}

function SidebarItem({ item, active }) {
  const [hov, setHov] = React.useState(false);
  return (
    <a
      href="#"
      onClick={(e) => e.preventDefault()}
      onMouseEnter={() => setHov(true)}
      onMouseLeave={() => setHov(false)}
      style={{
        display: "flex",
        alignItems: "center",
        gap: 11,
        padding: "8px 12px",
        borderRadius: "var(--r-sm)",
        textDecoration: "none",
        background: active
          ? "var(--accent)"
          : hov
            ? "var(--bg-hover)"
            : "transparent",
        color: active ? "var(--fg-onaccent)" : "var(--fg-2)",
        fontSize: 13,
        fontWeight: active ? 600 : 500,
        transition: "background var(--dur-fast) var(--ease-out)",
      }}
    >
      <Icon
        name={item.icon}
        size={16}
        strokeWidth={1.7}
        style={{ opacity: active ? 1 : 0.85 }}
      />
      {item.label}
    </a>
  );
}

function StatusPill({ status }) {
  const map = {
    ok: { tone: "ok", label: "Synced", dot: true },
    reconnecting: { tone: "warn", label: "Reconnecting", dot: true },
    offline: { tone: "error", label: "Offline", dot: true },
  };
  const s = map[status] || map.ok;
  return (
    <Pill tone={s.tone} dot={s.dot} size="sm">
      {s.label}
    </Pill>
  );
}

// ── UserShell — lighter top nav, no sidebar ────────────────────────────────
function UserShell({ active, children, currentUser }) {
  const items = [
    { id: "browse", label: "Browse" },
    { id: "shelf", label: "My Shelf" },
    { id: "loans", label: "Loans" },
    { id: "recs", label: "For You" },
  ];
  return (
    <div
      className="ll-root"
      style={{ display: "flex", flexDirection: "column" }}
    >
      <header
        style={{
          height: 64,
          flex: "0 0 64px",
          background: "var(--bg-canvas)",
          borderBottom: "1px solid var(--border-subtle)",
          display: "flex",
          alignItems: "center",
          padding: "0 36px",
          gap: 28,
        }}
      >
        <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
          <div
            style={{
              width: 30,
              height: 30,
              borderRadius: 7,
              background: "var(--accent)",
              color: "var(--fg-onaccent)",
              display: "grid",
              placeItems: "center",
            }}
          >
            <Icon name="book-open" size={17} strokeWidth={1.8} />
          </div>
          <div
            style={{
              fontFamily: "var(--font-serif)",
              fontSize: 20,
              fontWeight: 600,
              letterSpacing: "-0.01em",
            }}
          >
            Lit Ledger
          </div>
        </div>
        <nav style={{ display: "flex", gap: 2, marginLeft: 8 }}>
          {items.map((n) => {
            const isActive = active === n.id;
            return (
              <a
                key={n.id}
                href="#"
                onClick={(e) => e.preventDefault()}
                style={{
                  padding: "8px 14px",
                  borderRadius: "var(--r-sm)",
                  textDecoration: "none",
                  fontSize: 13.5,
                  fontWeight: isActive ? 600 : 500,
                  color: isActive ? "var(--fg-1)" : "var(--fg-2)",
                  background: isActive ? "var(--bg-tint)" : "transparent",
                }}
              >
                {n.label}
              </a>
            );
          })}
        </nav>
        <div style={{ flex: 1, maxWidth: 420, marginLeft: 12 }}>
          <Input icon="search" placeholder="Search the library…" full />
        </div>
        <div style={{ flex: 1 }} />
        <button
          style={{
            background: "transparent",
            border: 0,
            padding: 8,
            cursor: "pointer",
            color: "var(--fg-2)",
          }}
        >
          <Icon name="bell" size={18} />
        </button>
        {currentUser && <Avatar user={currentUser} size={32} />}
      </header>
      <main
        className="ll-scroll"
        style={{ flex: 1, minHeight: 0, background: "var(--bg-canvas)" }}
      >
        {children}
      </main>
    </div>
  );
}

// ── MobileChrome — top bar + bottom tab bar for iOS frames ─────────────────
function MobileTopBar({ title, leading, trailing, large = false }) {
  return (
    <div
      style={{
        padding: large ? "8px 18px 14px" : "8px 12px",
        background: "var(--bg-canvas)",
        borderBottom: large ? "none" : "1px solid var(--border-subtle)",
      }}
    >
      {!large && (
        <div
          style={{ display: "flex", alignItems: "center", gap: 8, height: 36 }}
        >
          {leading}
          <div
            style={{
              flex: 1,
              textAlign: "center",
              fontSize: 14,
              fontWeight: 600,
              color: "var(--fg-1)",
            }}
          >
            {title}
          </div>
          {trailing || <div style={{ width: 28 }} />}
        </div>
      )}
      {large && (
        <>
          <div
            style={{
              display: "flex",
              alignItems: "center",
              gap: 8,
              height: 36,
            }}
          >
            {leading || <div style={{ width: 28 }} />}
            <div style={{ flex: 1 }} />
            {trailing}
          </div>
          <div
            style={{
              fontFamily: "var(--font-serif)",
              fontSize: 28,
              fontWeight: 600,
              color: "var(--fg-1)",
              marginTop: 6,
              letterSpacing: "-0.02em",
            }}
          >
            {title}
          </div>
        </>
      )}
    </div>
  );
}

function MobileTabBar({ active }) {
  const tabs = [
    { id: "browse", label: "Browse", icon: "library" },
    { id: "shelf", label: "Shelf", icon: "book-marked" },
    { id: "loans", label: "Loans", icon: "swap" },
    { id: "recs", label: "For You", icon: "sparkles" },
  ];
  return (
    <div
      style={{
        display: "flex",
        justifyContent: "space-around",
        alignItems: "center",
        padding: "6px 8px 22px",
        background: "var(--bg-sidebar)",
        borderTop: "1px solid var(--border-subtle)",
      }}
    >
      {tabs.map((t) => {
        const isActive = active === t.id;
        return (
          <div
            key={t.id}
            style={{
              display: "flex",
              flexDirection: "column",
              alignItems: "center",
              gap: 2,
              padding: "6px 10px",
              color: isActive ? "var(--accent)" : "var(--fg-3)",
              fontSize: 10,
              fontWeight: 600,
              letterSpacing: 0.005,
            }}
          >
            <Icon name={t.icon} size={22} strokeWidth={isActive ? 1.9 : 1.6} />
            {t.label}
          </div>
        );
      })}
    </div>
  );
}

Object.assign(window, {
  AdminShell,
  UserShell,
  MobileTopBar,
  MobileTabBar,
  SidebarItem,
  StatusPill,
});
