// shells.jsx — interactive chrome. Nav items call onNav; active route highlights.

// ── AdminShell ──────────────────────────────────────────────────────────────
function AdminShell({ active, onNav, children, currentUser, headerActions, search = true }) {
  const st = useStore();
  const pending = st.pendingRequests().length + st.pendingAcquisitions().length;
  const syncing = st.activeSyncCount();
  const nav = [
    { id: "dashboard", label: "dashboard", icon: "grid" },
    { id: "library", label: "library", icon: "library" },
    { id: "contacts", label: "contacts", icon: "users" },
    { id: "loans", label: "loans", icon: "swap" },
    { id: "requests", label: "requests", icon: "bookmark", badge: pending || null },
  ];
  const ops = [
    { id: "sync", label: "ebook sync", icon: "sync", badge: syncing || null, live: syncing > 0 },
    { id: "storage", label: "storage", icon: "cloud" },
    { id: "import", label: "import / export", icon: "package" },
    { id: "observability", label: "observability", icon: "chart" },
    { id: "settings", label: "settings", icon: "settings" },
  ];
  const Item = ({ it }) => {
    const on = active === it.id;
    const [hov, setHov] = React.useState(false);
    return (
      <button onClick={() => onNav?.(it.id)} onMouseEnter={() => setHov(true)} onMouseLeave={() => setHov(false)}
        style={{
          display: "flex", alignItems: "center", gap: 11, width: "100%", textAlign: "left",
          padding: "8px 12px", paddingLeft: on ? 10 : 12, borderRadius: "var(--r-control)", cursor: "pointer",
          background: on ? "var(--bg-selected)" : hov ? "var(--bg-hover)" : "transparent",
          color: on ? "var(--fg-1)" : "var(--fg-2)", border: "none",
          borderLeft: on ? "2px solid var(--accent)" : "2px solid transparent",
          fontSize: 13, fontWeight: on ? 600 : 500, fontFamily: "var(--font-sans)",
          transition: "background var(--dur-fast) var(--ease-out)",
        }}>
        <Icon name={it.icon} size={16} strokeWidth={1.7} style={{ opacity: on ? 1 : 0.85 }} />
        <span style={{ flex: 1, textTransform: "var(--heading-transform)" }}>{it.label}</span>
        {it.live && <span className="ll-led" style={{ width: 6, height: 6 }} />}
        {it.badge != null && <span className="ll-mono" style={{ fontSize: 10.5, color: on ? "var(--accent)" : "var(--fg-3)", fontWeight: 600 }}>{it.badge}</span>}
      </button>
    );
  };
  return (
    <div className="ll-root" style={{ display: "flex" }}>
      <aside style={{ width: 234, flex: "0 0 234px", background: "var(--bg-sidebar)", borderRight: "1px solid var(--border-subtle)", display: "flex", flexDirection: "column", height: "100%" }}>
        <div style={{ padding: "18px 16px 14px", display: "flex", alignItems: "center", gap: 10 }}>
          <div style={{ width: 30, height: 30, borderRadius: "var(--r-chip)", background: "var(--accent)", color: "var(--accent-fg)", display: "grid", placeItems: "center", flex: "0 0 30px" }}><Icon name="book-open" size={17} strokeWidth={1.8} /></div>
          <div className="ll-heading" style={{ fontSize: 19, color: "var(--fg-1)", whiteSpace: "nowrap" }}>lit ledger</div>
        </div>
        <nav className="ll-scroll" style={{ padding: "6px 10px", flex: 1, display: "flex", flexDirection: "column", gap: 1, overflowY: "auto" }}>
          {nav.map((it) => <Item key={it.id} it={it} />)}
          <div className="ll-eyebrow" style={{ padding: "16px 10px 6px" }}>operations</div>
          {ops.map((it) => <Item key={it.id} it={it} />)}
        </nav>
        <div style={{ padding: 10, borderTop: "1px solid var(--border-subtle)" }}>
          <div style={{ display: "flex", alignItems: "center", gap: 10, padding: "8px 10px" }}>
            {currentUser ? <Avatar user={currentUser} size={28} /> : null}
            <div style={{ flex: 1, minWidth: 0 }}>
              <div style={{ fontSize: 12.5, fontWeight: 600, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{currentUser?.name}</div>
              <div className="ll-mono" style={{ fontSize: 10, color: "var(--fg-3)", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>admin</div>
            </div>
            <Icon name="log-out" size={15} style={{ color: "var(--fg-3)" }} />
          </div>
        </div>
      </aside>
      <div style={{ flex: 1, minWidth: 0, display: "flex", flexDirection: "column" }}>
        <header style={{ height: 56, flex: "0 0 56px", background: "var(--bg-canvas)", borderBottom: "1px solid var(--border-subtle)", display: "flex", alignItems: "center", padding: "0 24px", gap: 16 }}>
          {search && <div style={{ flex: 1, maxWidth: 460 }}><Input icon="search" placeholder="search library, members, loans…" full /></div>}
          <div style={{ flex: 1 }} />
          <DeployBadge />
          {headerActions}
        </header>
        <main className="ll-scroll" style={{ flex: 1, minHeight: 0, padding: "26px 30px 60px", background: "var(--bg-canvas)" }}>{children}</main>
      </div>
    </div>
  );
}

function DeployBadge() {
  const st = useStore();
  const aws = st.settings.deployTarget === "aws";
  return (
    <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
      <Pill tone={st.settings.syncEngineConnected ? "ok" : "warn"} size="sm" dot live={st.activeSyncCount() > 0}>
        {st.activeSyncCount() > 0 ? "sync active" : "synced"}
      </Pill>
      {aws && <Pill tone="neutral" size="sm" style={{ color: "var(--p-aws)" }}><span style={{ width: 6, height: 6, borderRadius: 999, background: "var(--p-aws)", marginRight: 5 }} />aws · us-west-2</Pill>}
    </div>
  );
}

// ── UserShell (patron web) ──────────────────────────────────────────────────
function UserShell({ active, onNav, children, currentUser }) {
  const st = useStore();
  const [menu, setMenu] = React.useState(null); // 'bell' | 'avatar'
  const items = [
    { id: "browse", label: "browse" },
    { id: "shelf", label: "my shelf" },
    { id: "loans", label: "loans" },
    { id: "recs", label: "for you" },
  ];
  const notifs = [
    { icon: "clock", tone: "warn", text: "Designing Data-Intensive Applications is due in 7 days", at: "2h" },
    { icon: "check", tone: "ok", text: "your copy of The Body Keeps the Score is ready to read", at: "1d" },
    { icon: "sparkles", tone: "info", text: "3 new titles were added to the shelf this week", at: "2d" },
  ];
  const close = () => setMenu(null);
  return (
    <div className="ll-root" style={{ display: "flex", flexDirection: "column" }}>
      <header style={{ height: 62, flex: "0 0 62px", background: "var(--bg-canvas)", borderBottom: "1px solid var(--border-subtle)", display: "flex", alignItems: "center", padding: "0 32px", gap: 24, position: "relative", zIndex: 40 }}>
        <div style={{ display: "flex", alignItems: "center", gap: 10, cursor: "pointer" }} onClick={() => onNav?.("browse")}>
          <div style={{ width: 30, height: 30, borderRadius: "var(--r-chip)", background: "var(--accent)", color: "var(--accent-fg)", display: "grid", placeItems: "center", flex: "0 0 30px" }}><Icon name="book-open" size={17} strokeWidth={1.8} /></div>
          <div className="ll-heading" style={{ fontSize: 20, whiteSpace: "nowrap" }}>lit ledger</div>
        </div>
        <nav style={{ display: "flex", gap: 2 }}>
          {items.map((n) => {
            const on = active === n.id;
            return <button key={n.id} onClick={() => onNav?.(n.id)} style={{ padding: "7px 14px", borderRadius: "var(--r-control)", border: "none", cursor: "pointer", fontSize: 13.5, fontWeight: on ? 600 : 500, color: on ? "var(--fg-1)" : "var(--fg-2)", background: on ? "var(--bg-tint)" : "transparent", fontFamily: "var(--font-sans)", textTransform: "var(--heading-transform)" }}>{n.label}</button>;
          })}
        </nav>
        <div style={{ flex: 1, maxWidth: 380, marginLeft: 8 }}><Input icon="search" placeholder="search the library…" full /></div>
        <div style={{ flex: 1 }} />
        {st.settings.requestsEnabled && <Button size="sm" variant="secondary" icon="plus" onClick={() => onNav?.("request")} style={{ marginRight: 2 }}>request a book</Button>}
        <button onClick={() => setMenu(menu === "bell" ? null : "bell")} style={{ background: menu === "bell" ? "var(--bg-hover)" : "transparent", border: "none", padding: 8, cursor: "pointer", color: "var(--fg-2)", position: "relative", borderRadius: "var(--r-control)" }}>
          <Icon name="bell" size={18} />
          <span style={{ position: "absolute", top: 7, right: 8, width: 7, height: 7, background: "var(--accent)", borderRadius: 999, border: "2px solid var(--bg-canvas)" }} />
        </button>
        {currentUser && <button onClick={() => setMenu(menu === "avatar" ? null : "avatar")} style={{ background: "none", border: "none", cursor: "pointer", padding: 0, borderRadius: 999, outline: menu === "avatar" ? "2px solid var(--accent)" : "none", outlineOffset: 2 }}><Avatar user={currentUser} size={32} /></button>}

        {menu && <div onClick={close} style={{ position: "fixed", inset: 0, zIndex: 41 }} />}
        {menu === "bell" && (
          <div style={{ position: "absolute", top: 56, right: 56, width: 320, zIndex: 42, background: "var(--bg-elevated)", border: "1px solid var(--border)", borderRadius: "var(--r-card)", boxShadow: "var(--shadow-3)", overflow: "hidden" }}>
            <div style={{ padding: "12px 16px", borderBottom: "1px solid var(--border-subtle)", display: "flex", justifyContent: "space-between", alignItems: "center" }}>
              <span className="ll-heading" style={{ fontSize: 14 }}>notifications</span>
              <span className="ll-mono" style={{ fontSize: 10.5, color: "var(--accent)", cursor: "pointer" }}>mark all read</span>
            </div>
            {notifs.map((n, i) => (
              <div key={i} style={{ display: "flex", gap: 11, padding: "12px 16px", borderBottom: i < notifs.length - 1 ? "1px solid var(--border-subtle)" : "none" }}>
                <div style={{ width: 28, height: 28, borderRadius: 7, flex: "0 0 28px", background: `var(--${n.tone}-bg)`, color: `var(--${n.tone}-500)`, display: "grid", placeItems: "center" }}><Icon name={n.icon} size={14} /></div>
                <div style={{ flex: 1 }}><div style={{ fontSize: 12.5, color: "var(--fg-1)", lineHeight: 1.4 }}>{n.text}</div><div className="ll-mono" style={{ fontSize: 10, color: "var(--fg-3)", marginTop: 3 }}>{n.at} ago</div></div>
              </div>
            ))}
            <button onClick={() => { close(); onNav?.("settings", "notifications"); }} style={{ width: "100%", padding: "11px", background: "var(--bg-tint)", border: "none", borderTop: "1px solid var(--border-subtle)", cursor: "pointer", fontSize: 12.5, fontWeight: 600, color: "var(--fg-2)", fontFamily: "var(--font-sans)" }}>notification settings</button>
          </div>
        )}
        {menu === "avatar" && (
          <div style={{ position: "absolute", top: 56, right: 32, width: 240, zIndex: 42, background: "var(--bg-elevated)", border: "1px solid var(--border)", borderRadius: "var(--r-card)", boxShadow: "var(--shadow-3)", overflow: "hidden" }}>
            <div style={{ padding: "14px 16px", borderBottom: "1px solid var(--border-subtle)", display: "flex", alignItems: "center", gap: 11 }}>
              <Avatar user={currentUser} size={36} />
              <div style={{ minWidth: 0 }}><div style={{ fontSize: 13.5, fontWeight: 600 }}>{currentUser.name}</div><div className="ll-mono" style={{ fontSize: 10.5, color: "var(--fg-3)", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{currentUser.email}</div></div>
            </div>
            {[["settings", "settings", "profile"], ["type", "reading preferences", "reading"], ["sun", "appearance", "appearance"]].map(([ic, label, tab]) => (
              <button key={label} onClick={() => { close(); onNav?.("settings", tab); }} style={menuItemStyle}><Icon name={ic} size={15} style={{ color: "var(--fg-3)" }} />{label}</button>
            ))}
            <div style={{ height: 1, background: "var(--border-subtle)" }} />
            <button onClick={() => { close(); st.toast("signed out", "warn"); }} style={{ ...menuItemStyle, color: "var(--error-500)" }}><Icon name="log-out" size={15} />sign out</button>
          </div>
        )}
      </header>
      <main className="ll-scroll" style={{ flex: 1, minHeight: 0, background: "var(--bg-canvas)" }}>{children}</main>
    </div>
  );
}
const menuItemStyle = { display: "flex", alignItems: "center", gap: 11, width: "100%", textAlign: "left", padding: "10px 16px", background: "transparent", border: "none", cursor: "pointer", fontSize: 13, fontWeight: 500, color: "var(--fg-1)", fontFamily: "var(--font-sans)" };

// ── Mobile chrome ───────────────────────────────────────────────────────────
function MobileTopBar({ title, leading, trailing, large }) {
  if (large) return (
    <div style={{ padding: "6px 18px 12px", background: "var(--bg-canvas)" }}>
      <div style={{ display: "flex", alignItems: "center", gap: 8, height: 34 }}>{leading || <span style={{ width: 30 }} />}<div style={{ flex: 1 }} />{trailing}</div>
      <div className="ll-display" style={{ fontSize: 28, color: "var(--fg-1)", marginTop: 4 }}>{title}</div>
    </div>
  );
  return (
    <div style={{ padding: "6px 12px", background: "var(--bg-canvas)", borderBottom: "1px solid var(--border-subtle)" }}>
      <div style={{ display: "flex", alignItems: "center", gap: 8, height: 36 }}>
        {leading || <span style={{ width: 30 }} />}
        <div style={{ flex: 1, textAlign: "center", fontSize: 14, fontWeight: 600, color: "var(--fg-1)" }}>{title}</div>
        {trailing || <span style={{ width: 30 }} />}
      </div>
    </div>
  );
}

function MobileTabBar({ active, onNav }) {
  const tabs = [
    { id: "browse", label: "browse", icon: "library" },
    { id: "shelf", label: "shelf", icon: "book-marked" },
    { id: "loans", label: "loans", icon: "swap" },
    { id: "recs", label: "for you", icon: "sparkles" },
  ];
  return (
    <div style={{ display: "flex", justifyContent: "space-around", alignItems: "center", padding: "6px 8px 24px", background: "var(--bg-sidebar)", borderTop: "1px solid var(--border-subtle)" }}>
      {tabs.map((t) => {
        const on = active === t.id;
        return (
          <button key={t.id} onClick={() => onNav?.(t.id)} style={{ display: "flex", flexDirection: "column", alignItems: "center", gap: 3, padding: "5px 12px", color: on ? "var(--accent)" : "var(--fg-3)", background: "transparent", border: "none", cursor: "pointer", fontSize: 10, fontWeight: 600, fontFamily: "var(--font-sans)" }}>
            <Icon name={t.icon} size={22} strokeWidth={on ? 2 : 1.6} />
            {t.label}
          </button>
        );
      })}
    </div>
  );
}

const mobileIconBtn = { width: 32, height: 32, borderRadius: 999, background: "var(--bg-card)", border: "1px solid var(--border-subtle)", color: "var(--fg-2)", display: "grid", placeItems: "center", cursor: "pointer" };

Object.assign(window, { AdminShell, UserShell, DeployBadge, MobileTopBar, MobileTabBar, mobileIconBtn });
