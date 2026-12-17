// ops.jsx — operational primitives, forked from the Dispatch Room design system
// (job queue rows, status pills with the live pulse, connection cards, stat rails).
// Used by the sync, storage, import/export and observability screens.

// section header used inside content panes
const OpHeader = ({ title, subtitle, actions, eyebrow }) => (
  <div style={{ display: "flex", alignItems: "flex-end", justifyContent: "space-between", gap: 16, marginBottom: 20 }}>
    <div>
      {eyebrow && <div className="ll-eyebrow" style={{ marginBottom: 8 }}>{eyebrow}</div>}
      <h1 className="ll-display" style={{ fontSize: 32, margin: 0, color: "var(--fg-1)" }}>{title}</h1>
      {subtitle && <div className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)", marginTop: 8 }}>{subtitle}</div>}
    </div>
    {actions && <div style={{ display: "flex", gap: 8, alignItems: "center" }}>{actions}</div>}
  </div>
);

// job/sync state pill with the red pulse on in-flight states
const JobPill = ({ state, attempt }) => {
  const cfg = {
    queued: { tone: "info", label: "queued" },
    syncing: { tone: "signal", label: "syncing", live: true },
    publishing: { tone: "signal", label: "publishing", live: true },
    fulfilled: { tone: "ok", label: "fulfilled" },
    ready: { tone: "ok", label: "ready" },
    failed: { tone: "error", label: `failed${attempt ? " · " + attempt : ""}`, dot: true },
    retrying: { tone: "warn", label: "retrying", live: true },
    canceled: { tone: "neutral", label: "canceled", dot: true },
  }[state] || { tone: "neutral", label: state, dot: true };
  return <Pill tone={cfg.tone} size="sm" live={cfg.live} dot={cfg.dot}>{cfg.label}</Pill>;
};

// a single sync job row (timestamp · subject · kind · state · id)
const JobRow = ({ job, onRetry, last }) => {
  const book = job.bookId ? BOOKS.find((b) => b.id === job.bookId) : null;
  const user = job.userId ? USERS.find((u) => u.id === job.userId) : null;
  const [d, t] = (job.at || "").split(" ");
  return (
    <div style={{ display: "grid", gridTemplateColumns: "92px 1fr 110px 130px 90px", gap: 14, alignItems: "center", padding: "12px 20px", borderBottom: last ? "none" : "1px solid var(--border-subtle)" }}
      onMouseOver={(e) => (e.currentTarget.style.background = "var(--bg-hover)")} onMouseOut={(e) => (e.currentTarget.style.background = "transparent")}>
      <div className="ll-mono" style={{ fontSize: 11, color: "var(--fg-3)" }}>
        <div style={{ color: "var(--fg-2)" }}>{d?.slice(5)}</div>
        <div>{t}</div>
      </div>
      <div style={{ minWidth: 0 }}>
        <div style={{ fontSize: 13, fontWeight: 600, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
          {book ? book.title : job.kind === "reconcile" ? "catalogue reconcile" : "metadata refresh"}
        </div>
        <div className="ll-mono" style={{ fontSize: 10.5, color: "var(--fg-3)", marginTop: 2 }}>
          {job.kind}{job.format ? " · " + job.format : ""}{user ? " · " + user.name.split(" ")[0].toLowerCase() : ""}
          {job.error ? <span style={{ color: "var(--error-500)" }}> · {job.error}</span> : null}
        </div>
      </div>
      <span className="ll-mono" style={{ fontSize: 11, color: "var(--fg-3)" }}>{job.ms ? job.ms + "ms" : job.state === "syncing" ? "…" : "—"}</span>
      <JobPill state={job.state} attempt={job.attempt} />
      <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, alignItems: "center" }}>
        {job.state === "failed"
          ? <Button size="sm" variant="secondary" onClick={() => onRetry?.(job.id)}>retry</Button>
          : <span className="ll-mono" style={{ fontSize: 10, color: "var(--fg-4)" }}>{job.id}</span>}
      </div>
    </div>
  );
};

const JobTableHead = () => (
  <div style={{ display: "grid", gridTemplateColumns: "92px 1fr 110px 130px 90px", gap: 14, padding: "10px 20px", borderBottom: "1px solid var(--border-subtle)", background: "var(--bg-tint)" }}>
    <span className="ll-eyebrow">when</span>
    <span className="ll-eyebrow">subject</span>
    <span className="ll-eyebrow">latency</span>
    <span className="ll-eyebrow">state</span>
    <span className="ll-eyebrow" style={{ textAlign: "right" }}>id</span>
  </div>
);

// connection card — for the sync engine, S3, and import providers
const ConnectionCard = ({ glyph, glyphBg, title, sub, state = "connected", rows = [], actions, note }) => {
  const stateCfg = {
    connected: { tone: "ok", label: "connected" },
    degraded: { tone: "warn", label: "degraded" },
    failed: { tone: "error", label: "needs re-auth" },
    available: { tone: "neutral", label: "available" },
  }[state] || { tone: "neutral", label: state };
  return (
    <Card padding={0} style={{ overflow: "hidden" }}>
      <div style={{ display: "flex", alignItems: "center", gap: 14, padding: "16px 18px", borderBottom: rows.length ? "1px solid var(--border-subtle)" : "none" }}>
        <div style={{ width: 40, height: 40, borderRadius: "var(--r-chip)", background: glyphBg, color: "#fff", display: "grid", placeItems: "center", fontFamily: "var(--font-mono)", fontSize: 13, fontWeight: 700, flex: "0 0 40px" }}>{glyph}</div>
        <div style={{ flex: 1, minWidth: 0 }}>
          <div style={{ fontSize: 14.5, fontWeight: 600 }}>{title}</div>
          <div className="ll-mono" style={{ fontSize: 11, color: "var(--fg-3)", marginTop: 2, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{sub}</div>
        </div>
        <Pill tone={stateCfg.tone} size="sm" dot live={state === "degraded"}>{stateCfg.label}</Pill>
      </div>
      {rows.length > 0 && (
        <div style={{ padding: "10px 18px", display: "grid", gridTemplateColumns: "1fr 1fr", gap: "2px 24px" }}>
          {rows.map(([k, v], i) => (
            <div key={i} style={{ display: "flex", justifyContent: "space-between", gap: 10, padding: "4px 0" }}>
              <span className="ll-eyebrow" style={{ textTransform: "none", letterSpacing: 0, fontFamily: "var(--font-sans)", fontSize: 12, color: "var(--fg-3)" }}>{k}</span>
              <span className="ll-mono" style={{ fontSize: 11.5, color: "var(--fg-1)" }}>{v}</span>
            </div>
          ))}
        </div>
      )}
      {(actions || note) && (
        <div style={{ display: "flex", alignItems: "center", gap: 10, padding: "12px 18px", borderTop: "1px solid var(--border-subtle)", background: "var(--bg-tint)" }}>
          {note && <span style={{ fontSize: 11.5, color: "var(--fg-3)", flex: 1 }}>{note}</span>}
          {!note && <span style={{ flex: 1 }} />}
          {actions}
        </div>
      )}
    </Card>
  );
};

// horizontal stat rail (KPI chips)
const StatRail = ({ stats }) => (
  <div style={{ display: "grid", gridTemplateColumns: `repeat(${stats.length}, 1fr)`, gap: 14 }}>
    {stats.map((s, i) => (
      <Card key={i} padding={18}>
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", marginBottom: 12 }}>
          <span className="ll-eyebrow">{s.label}</span>
          {s.icon && <div style={{ width: 26, height: 26, borderRadius: 6, background: "var(--bg-tint)", color: s.tone ? `var(--${s.tone}-500)` : "var(--fg-2)", display: "grid", placeItems: "center" }}><Icon name={s.icon} size={14} /></div>}
        </div>
        <div className="ll-mono" style={{ fontSize: 28, fontWeight: 600, color: "var(--fg-1)", letterSpacing: "-0.02em", lineHeight: 1 }}>{s.value}</div>
        <div style={{ fontSize: 11.5, color: "var(--fg-3)", marginTop: 7 }}>{s.trend}</div>
      </Card>
    ))}
  </div>
);

const Progress = ({ value, tone = "accent", height = 6 }) => (
  <div style={{ height, background: "var(--bg-tint)", borderRadius: 999, overflow: "hidden" }}>
    <div style={{ width: `${Math.round(value * 100)}%`, height: "100%", background: tone === "accent" ? "var(--accent)" : `var(--${tone}-500)`, borderRadius: 999, transition: "width var(--dur-slow) var(--ease-out)" }} />
  </div>
);

// modal / sheet
const Modal = ({ open, onClose, children, width = 520, title, eyebrow }) => {
  if (!open) return null;
  return (
    <div onClick={onClose} style={{ position: "absolute", inset: 0, zIndex: 200, background: "var(--bg-overlay)", backdropFilter: "blur(3px)", display: "grid", placeItems: "center", padding: 24, animation: "ll-fade-in 160ms ease both" }}>
      <div onClick={(e) => e.stopPropagation()} style={{ width, maxWidth: "100%", maxHeight: "100%", overflow: "auto", background: "var(--bg-card)", border: "1px solid var(--border)", borderRadius: "var(--r-card)", boxShadow: "var(--shadow-3)", animation: "ll-fade-up 200ms var(--ease-out) both" }} className="ll-scroll">
        {title && (
          <div style={{ display: "flex", alignItems: "flex-start", justifyContent: "space-between", padding: "20px 22px 14px", borderBottom: "1px solid var(--border-subtle)" }}>
            <div>
              {eyebrow && <div className="ll-eyebrow" style={{ marginBottom: 6 }}>{eyebrow}</div>}
              <h2 className="ll-heading" style={{ fontSize: 20, margin: 0 }}>{title}</h2>
            </div>
            <button onClick={onClose} style={{ background: "transparent", border: "none", color: "var(--fg-3)", cursor: "pointer", padding: 4 }}><Icon name="x" size={18} /></button>
          </div>
        )}
        {children}
      </div>
    </div>
  );
};

// inline empty state
const EmptyState = ({ icon, title, body, action }) => (
  <div style={{ textAlign: "center", padding: "48px 24px", color: "var(--fg-3)" }}>
    {icon && <div style={{ display: "inline-flex", padding: 14, background: "var(--bg-tint)", borderRadius: 14, marginBottom: 14, color: "var(--fg-3)" }}><Icon name={icon} size={24} /></div>}
    <div style={{ fontSize: 15, fontWeight: 600, color: "var(--fg-2)", marginBottom: 4 }}>{title}</div>
    {body && <div style={{ fontSize: 13, maxWidth: 320, margin: "0 auto 16px" }}>{body}</div>}
    {action}
  </div>
);

Object.assign(window, { OpHeader, JobPill, JobRow, JobTableHead, ConnectionCard, StatRail, Progress, Modal, EmptyState });
