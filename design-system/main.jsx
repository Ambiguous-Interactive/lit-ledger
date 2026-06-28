// main.jsx — prototype harness. Persona switch (admin / patron / mobile),
// one shared appearance config (theme · accent · density) wired to BOTH the
// in-app Settings and the Tweaks panel, and the global store provider.

const TWEAK_DEFAULTS = /*EDITMODE-BEGIN*/{
  "theme": "warm",
  "accent": "#9a5224",
  "density": "comfortable"
}/*EDITMODE-END*/;

const AppCfgContext = React.createContext(null);
const useAppCfg = () => React.useContext(AppCfgContext);
Object.assign(window, { useAppCfg, AppCfgContext });

function usePersisted(key, initial) {
  const [v, setV] = React.useState(() => {
    try { const s = localStorage.getItem(key); return s != null ? JSON.parse(s) : initial; } catch (e) { return initial; }
  });
  React.useEffect(() => { try { localStorage.setItem(key, JSON.stringify(v)); } catch (e) {} }, [key, v]);
  return [v, setV];
}

// derive harmonized accent vars (skip on dispatch — signal red is reserved)
function accentVars(theme, accent) {
  if (theme === "dispatch") return {};
  return {
    "--accent": accent,
    "--accent-hover": `color-mix(in srgb, ${accent} 84%, #000)`,
    "--accent-pressed": `color-mix(in srgb, ${accent} 70%, #000)`,
    "--accent-soft": `color-mix(in srgb, ${accent} 16%, transparent)`,
    "--accent-fg": "#ffffff",
    "--border-focus": accent,
  };
}

const PERSONAS = [
  { id: "admin", label: "admin console" },
  { id: "patron", label: "patron · web" },
  { id: "mobile", label: "mobile" },
];

function HarnessSeg({ value, options, onChange, accent }) {
  return (
    <div style={{ display: "inline-flex", background: "rgba(255,255,255,0.06)", borderRadius: 7, padding: 2, gap: 2 }}>
      {options.map((o) => {
        const on = value === o.id || value === o.value;
        const v = o.id ?? o.value;
        return (
          <button key={v} onClick={() => onChange(v)} title={o.title}
            style={{ padding: "5px 11px", fontSize: 12, fontWeight: 600, border: "none", cursor: "pointer", borderRadius: 5,
              backgroundColor: on ? "rgba(255,255,255,0.92)" : "transparent", color: on ? "#16130f" : "rgba(255,255,255,0.62)",
              fontFamily: "'Plus Jakarta Sans', system-ui, sans-serif", transition: "color 120ms ease", whiteSpace: "nowrap" }}>
            {o.label}
          </button>
        );
      })}
    </div>
  );
}

function Harness() {
  const [tw, setTweak] = useTweaks(TWEAK_DEFAULTS);
  const [persona, setPersona] = usePersisted("litledger.persona", "admin");
  const cfg = { theme: tw.theme, accent: tw.accent, density: tw.density, setTweak, persona, setPersona };
  const scopeStyle = { ...accentVars(tw.theme, tw.accent) };
  const dark = tw.theme === "dusk" || tw.theme === "dispatch";

  return (
    <AppCfgContext.Provider value={cfg}>
      {/* harness bar — not part of the product; a prototype control strip */}
      <div style={{ height: 46, flex: "0 0 46px", background: "#0c0b0a", display: "flex", alignItems: "center", gap: 14, padding: "0 14px", borderBottom: "1px solid rgba(255,255,255,0.08)" }}>
        <div style={{ display: "flex", alignItems: "baseline", gap: 1, color: "#fff", fontWeight: 700, fontSize: 14.5, letterSpacing: "-0.02em", fontFamily: "'Plus Jakarta Sans', system-ui, sans-serif" }}>
          lit ledger<span style={{ width: 5, height: 5, borderRadius: 999, background: "#ff4023", marginLeft: 2, alignSelf: "center" }} />
        </div>
        <span style={{ fontSize: 10.5, color: "rgba(255,255,255,0.34)", fontFamily: "ui-monospace, monospace", letterSpacing: "0.08em", textTransform: "uppercase" }}>prototype</span>
        <div style={{ flex: 1 }} />
        <HarnessSeg value={persona} options={PERSONAS} onChange={setPersona} />
        <div style={{ width: 1, height: 20, background: "rgba(255,255,255,0.1)" }} />
        <HarnessSeg value={tw.theme} onChange={(v) => setTweak("theme", v)} options={[
          { value: "warm", label: "warm" }, { value: "paper", label: "paper" }, { value: "dusk", label: "dusk" }, { value: "dispatch", label: "dispatch" },
        ]} />
        <button onClick={() => { try { localStorage.removeItem("litledger.proto.v2"); } catch (e) {} location.reload(); }}
          title="reset prototype data"
          style={{ background: "transparent", border: "1px solid rgba(255,255,255,0.14)", color: "rgba(255,255,255,0.6)", borderRadius: 6, padding: "5px 9px", fontSize: 11.5, cursor: "pointer", fontFamily: "'Plus Jakarta Sans', system-ui, sans-serif" }}>reset</button>
      </div>

      {/* themed scope */}
      <div data-theme={tw.theme} data-density={tw.density} style={{ flex: 1, minHeight: 0, background: "var(--bg-canvas)", ...scopeStyle }}>
        <StoreProvider>
          {persona === "admin" && <AdminApp />}
          {persona === "patron" && <UserApp />}
          {persona === "mobile" && (
            <div className="ll-root" style={{ display: "grid", placeItems: "center", background: "var(--bg)", padding: 20, overflow: "auto" }}>
              <IOSDevice width={390} height={appHeight()} dark={dark}>
                <MobileApp />
              </IOSDevice>
            </div>
          )}
        </StoreProvider>
      </div>

      <TweaksPanel title="Tweaks">
        <TweakSection label="Theme">
          <TweakRadio label="Palette" value={tw.theme} onChange={(v) => setTweak("theme", v)}
            options={[{ value: "warm", label: "warm" }, { value: "paper", label: "paper" }, { value: "dusk", label: "dusk" }, { value: "dispatch", label: "dispatch" }]} />
          <TweakColor label="Accent" value={tw.accent} onChange={(v) => setTweak("accent", v)}
            options={["#9a5224", "#1f5d8e", "#3a5d3a", "#7a3a8a", "#155e63", "#a23b2c"]} />
        </TweakSection>
        <TweakSection label="Density">
          <TweakRadio label="Rows" value={tw.density} onChange={(v) => setTweak("density", v)}
            options={[{ value: "compact", label: "compact" }, { value: "comfortable", label: "comfy" }, { value: "spacious", label: "roomy" }]} />
        </TweakSection>
      </TweaksPanel>
    </AppCfgContext.Provider>
  );
}

function appHeight() {
  const h = (typeof window !== "undefined" ? window.innerHeight : 900) - 46 - 40;
  return Math.max(720, Math.min(874, h));
}

ReactDOM.createRoot(document.getElementById("root")).render(
  <div style={{ height: "100%", display: "flex", flexDirection: "column" }}>
    <Harness />
  </div>
);
