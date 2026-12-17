// user-settings.jsx — patron settings: profile, appearance (shared theme system),
// reading defaults, notifications, devices.

const U_THEMES = [
  ["warm", "warm", "library cream & leather", ["#faf1dd", "#9a5224", "#3b2618"]],
  ["paper", "paper", "clean, near-white", ["#ffffff", "#9a5224", "#2b1f14"]],
  ["dusk", "dusk", "warm dark", ["#1f1812", "#c4742f", "#f3e6cf"]],
  ["dispatch", "dispatch", "operational · signal red", ["#131312", "#ff4023", "#ffffff"]],
];
const U_ACCENTS = ["#9a5224", "#1f5d8e", "#3a5d3a", "#7a3a8a", "#155e63", "#a23b2c"];

function USettingRow({ title, body, children }) {
  return (
    <div style={{ display: "flex", alignItems: "center", gap: 16, padding: "15px 0", borderBottom: "1px solid var(--border-subtle)" }}>
      <div style={{ flex: 1 }}>
        <div style={{ fontSize: 13.5, fontWeight: 600 }}>{title}</div>
        {body && <div style={{ fontSize: 12.5, color: "var(--fg-3)", marginTop: 2, maxWidth: 420 }}>{body}</div>}
      </div>
      {children}
    </div>
  );
}

function UserSettings({ nav, initialTab }) {
  const st = useStore();
  const cfg = window.useAppCfg();
  const [tab, setTab] = React.useState(initialTab || "profile");
  const tabs = [["profile", "profile"], ["appearance", "appearance"], ["reading", "reading"], ["notifications", "notifications"], ["devices", "devices"]];

  return (
    <div className="ll-anim-in" style={{ padding: "28px 36px 56px", maxWidth: 1000, margin: "0 auto" }}>
      <div className="ll-eyebrow">account</div>
      <h1 className="ll-display" style={{ fontSize: 38, margin: "6px 0 28px" }}>settings</h1>
      <div style={{ display: "grid", gridTemplateColumns: "190px 1fr", gap: 32, alignItems: "start" }}>
        <div style={{ display: "flex", flexDirection: "column", gap: 2, position: "sticky", top: 0 }}>
          {tabs.map(([id, label]) => {
            const on = tab === id;
            return <button key={id} onClick={() => setTab(id)} style={{ textAlign: "left", padding: "9px 12px", borderRadius: "var(--r-control)", border: "none", cursor: "pointer", background: on ? "var(--bg-selected)" : "transparent", color: on ? "var(--fg-1)" : "var(--fg-2)", fontWeight: on ? 600 : 500, fontSize: 13, borderLeft: on ? "2px solid var(--accent)" : "2px solid transparent", fontFamily: "var(--font-sans)" }}>{label}</button>;
          })}
        </div>
        <div style={{ maxWidth: 600 }}>
          {tab === "profile" && <SettingsProfile st={st} nav={nav} />}
          {tab === "appearance" && <SettingsAppearancePatron cfg={cfg} />}
          {tab === "reading" && <SettingsReading st={st} />}
          {tab === "notifications" && <SettingsNotifications st={st} />}
          {tab === "devices" && <SettingsDevices st={st} />}
        </div>
      </div>
    </div>
  );
}

function SettingsProfile({ st, nav }) {
  const u = USERS[2];
  const mine = st.loansFor(CURRENT_PATRON);
  return (
    <Card padding={24}>
      <div style={{ display: "flex", alignItems: "center", gap: 16, marginBottom: 20 }}>
        <Avatar user={u} size={56} style={{ fontSize: 22 }} />
        <div style={{ flex: 1 }}>
          <div style={{ fontSize: 19, fontWeight: 600 }}>{u.name}</div>
          <div className="ll-mono" style={{ fontSize: 12.5, color: "var(--fg-3)" }}>{u.email}</div>
        </div>
        <Pill tone="neutral">member</Pill>
      </div>
      <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr 1fr", gap: 12, marginBottom: 20 }}>
        {[["loans active", `${mine.length} / ${st.settings.maxConcurrentLoans}`], ["member since", "mar 2024"], ["books read", "23"]].map(([l, v]) => (
          <div key={l} style={{ padding: 14, background: "var(--bg-tint)", borderRadius: "var(--r-control)" }}>
            <div className="ll-mono" style={{ fontSize: 18, fontWeight: 600 }}>{v}</div>
            <div style={{ fontSize: 11, color: "var(--fg-3)", marginTop: 2 }}>{l}</div>
          </div>
        ))}
      </div>
      <USettingRow title="display name" body="shown to teammates on reviews and shared shelves."><Button size="sm" variant="secondary" onClick={() => st.toast("edit name (stub)", "info")}>edit</Button></USettingRow>
      <USettingRow title="google account" body="signed in via the Ambiguous Workspace."><span className="ll-mono" style={{ fontSize: 12, color: "var(--fg-2)" }}>SSO</span></USettingRow>
      <USettingRow title="sign out"><Button size="sm" variant="danger" onClick={() => st.toast("signed out", "warn")}>sign out</Button></USettingRow>
    </Card>
  );
}

function SettingsAppearancePatron({ cfg }) {
  const lockedAccent = cfg.theme === "dispatch";
  return (
    <Card padding={24}>
      <div className="ll-heading" style={{ fontSize: 18, marginBottom: 4 }}>appearance</div>
      <p style={{ fontSize: 13, color: "var(--fg-3)", marginBottom: 16 }}>your personal theme for the web and mobile apps. it doesn't change what admins see.</p>
      <div className="ll-eyebrow" style={{ marginBottom: 10 }}>theme</div>
      <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 10, marginBottom: 22 }}>
        {U_THEMES.map(([id, label, sub, sw]) => {
          const on = cfg.theme === id;
          return (
            <button key={id} onClick={() => cfg.setTweak("theme", id)} style={{ display: "flex", alignItems: "center", gap: 12, padding: 12, borderRadius: "var(--r-card)", cursor: "pointer", textAlign: "left", background: on ? "var(--bg-selected)" : "var(--bg-elevated)", border: `1.5px solid ${on ? "var(--accent)" : "var(--border)"}`, fontFamily: "var(--font-sans)" }}>
              <div style={{ display: "flex", flexDirection: "column", width: 34, height: 34, borderRadius: 7, overflow: "hidden", flex: "0 0 34px", border: "1px solid var(--border-subtle)" }}>{sw.map((c, i) => <div key={i} style={{ flex: 1, background: c }} />)}</div>
              <div style={{ flex: 1 }}>
                <div style={{ fontSize: 13.5, fontWeight: 600, display: "flex", alignItems: "center", gap: 6 }}>{label}{id === "dispatch" && <Pill tone="signal" size="sm">DS</Pill>}</div>
                <div style={{ fontSize: 11.5, color: "var(--fg-3)" }}>{sub}</div>
              </div>
              {on && <Icon name="check" size={16} style={{ color: "var(--accent)" }} />}
            </button>
          );
        })}
      </div>
      <div className="ll-eyebrow" style={{ marginBottom: 10 }}>accent {lockedAccent && <span style={{ textTransform: "none", letterSpacing: 0, color: "var(--fg-4)" }}>· locked on dispatch</span>}</div>
      <div style={{ display: "flex", gap: 8, marginBottom: 22, opacity: lockedAccent ? 0.4 : 1, pointerEvents: lockedAccent ? "none" : "auto" }}>
        {U_ACCENTS.map((a) => <button key={a} onClick={() => cfg.setTweak("accent", a)} style={{ width: 34, height: 34, borderRadius: 999, background: a, border: cfg.accent === a ? "2px solid var(--fg-1)" : "2px solid transparent", boxShadow: "0 0 0 1px var(--border)", cursor: "pointer" }} />)}
      </div>
      <div className="ll-eyebrow" style={{ marginBottom: 10 }}>density</div>
      <Segmented value={cfg.density} onChange={(v) => cfg.setTweak("density", v)} options={[{ value: "compact", label: "compact" }, { value: "comfortable", label: "comfortable" }, { value: "spacious", label: "spacious" }]} />
    </Card>
  );
}

function SettingsReading({ st }) {
  const rp = st.prefs.reader;
  const th = READER_THEMES[rp.theme] || READER_THEMES.paper;
  return (
    <Card padding={24}>
      <div className="ll-heading" style={{ fontSize: 18, marginBottom: 4 }}>reading defaults</div>
      <p style={{ fontSize: 13, color: "var(--fg-3)", marginBottom: 16 }}>how new books open in the reader. you can always adjust mid-book.</p>

      {/* live preview */}
      <div style={{ borderRadius: "var(--r-card)", overflow: "hidden", border: "1px solid var(--border)", marginBottom: 20 }}>
        <div style={{ background: th.bg, color: th.fg, padding: "20px 22px", fontFamily: rp.font === "sans" ? "'Plus Jakarta Sans', sans-serif" : "'Newsreader', Georgia, serif" }}>
          <div style={{ fontSize: rp.size, lineHeight: rp.leading }}>She had learned long ago that waiting was its own kind of work, and she was good at it. The morning came in low over the water, gray and unhurried.</div>
        </div>
      </div>

      <USettingRow title="reader theme">
        <div style={{ display: "flex", gap: 6 }}>
          {[["paper", "sun"], ["sepia", "type"], ["night", "moon"]].map(([t, ic]) => (
            <button key={t} onClick={() => st.setReaderPref("theme", t)} title={t} style={{ width: 40, height: 30, borderRadius: 7, cursor: "pointer", border: `1.5px solid ${rp.theme === t ? "var(--accent)" : "var(--border)"}`, background: READER_THEMES[t].bg, color: READER_THEMES[t].fg, display: "grid", placeItems: "center" }}><Icon name={ic} size={14} /></button>
          ))}
        </div>
      </USettingRow>
      <USettingRow title="font"><Segmented value={rp.font} onChange={(v) => st.setReaderPref("font", v)} size="sm" options={[{ value: "serif", label: "serif" }, { value: "sans", label: "sans" }]} /></USettingRow>
      <USettingRow title="text size"><UStepper value={`${rp.size}px`} onDec={() => st.setReaderPref("size", Math.max(14, rp.size - 1))} onInc={() => st.setReaderPref("size", Math.min(28, rp.size + 1))} /></USettingRow>
      <USettingRow title="line spacing"><UStepper value={rp.leading.toFixed(1)} onDec={() => st.setReaderPref("leading", Math.max(1.3, +(rp.leading - 0.1).toFixed(1)))} onInc={() => st.setReaderPref("leading", Math.min(2.2, +(rp.leading + 0.1).toFixed(1)))} /></USettingRow>
    </Card>
  );
}

function SettingsNotifications({ st }) {
  const n = st.prefs.notifications;
  const rows = [
    ["dueReminders", "due-date reminders", `a nudge ${st.settings.reminderDays} days before a book is due`],
    ["holdReady", "hold & request ready", "when a digital copy you requested is delivered"],
    ["newArrivals", "new arrivals", "weekly digest of titles added to the shelf"],
    ["teamActivity", "teammate activity", "when a teammate reviews or recommends a book"],
  ];
  return (
    <Card padding={24}>
      <div className="ll-heading" style={{ fontSize: 18, marginBottom: 4 }}>notifications</div>
      <p style={{ fontSize: 13, color: "var(--fg-3)", marginBottom: 8 }}>delivered by email and Slack DM.</p>
      {rows.map(([k, title, body]) => <USettingRow key={k} title={title} body={body}><Toggle on={n[k]} onChange={(v) => st.setNotif(k, v)} /></USettingRow>)}
    </Card>
  );
}

function SettingsDevices({ st }) {
  const devices = [
    { name: "Kindle Paperwhite", kind: "e-reader · registered", icon: "book-open", last: "synced 2h ago", active: true },
    { name: "iPad · Priya", kind: "tablet · Lit Ledger app", icon: "smartphone", last: "synced yesterday", active: true },
    { name: "this browser", kind: "chrome · macOS", icon: "globe", last: "active now", active: true },
  ];
  return (
    <Card padding={24}>
      <div className="ll-heading" style={{ fontSize: 18, marginBottom: 4 }}>devices</div>
      <p style={{ fontSize: 13, color: "var(--fg-3)", marginBottom: 16 }}>where your downloads and reading position sync. up to 5 devices.</p>
      {devices.map((d, i) => (
        <div key={d.name} style={{ display: "flex", alignItems: "center", gap: 14, padding: "14px 0", borderBottom: i < devices.length - 1 ? "1px solid var(--border-subtle)" : "none" }}>
          <div style={{ width: 38, height: 38, borderRadius: "var(--r-chip)", background: "var(--bg-tint)", color: "var(--fg-2)", display: "grid", placeItems: "center", flex: "0 0 38px" }}><Icon name={d.icon} size={18} /></div>
          <div style={{ flex: 1 }}><div style={{ fontSize: 13.5, fontWeight: 600 }}>{d.name}</div><div className="ll-mono" style={{ fontSize: 11, color: "var(--fg-3)" }}>{d.kind} · {d.last}</div></div>
          <Button size="sm" variant="ghost" onClick={() => st.toast("device removed", "warn")}>remove</Button>
        </div>
      ))}
      <Button variant="secondary" size="sm" icon="plus" style={{ marginTop: 16 }} onClick={() => st.toast("pair a device · enter the code shown on it", "info")}>pair a device</Button>
    </Card>
  );
}

function UStepper({ value, onDec, onInc }) {
  return (
    <div style={{ display: "flex", alignItems: "center", border: "1px solid var(--border)", borderRadius: "var(--r-control)", overflow: "hidden", background: "var(--bg-elevated)" }}>
      <button onClick={onDec} style={{ width: 30, height: 32, border: "none", background: "transparent", color: "var(--fg-2)", cursor: "pointer", display: "grid", placeItems: "center" }}><Icon name="minus" size={14} /></button>
      <span className="ll-mono" style={{ minWidth: 52, textAlign: "center", fontSize: 12.5, fontWeight: 600 }}>{value}</span>
      <button onClick={onInc} style={{ width: 30, height: 32, border: "none", background: "transparent", color: "var(--fg-2)", cursor: "pointer", display: "grid", placeItems: "center" }}><Icon name="plus" size={14} /></button>
    </div>
  );
}

Object.assign(window, { UserSettings });
