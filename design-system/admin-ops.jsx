// admin-ops.jsx — the operational surfaces: ebook sync queue, cloud storage,
// import/export, and settings (library rules + appearance + deployment).
// These lean hardest on the Dispatch Room operational patterns.

// ── Ebook Sync ──────────────────────────────────────────────────────────────
function AdminSync({ nav }) {
  const st = useStore();
  const eng = SYNC_ENGINE;
  const failed = st.syncJobs.filter((j) => j.state === "failed").length;
  return (
    <div className="ll-anim-in">
      <OpHeader title="ebook sync" eyebrow="third-party fulfillment engine"
        subtitle={`${eng.name} · ${eng.protocol} · every ${st.settings.syncIntervalMin}m`}
        actions={<>
          {failed > 0 && <Button variant="secondary" onClick={() => st.syncJobs.filter(j => j.state === "failed").forEach(j => st.retryJob(j.id))}>retry failed · {failed}</Button>}
          <Button variant="secondary" icon="pause" onClick={() => st.toast("sync paused", "warn")}>pause</Button>
          <Button variant="primary" icon="sync" onClick={st.syncNow}>sync now</Button>
        </>} />

      <div style={{ display: "grid", gridTemplateColumns: "1.3fr 1fr", gap: 16, marginBottom: 16 }}>
        <ConnectionCard
          glyph="TH" glyphBg="var(--accent)" title={eng.name} sub={eng.endpoint}
          state={st.settings.syncEngineConnected ? "connected" : "failed"}
          rows={[["protocol", eng.protocol], ["region", eng.region], ["credential", "kms · encrypted"], ["last sync", "14:31 pt"]]}
          note="licenses, holds and returns reconcile through this engine."
          actions={<Button size="sm" variant="secondary" onClick={() => st.toast("opened engine config", "info")}>configure</Button>}
        />
        <div style={{ display: "grid", gridTemplateRows: "1fr 1fr", gap: 16 }}>
          <Card padding={18}>
            <div className="ll-eyebrow" style={{ marginBottom: 10 }}>this hour</div>
            <div style={{ display: "flex", gap: 22 }}>
              {[["fulfilled", st.syncJobs.filter(j => j.state === "fulfilled").length, "ok"], ["in flight", st.activeSyncCount(), "info"], ["failed", failed, failed ? "error" : "neutral"]].map(([l, v, t]) => (
                <div key={l}><div className="ll-mono" style={{ fontSize: 24, fontWeight: 600, color: `var(--${t === "neutral" ? "fg-2" : t + "-500"})` }}>{v}</div><div style={{ fontSize: 11, color: "var(--fg-3)" }}>{l}</div></div>
              ))}
            </div>
          </Card>
          <Card padding={18}>
            <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
              <div><div className="ll-eyebrow" style={{ marginBottom: 6 }}>auto-fulfill on approve</div><div style={{ fontSize: 12.5, color: "var(--fg-2)" }}>skip the queue for approved requests</div></div>
              <Toggle on={st.settings.digitalAutoApprove} onChange={(v) => st.setSetting("digitalAutoApprove", v)} />
            </div>
          </Card>
        </div>
      </div>

      <div className="ll-eyebrow" style={{ marginBottom: 10, display: "flex", alignItems: "center", gap: 8 }}>
        job queue {st.activeSyncCount() > 0 && <span className="ll-led" style={{ width: 6, height: 6 }} />}
      </div>
      <Card padding={0}>
        <JobTableHead />
        {st.syncJobs.map((j, i) => <JobRow key={j.id} job={j} onRetry={st.retryJob} last={i === st.syncJobs.length - 1} />)}
      </Card>
    </div>
  );
}

// ── Cloud Storage (AWS S3 aware) ────────────────────────────────────────────
function AdminStorage({ nav }) {
  const st = useStore();
  const backend = STORAGE_BACKENDS[st.settings.storageBackend];
  const onAws = st.settings.deployTarget === "aws";
  const usingS3 = st.settings.storageBackend === "s3";
  return (
    <div className="ll-anim-in">
      <OpHeader title="storage" eyebrow="asset backend · epub · pdf · covers"
        subtitle={`${backend.label} · ${backend.sub}`}
        actions={<Button variant="secondary" icon="external" onClick={() => st.toast("opened cloud console", "info")}>cloud console</Button>} />

      {/* smart deploy hint */}
      {onAws && !usingS3 && (
        <Card padding={16} style={{ marginBottom: 16, background: "var(--info-bg)", border: "1px solid var(--info-500)", display: "flex", alignItems: "center", gap: 14 }}>
          <div style={{ width: 36, height: 36, borderRadius: "var(--r-chip)", background: "var(--bg-card)", color: "var(--p-aws)", display: "grid", placeItems: "center", flex: "0 0 36px" }}><Icon name="cloud" size={18} /></div>
          <div style={{ flex: 1, fontSize: 13, color: "var(--fg-1)" }}>
            <strong>running on AWS.</strong> <span style={{ color: "var(--fg-2)" }}>detected an IAM role with S3 access. moving assets to S3 gives you versioning, KMS encryption, and CloudFront delivery.</span>
          </div>
          <Button variant="primary" size="sm" onClick={() => st.setStorageBackend("s3")}>switch to S3</Button>
        </Card>
      )}
      {onAws && usingS3 && (
        <Card padding={14} style={{ marginBottom: 16, display: "flex", alignItems: "center", gap: 12, background: "var(--bg-tint)" }}>
          <Icon name="shield" size={16} style={{ color: "var(--ok-500)" }} />
          <span style={{ fontSize: 12.5, color: "var(--fg-2)" }}>configured for this deployment — assets in <span className="ll-mono" style={{ color: "var(--fg-1)" }}>s3://litledger-prod-assets</span>, encrypted with <span className="ll-mono" style={{ color: "var(--fg-1)" }}>SSE-KMS</span>.</span>
        </Card>
      )}

      {/* backend selector */}
      <div style={{ display: "flex", alignItems: "center", gap: 12, marginBottom: 16 }}>
        <span className="ll-eyebrow">backend</span>
        <Segmented value={st.settings.storageBackend} onChange={(v) => st.setStorageBackend(v)}
          options={[{ value: "local", label: "local disk" }, { value: "s3", label: "AWS S3" }, { value: "s3compat", label: "S3-compatible" }]} />
        <span style={{ flex: 1 }} />
        <Pill tone="ok" size="sm" dot>healthy</Pill>
      </div>

      <div style={{ display: "grid", gridTemplateColumns: "1.2fr 1fr", gap: 16 }}>
        <ConnectionCard
          glyph={usingS3 ? "S3" : st.settings.storageBackend === "local" ? "FS" : "R2"}
          glyphBg={usingS3 ? "var(--p-s3)" : st.settings.storageBackend === "local" ? "var(--fg-3)" : "var(--p-openlibrary)"}
          title={backend.label} sub={backend.sub} state="connected"
          rows={backend.fields} note={backend.note}
          actions={<><Button size="sm" variant="ghost" onClick={() => st.toast("test passed · 41ms", "ok")}>test</Button><Button size="sm" variant="secondary" onClick={() => st.toast("edit credentials (stub)", "info")}>credentials</Button></>}
        />
        <Card padding={20}>
          <div className="ll-eyebrow" style={{ marginBottom: 14 }}>what's stored · 31.5 GB</div>
          <div style={{ display: "flex", flexDirection: "column", gap: 14 }}>
            {ASSET_BREAKDOWN.map((a) => (
              <div key={a.label}>
                <div style={{ display: "flex", justifyContent: "space-between", marginBottom: 5 }}>
                  <span style={{ fontSize: 12.5, fontWeight: 600 }}>{a.label}</span>
                  <span className="ll-mono" style={{ fontSize: 11.5, color: "var(--fg-3)" }}>{a.count} · {a.size}</span>
                </div>
                <div style={{ height: 5, background: "var(--bg-tint)", borderRadius: 999, overflow: "hidden" }}>
                  <div style={{ width: a.label.includes("epub") ? "68%" : a.label.includes("cover") ? "22%" : "26%", height: "100%", background: a.color, borderRadius: 999 }} />
                </div>
              </div>
            ))}
          </div>
          <div style={{ marginTop: 16, paddingTop: 14, borderTop: "1px solid var(--border-subtle)" }}>
            <KV label="nightly backup" value="02:00 pt · 30-day retention" />
            <KV label="encryption" value={usingS3 ? "SSE-KMS" : st.settings.storageBackend === "local" ? "at-rest (luks)" : "SSE-C"} mono />
            <KV label="cdn" value={usingS3 ? "CloudFront" : "—"} mono />
          </div>
        </Card>
      </div>
    </div>
  );
}

// ── Import / Export ─────────────────────────────────────────────────────────
function AdminImportExport({ nav }) {
  const st = useStore();
  const [tab, setTab] = React.useState("import");
  return (
    <div className="ll-anim-in">
      <OpHeader title="import / export" eyebrow="catalogue interchange"
        subtitle="library services + raw formats"
        actions={<Segmented value={tab} onChange={setTab} options={[{ value: "import", label: "import", icon: "upload" }, { value: "export", label: "export", icon: "download" }]} />} />

      {tab === "import" ? (
        <>
          <div className="ll-eyebrow" style={{ marginBottom: 10 }}>connected services</div>
          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 14, marginBottom: 26 }}>
            {PROVIDERS.map((p) => (
              <ConnectionCard key={p.id} glyph={p.glyph} glyphBg={`var(${p.colorVar})`} title={p.label} sub={p.formats} state={p.state}
                rows={[["last", p.last]]}
                actions={p.state === "connected"
                  ? <><Button size="sm" variant="ghost" onClick={() => st.toast(`${p.label} disconnected`, "warn")}>disconnect</Button><Button size="sm" variant="primary" onClick={() => st.runImport(p.id)}>import now</Button></>
                  : <Button size="sm" variant="secondary" icon="link" onClick={() => st.toast(`connect ${p.label} (oauth)`, "info")}>connect</Button>} />
            ))}
          </div>

          <div className="ll-eyebrow" style={{ marginBottom: 10 }}>raw upload</div>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(3, 1fr)", gap: 14 }}>
            {RAW_FORMATS.map((f) => (
              <Card key={f.id} padding={20} hoverable onClick={() => st.toast(`upload ${f.label} (file picker)`, "info")} style={{ cursor: "pointer", textAlign: "center", borderStyle: "dashed", borderColor: "var(--border-strong)" }}>
                <div style={{ display: "inline-flex", padding: 12, background: "var(--bg-tint)", borderRadius: 12, color: "var(--accent)", marginBottom: 12 }}><Icon name={f.id === "sqlite" ? "database" : "file"} size={22} /></div>
                <div style={{ fontSize: 15, fontWeight: 700 }}>{f.label}</div>
                <div style={{ fontSize: 12, color: "var(--fg-3)", marginTop: 4 }}>{f.sub}</div>
                <Button size="sm" variant="secondary" icon="upload" style={{ marginTop: 14 }}>choose file</Button>
              </Card>
            ))}
          </div>
        </>
      ) : (
        <>
          <Card padding={22} style={{ marginBottom: 16 }}>
            <div style={{ display: "flex", alignItems: "center", gap: 16 }}>
              <div style={{ width: 44, height: 44, borderRadius: "var(--r-chip)", background: "var(--accent-soft)", color: "var(--accent)", display: "grid", placeItems: "center" }}><Icon name="download" size={22} /></div>
              <div style={{ flex: 1 }}>
                <div style={{ fontSize: 15, fontWeight: 600 }}>export the whole catalogue</div>
                <div className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)", marginTop: 2 }}>3,247 titles · 4,891 copies · incl. loans & licenses</div>
              </div>
            </div>
            <div style={{ display: "flex", gap: 8, marginTop: 18, flexWrap: "wrap" }}>
              {[["CSV", "file"], ["JSON", "file"], ["SQLite .db", "database"], ["LibraryThing TSV", "external"], ["Calibre OPDS", "external"], ["MARC21", "file"]].map(([label, icon]) => (
                <Button key={label} variant="secondary" size="md" icon={icon} onClick={() => st.toast(`exporting ${label}…`, "info")}>{label}</Button>
              ))}
            </div>
          </Card>
          <Card padding={20}>
            <div className="ll-eyebrow" style={{ marginBottom: 12 }}>scheduled exports</div>
            <KV label="nightly JSON → S3" value="enabled · 02:30 pt" />
            <KV label="weekly SQLite snapshot" value="enabled · sun 03:00 pt" />
            <KV label="LibraryThing mirror" value="off" valueColor="var(--fg-3)" />
          </Card>
        </>
      )}
    </div>
  );
}

// ── Settings ────────────────────────────────────────────────────────────────
function AdminSettings({ route, nav }) {
  const st = useStore();
  const cfg = window.useAppCfg();
  const tab = route.tab || "library";
  const tabs = [["library", "library"], ["appearance", "appearance"], ["deployment", "deployment"], ["account", "account"]];
  return (
    <div className="ll-anim-in">
      <OpHeader title="settings" subtitle="library rules · appearance · deployment" />
      <div style={{ display: "grid", gridTemplateColumns: "180px 1fr", gap: 28, alignItems: "start" }}>
        <div style={{ display: "flex", flexDirection: "column", gap: 2, position: "sticky", top: 0 }}>
          {tabs.map(([id, label]) => {
            const on = tab === id;
            return <button key={id} onClick={() => nav("settings", id)} style={{ textAlign: "left", padding: "9px 12px", borderRadius: "var(--r-control)", border: "none", cursor: "pointer", background: on ? "var(--bg-selected)" : "transparent", color: on ? "var(--fg-1)" : "var(--fg-2)", fontWeight: on ? 600 : 500, fontSize: 13, borderLeft: on ? "2px solid var(--accent)" : "2px solid transparent", fontFamily: "var(--font-sans)" }}>{label}</button>;
          })}
        </div>
        <div style={{ maxWidth: 640 }}>
          {tab === "library" && <SettingsLibrary st={st} nav={nav} />}
          {tab === "appearance" && <SettingsAppearance cfg={cfg} />}
          {tab === "deployment" && <SettingsDeployment st={st} nav={nav} />}
          {tab === "account" && <EmptyState icon="users" title="account & SSO" body="Google Workspace SSO, restricted to @theambiguous.co. (stub)" />}
        </div>
      </div>
    </div>
  );
}

function SettingRow({ title, body, children }) {
  return (
    <div style={{ display: "flex", alignItems: "center", gap: 16, padding: "16px 0", borderBottom: "1px solid var(--border-subtle)" }}>
      <div style={{ flex: 1 }}>
        <div style={{ fontSize: 13.5, fontWeight: 600 }}>{title}</div>
        {body && <div style={{ fontSize: 12.5, color: "var(--fg-3)", marginTop: 2, maxWidth: 380 }}>{body}</div>}
      </div>
      {children}
    </div>
  );
}

function Stepper({ value, onChange, min = 1, max = 99, unit }) {
  return (
    <div style={{ display: "flex", alignItems: "center", gap: 0, border: "1px solid var(--border)", borderRadius: "var(--r-control)", overflow: "hidden", background: "var(--bg-elevated)" }}>
      <button onClick={() => onChange(Math.max(min, value - 1))} style={{ width: 30, height: 32, border: "none", background: "transparent", color: "var(--fg-2)", cursor: "pointer", fontSize: 16 }}>−</button>
      <span className="ll-mono" style={{ minWidth: 54, textAlign: "center", fontSize: 13, fontWeight: 600 }}>{value}{unit ? ` ${unit}` : ""}</span>
      <button onClick={() => onChange(Math.min(max, value + 1))} style={{ width: 30, height: 32, border: "none", background: "transparent", color: "var(--fg-2)", cursor: "pointer", fontSize: 16 }}>+</button>
    </div>
  );
}

function SettingsLibrary({ st, nav }) {
  const s = st.settings;
  return (
    <Card padding={24}>
      <div className="ll-heading" style={{ fontSize: 18, marginBottom: 4 }}>library rules</div>
      <p style={{ fontSize: 13, color: "var(--fg-3)", marginBottom: 8 }}>these govern what patrons can do across web and mobile.</p>
      <SettingRow title="patron requests" body="let patrons request digital copies when none are available. coordinates with the ebook sync engine. turning this off hides all request actions in the patron and mobile apps.">
        <Toggle on={s.requestsEnabled} onChange={(v) => st.setSetting("requestsEnabled", v)} />
      </SettingRow>
      {s.requestsEnabled && (
        <SettingRow title="auto-approve digital" body="dispatch a fulfill job the moment a request comes in, no human review.">
          <Toggle on={s.digitalAutoApprove} onChange={(v) => st.setSetting("digitalAutoApprove", v)} />
        </SettingRow>
      )}
      <SettingRow title="physical loan length"><Stepper value={s.physicalLoanDays} onChange={(v) => st.setSetting("physicalLoanDays", v)} unit="d" max={90} /></SettingRow>
      <SettingRow title="digital loan length"><Stepper value={s.digitalLoanDays} onChange={(v) => st.setSetting("digitalLoanDays", v)} unit="d" max={90} /></SettingRow>
      <SettingRow title="max concurrent loans" body="physical and digital combined, per patron."><Stepper value={s.maxConcurrentLoans} onChange={(v) => st.setSetting("maxConcurrentLoans", v)} max={20} /></SettingRow>
      <SettingRow title="allow renewals" body="one renewal if nobody is waiting."><Toggle on={s.allowRenewals} onChange={(v) => st.setSetting("allowRenewals", v)} /></SettingRow>
      <SettingRow title="due-date reminder"><Stepper value={s.reminderDays} onChange={(v) => st.setSetting("reminderDays", v)} unit="d before" max={14} /></SettingRow>
    </Card>
  );
}

const THEME_SWATCHES = {
  warm: ["#faf1dd", "#9a5224", "#3b2618"],
  paper: ["#ffffff", "#9a5224", "#2b1f14"],
  dusk: ["#1f1812", "#c4742f", "#f3e6cf"],
  dispatch: ["#131312", "#ff4023", "#ffffff"],
};
const ACCENTS = ["#9a5224", "#1f5d8e", "#3a5d3a", "#7a3a8a", "#155e63", "#a23b2c"];

function SettingsAppearance({ cfg }) {
  const lockedAccent = cfg.theme === "dispatch";
  return (
    <Card padding={24}>
      <div className="ll-heading" style={{ fontSize: 18, marginBottom: 4 }}>appearance</div>
      <p style={{ fontSize: 13, color: "var(--fg-3)", marginBottom: 16 }}>applies across admin, patron, and mobile — consistently. patrons get the same control in their profile.</p>

      <div className="ll-eyebrow" style={{ marginBottom: 10 }}>theme</div>
      <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 10, marginBottom: 22 }}>
        {[["warm", "warm", "library cream & leather"], ["paper", "paper", "clean, near-white"], ["dusk", "dusk", "warm dark"], ["dispatch", "dispatch", "operational · signal red"]].map(([id, label, sub]) => {
          const on = cfg.theme === id;
          return (
            <button key={id} onClick={() => cfg.setTweak("theme", id)} style={{ display: "flex", alignItems: "center", gap: 12, padding: 12, borderRadius: "var(--r-card)", cursor: "pointer", textAlign: "left", background: on ? "var(--bg-selected)" : "var(--bg-elevated)", border: `1.5px solid ${on ? "var(--accent)" : "var(--border)"}`, fontFamily: "var(--font-sans)" }}>
              <div style={{ display: "flex", flexDirection: "column", width: 34, height: 34, borderRadius: 7, overflow: "hidden", flex: "0 0 34px", border: "1px solid var(--border-subtle)" }}>
                {THEME_SWATCHES[id].map((c, i) => <div key={i} style={{ flex: 1, background: c }} />)}
              </div>
              <div style={{ flex: 1 }}>
                <div style={{ fontSize: 13.5, fontWeight: 600, display: "flex", alignItems: "center", gap: 6 }}>{label}{id === "dispatch" && <Pill tone="signal" size="sm">DS</Pill>}</div>
                <div style={{ fontSize: 11.5, color: "var(--fg-3)" }}>{sub}</div>
              </div>
              {on && <Icon name="check" size={16} style={{ color: "var(--accent)" }} />}
            </button>
          );
        })}
      </div>

      <div className="ll-eyebrow" style={{ marginBottom: 10 }}>accent {lockedAccent && <span style={{ textTransform: "none", letterSpacing: 0, color: "var(--fg-4)" }}>· locked to signal red on dispatch</span>}</div>
      <div style={{ display: "flex", gap: 8, marginBottom: 22, opacity: lockedAccent ? 0.4 : 1, pointerEvents: lockedAccent ? "none" : "auto" }}>
        {ACCENTS.map((a) => {
          const on = cfg.accent === a;
          return <button key={a} onClick={() => cfg.setTweak("accent", a)} style={{ width: 34, height: 34, borderRadius: 999, background: a, border: on ? "2px solid var(--fg-1)" : "2px solid transparent", boxShadow: "0 0 0 1px var(--border)", cursor: "pointer", outline: "none" }} />;
        })}
      </div>

      <div className="ll-eyebrow" style={{ marginBottom: 10 }}>density</div>
      <Segmented value={cfg.density} onChange={(v) => cfg.setTweak("density", v)}
        options={[{ value: "compact", label: "compact" }, { value: "comfortable", label: "comfortable" }, { value: "spacious", label: "spacious" }]} />
    </Card>
  );
}

function SettingsDeployment({ st, nav }) {
  const s = st.settings;
  return (
    <Card padding={24}>
      <div className="ll-heading" style={{ fontSize: 18, marginBottom: 4 }}>deployment</div>
      <p style={{ fontSize: 13, color: "var(--fg-3)", marginBottom: 8 }}>the app adapts its storage and sync defaults to where it runs.</p>
      <SettingRow title="deploy target" body="aws unlocks the S3 storage recommendation and KMS-backed credentials.">
        <Segmented value={s.deployTarget} onChange={(v) => st.setSetting("deployTarget", v)} options={[{ value: "aws", label: "AWS" }, { value: "self", label: "self-hosted" }]} />
      </SettingRow>
      <SettingRow title="region"><span className="ll-mono" style={{ fontSize: 13, color: "var(--fg-1)" }}>us-west-2</span></SettingRow>
      <SettingRow title="storage backend" body={STORAGE_BACKENDS[s.storageBackend].label}><Button size="sm" variant="secondary" onClick={() => nav("storage")}>manage storage</Button></SettingRow>
      <SettingRow title="ebook sync engine" body={SYNC_ENGINE.name}><Button size="sm" variant="secondary" onClick={() => nav("sync")}>manage sync</Button></SettingRow>
      <SettingRow title="reset prototype" body="restore seed data and settings."><Button size="sm" variant="danger" onClick={st.resetAll}>reset</Button></SettingRow>
    </Card>
  );
}

Object.assign(window, { AdminSync, AdminStorage, AdminImportExport, AdminSettings });
