// admin-obs.jsx — observability: KPIs, charts, service health.

function AdminObservability({ nav }) {
  const st = useStore();
  const days = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
  const checkout = [4, 7, 3, 9, 12, 5, 2];
  const ret = [3, 5, 6, 4, 8, 7, 3];
  const maxV = 13;
  return (
    <div className="ll-anim-in">
      <OpHeader title="observability" eyebrow="how the library is breathing"
        subtitle="last 7 days · pt"
        actions={<Button variant="secondary" icon="calendar">last 7 days</Button>} />

      <div style={{ marginBottom: 16 }}>
        <StatRail stats={[
          { label: "checkout velocity", value: "5.7", trend: "+18% w/w", icon: "swap" },
          { label: "avg loan length", value: "19d", trend: "-2d vs target", icon: "clock" },
          { label: "catalog utilization", value: "73%", trend: `${st.loans.length} of 64 out`, icon: "library" },
          { label: "sync success rate", value: "98.1%", trend: "30-day", icon: "sync", tone: "ok" },
        ]} />
      </div>

      <div style={{ display: "grid", gridTemplateColumns: "1.6fr 1fr", gap: 16, marginBottom: 16 }}>
        <Card padding={22}>
          <div className="ll-eyebrow" style={{ marginBottom: 4 }}>checkouts vs returns</div>
          <div style={{ display: "flex", gap: 16, marginBottom: 18, marginTop: 8 }}>
            <span style={{ fontSize: 12, color: "var(--fg-2)", display: "flex", alignItems: "center", gap: 6 }}><span style={{ width: 10, height: 10, background: "var(--accent)", borderRadius: 2 }} /> checkouts</span>
            <span style={{ fontSize: 12, color: "var(--fg-2)", display: "flex", alignItems: "center", gap: 6 }}><span style={{ width: 10, height: 10, background: "var(--ok-500)", borderRadius: 2 }} /> returns</span>
          </div>
          <div style={{ display: "flex", alignItems: "flex-end", gap: 16, height: 170, padding: "0 4px" }}>
            {days.map((d, i) => (
              <div key={d} style={{ flex: 1, display: "flex", flexDirection: "column", alignItems: "center", gap: 6 }}>
                <div style={{ display: "flex", gap: 4, alignItems: "flex-end", height: 150, width: "100%", justifyContent: "center" }}>
                  <div title={`${checkout[i]} checkouts`} style={{ width: 13, height: `${(checkout[i] / maxV) * 150}px`, background: "var(--accent)", borderRadius: "2px 2px 0 0", transition: "height var(--dur-slow) var(--ease-out)" }} />
                  <div title={`${ret[i]} returns`} style={{ width: 13, height: `${(ret[i] / maxV) * 150}px`, background: "var(--ok-500)", borderRadius: "2px 2px 0 0", opacity: 0.85 }} />
                </div>
                <div className="ll-mono" style={{ fontSize: 10.5, color: "var(--fg-3)" }}>{d}</div>
              </div>
            ))}
          </div>
        </Card>

        <Card padding={22}>
          <div className="ll-eyebrow" style={{ marginBottom: 14 }}>top genres · by check-outs</div>
          <div style={{ display: "flex", flexDirection: "column", gap: 13 }}>
            {[["Tech", 28, 100], ["Fiction", 22, 78], ["Sci-Fi", 18, 64], ["Memoir", 9, 32], ["Psychology", 7, 25]].map(([g, c, pct]) => (
              <div key={g}>
                <div style={{ display: "flex", justifyContent: "space-between", marginBottom: 4 }}>
                  <span style={{ fontSize: 12.5, fontWeight: 600 }}>{g}</span>
                  <span className="ll-mono" style={{ fontSize: 11.5, color: "var(--fg-3)" }}>{c} loans</span>
                </div>
                <Progress value={pct / 100} />
              </div>
            ))}
          </div>
        </Card>
      </div>

      <Card padding={22}>
        <div style={{ display: "flex", alignItems: "baseline", justifyContent: "space-between", marginBottom: 14 }}>
          <div><div className="ll-eyebrow">system</div><h2 className="ll-heading" style={{ fontSize: 16, margin: "2px 0 0" }}>service health</h2></div>
          <span className="ll-mono" style={{ fontSize: 11.5, color: "var(--fg-3)" }}>last check · 14:32 pt</span>
        </div>
        <div style={{ display: "grid", gridTemplateColumns: "repeat(4, 1fr)", gap: 12 }}>
          {[
            { name: "API", uptime: "99.98%", tone: "ok", note: "uptime · 30d" },
            { name: "worker · scans", uptime: "99.92%", tone: "ok", note: "uptime · 30d" },
            { name: "ebook sync", uptime: "97.40%", tone: "warn", note: "1 engine timeout" },
            { name: STORAGE_BACKENDS[st.settings.storageBackend].label, uptime: "100%", tone: "ok", note: "uptime · 30d" },
          ].map((s) => (
            <div key={s.name} style={{ padding: 14, background: "var(--bg-tint)", borderRadius: "var(--r-control)" }}>
              <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", marginBottom: 6 }}>
                <span style={{ fontSize: 12.5, fontWeight: 600, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{s.name}</span>
                <Pill tone={s.tone} size="sm" dot live={s.tone === "warn"}>{s.tone === "ok" ? "healthy" : "degraded"}</Pill>
              </div>
              <div className="ll-mono" style={{ fontSize: 17, fontWeight: 600 }}>{s.uptime}</div>
              <div style={{ fontSize: 11, color: "var(--fg-3)" }}>{s.note}</div>
            </div>
          ))}
        </div>
      </Card>
    </div>
  );
}

Object.assign(window, { AdminObservability });
