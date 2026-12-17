// admin-loans.jsx — loan management + the request queue (the request feature).

function AdminLoans({ nav }) {
  const st = useStore();
  const [tab, setTab] = React.useState("active");
  const overdue = st.loans.filter((l) => l.status === "overdue");
  const active = st.loans.filter((l) => l.status !== "overdue");
  const allLoans = active.concat(overdue);
  const shown =
    tab === "overdue" ? overdue : tab === "active" ? active : allLoans;
  const tabs = [
    { id: "active", label: "active", count: active.length },
    {
      id: "overdue",
      label: "overdue",
      count: overdue.length,
      tone: overdue.length ? "error" : "neutral",
    },
    { id: "all", label: "all", count: allLoans.length },
  ];
  return (
    <div className="ll-anim-in">
      <OpHeader
        title="loans"
        subtitle={`${active.length} active · ${overdue.length} overdue · ${st.settings.physicalLoanDays}d physical / ${st.settings.digitalLoanDays}d digital`}
        actions={
          <>
            <Button
              variant="secondary"
              icon="return"
              onClick={() => st.toast("quick-return scanner (stub)", "info")}
            >
              quick return
            </Button>
            <Button
              variant="primary"
              icon="plus"
              onClick={() => st.toast("manual loan (stub)", "info")}
            >
              new loan
            </Button>
          </>
        }
      />
      <div
        style={{
          display: "flex",
          borderBottom: "1px solid var(--border-subtle)",
          marginBottom: 18,
        }}
      >
        {tabs.map((t) => (
          <button
            key={t.id}
            onClick={() => setTab(t.id)}
            style={{
              padding: "10px 16px",
              fontSize: 13.5,
              fontWeight: 600,
              cursor: "pointer",
              background: "none",
              border: "none",
              color: tab === t.id ? "var(--fg-1)" : "var(--fg-3)",
              borderBottom:
                tab === t.id
                  ? "2px solid var(--accent)"
                  : "2px solid transparent",
              marginBottom: -1,
              display: "flex",
              alignItems: "center",
              gap: 8,
              fontFamily: "var(--font-sans)",
            }}
          >
            {t.label}
            <Pill tone={t.tone || "neutral"} size="sm">
              {t.count}
            </Pill>
          </button>
        ))}
      </div>
      <Card padding={0}>
        <div
          style={{
            display: "grid",
            gridTemplateColumns: "40px 2fr 1.4fr 84px 96px 100px 110px 96px",
            padding: "10px 18px",
            background: "var(--bg-tint)",
            borderBottom: "1px solid var(--border-subtle)",
          }}
        >
          {["", "book", "borrower", "kind", "out", "due", "status", ""].map(
            (h, i) => (
              <span key={i} className="ll-eyebrow">
                {h}
              </span>
            ),
          )}
        </div>
        {shown.length === 0 && (
          <EmptyState
            icon="check"
            title="nothing here"
            body="no loans in this view."
          />
        )}
        {shown.map((l, i) => {
          const b = st.bookById(l.bookId),
            u = st.userById(l.userId),
            od = l.status === "overdue";
          return (
            <div
              key={l.id}
              style={{
                display: "grid",
                gridTemplateColumns:
                  "40px 2fr 1.4fr 84px 96px 100px 110px 96px",
                alignItems: "center",
                padding: "10px 18px",
                borderBottom:
                  i < shown.length - 1
                    ? "1px solid var(--border-subtle)"
                    : "none",
                fontSize: 13,
                gap: 8,
                background: od
                  ? "color-mix(in srgb, var(--error-500) 5%, transparent)"
                  : "transparent",
              }}
            >
              <BookCover book={b} width={26} />
              <div>
                <div
                  style={{
                    fontWeight: 600,
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                    whiteSpace: "nowrap",
                  }}
                >
                  {b.title}
                </div>
                <div
                  className="ll-mono"
                  style={{ fontSize: 10, color: "var(--fg-3)" }}
                >
                  {l.id} · {l.copy}
                </div>
              </div>
              <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                <Avatar user={u} size={22} />
                <span
                  style={{
                    fontSize: 12.5,
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                    whiteSpace: "nowrap",
                  }}
                >
                  {u.name}
                </span>
              </div>
              <Pill tone={l.kind === "digital" ? "info" : "neutral"} size="sm">
                {l.kind}
              </Pill>
              <span
                className="ll-mono"
                style={{ color: "var(--fg-2)", fontSize: 12 }}
              >
                {l.checkedOut.slice(5)}
              </span>
              <span
                className="ll-mono"
                style={{
                  color: od ? "var(--error-500)" : "var(--fg-2)",
                  fontSize: 12,
                  fontWeight: od ? 600 : 500,
                }}
              >
                {l.dueDate.slice(5)}
              </span>
              <div>
                {od ? (
                  <Pill tone="error" size="sm" dot>
                    overdue
                  </Pill>
                ) : (
                  <Pill tone="ok" size="sm" dot>
                    active
                  </Pill>
                )}
              </div>
              <div
                style={{ display: "flex", justifyContent: "flex-end", gap: 6 }}
              >
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => st.renewLoan(l.id)}
                >
                  renew
                </Button>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => st.returnLoan(l.id)}
                >
                  return
                </Button>
              </div>
            </div>
          );
        })}
      </Card>
    </div>
  );
}

// ── Requests queue — the request feature, admin side ────────────────────────
function AdminRequests({ nav }) {
  const st = useStore();
  if (!st.settings.requestsEnabled) {
    return (
      <div className="ll-anim-in">
        <OpHeader title="requests" subtitle="the request feature is disabled" />
        <Card padding={0}>
          <EmptyState
            icon="bookmark"
            title="requests are turned off"
            body="patrons can't request digital copies while this is disabled. enable it in settings → library."
            action={
              <Button
                variant="primary"
                onClick={() => nav("settings", "library")}
              >
                open settings
              </Button>
            }
          />
        </Card>
      </div>
    );
  }
  const groups = [
    { key: "queued", label: "waiting on you", tone: "warn" },
    { key: "approved", label: "approved · syncing", tone: "info" },
    { key: "ready", label: "ready / delivered", tone: "ok" },
  ];
  return (
    <div className="ll-anim-in">
      <OpHeader
        title="requests"
        eyebrow="acquisitions + digital fulfillment"
        subtitle={`${st.pendingRequests().length} waiting · auto-approve ${st.settings.digitalAutoApprove ? "on" : "off"}`}
        actions={
          <>
            <Button
              variant="secondary"
              icon="settings"
              onClick={() => nav("settings", "library")}
            >
              request rules
            </Button>
            <Button variant="secondary" icon="sync" onClick={() => nav("sync")}>
              sync queue
            </Button>
          </>
        }
      />

      <Card
        padding={16}
        style={{
          marginBottom: 18,
          display: "flex",
          gap: 14,
          alignItems: "center",
          background: "var(--bg-tint)",
        }}
      >
        <div
          style={{
            width: 36,
            height: 36,
            borderRadius: "var(--r-chip)",
            background: "var(--accent-soft)",
            color: "var(--accent)",
            display: "grid",
            placeItems: "center",
            flex: "0 0 36px",
          }}
        >
          <Icon name="sync" size={18} />
        </div>
        <div style={{ flex: 1, fontSize: 13, color: "var(--fg-2)" }}>
          approving a request hands a{" "}
          <strong style={{ color: "var(--fg-1)" }}>fulfill</strong> job to{" "}
          {SYNC_ENGINE.name} over {SYNC_ENGINE.protocol}. the patron's copy goes
          live when the engine confirms the license.
        </div>
        <Toggle
          on={st.settings.digitalAutoApprove}
          onChange={(v) => st.setSetting("digitalAutoApprove", v)}
        />
        <span style={{ fontSize: 12, color: "var(--fg-2)", fontWeight: 600 }}>
          auto-approve
        </span>
      </Card>

      <AdminAcquisitionsSection st={st} nav={nav} />

      <div className="ll-eyebrow" style={{ marginBottom: 10 }}>
        digital fulfillment · holds on existing titles → ebook sync
      </div>
      {groups.map((g) => {
        const items = st.requests.filter((r) => r.status === g.key);
        if (!items.length) return null;
        return (
          <div key={g.key} style={{ marginBottom: 22 }}>
            <div className="ll-eyebrow" style={{ marginBottom: 10 }}>
              {g.label} · {items.length}
            </div>
            <Card padding={0}>
              {items.map((r, i) => {
                const b = st.bookById(r.bookId),
                  u = st.userById(r.userId);
                return (
                  <div
                    key={r.id}
                    style={{
                      display: "flex",
                      alignItems: "center",
                      gap: 14,
                      padding: "13px 18px",
                      borderBottom:
                        i < items.length - 1
                          ? "1px solid var(--border-subtle)"
                          : "none",
                    }}
                  >
                    <BookCover book={b} width={32} />
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <div style={{ fontSize: 13.5, fontWeight: 600 }}>
                        {b.title}
                      </div>
                      <div
                        className="ll-mono"
                        style={{ fontSize: 10.5, color: "var(--fg-3)" }}
                      >
                        {r.id} · {r.format} · {r.requested}
                      </div>
                    </div>
                    <div
                      style={{
                        display: "flex",
                        alignItems: "center",
                        gap: 8,
                        width: 150,
                      }}
                    >
                      <Avatar user={u} size={20} />
                      <span style={{ fontSize: 12.5 }}>{u.name}</span>
                    </div>
                    {r.position ? (
                      <Pill tone="neutral" size="sm">
                        #{r.position} in line
                      </Pill>
                    ) : (
                      <span style={{ width: 80 }} />
                    )}
                    {g.key === "queued" ? (
                      <div style={{ display: "flex", gap: 6 }}>
                        <Button
                          size="sm"
                          variant="ghost"
                          onClick={() => st.declineRequest(r.id)}
                        >
                          decline
                        </Button>
                        <Button
                          size="sm"
                          variant="primary"
                          onClick={() => st.approveRequest(r.id)}
                        >
                          approve
                        </Button>
                      </div>
                    ) : (
                      <JobPill
                        state={g.key === "approved" ? "syncing" : "ready"}
                      />
                    )}
                  </div>
                );
              })}
            </Card>
          </div>
        );
      })}
      {st.requests.filter((r) =>
        ["queued", "approved", "ready"].includes(r.status),
      ).length === 0 && (
        <Card padding={0}>
          <EmptyState
            icon="check"
            title="no open requests"
            body="when a patron requests a digital copy, it lands here."
          />
        </Card>
      )}
    </div>
  );
}

function AdminAcquisitionsSection({ st, nav }) {
  const all = st.acquisitions;
  return (
    <div style={{ marginBottom: 26 }}>
      <div className="ll-eyebrow" style={{ marginBottom: 10 }}>
        acquisition requests · patrons asking us to add a title ·{" "}
        {st.pendingAcquisitions().length} to review
      </div>
      <Card padding={0}>
        {all.length === 0 && (
          <EmptyState
            icon="package"
            title="no acquisition requests"
            body="when a patron asks for a title we don't own, it lands here."
          />
        )}
        {all.map((a, i) => {
          const u = st.userById(a.userId);
          return (
            <div
              key={a.id}
              style={{
                display: "flex",
                alignItems: "center",
                gap: 14,
                padding: "13px 18px",
                borderBottom:
                  i < all.length - 1
                    ? "1px solid var(--border-subtle)"
                    : "none",
              }}
            >
              <div
                style={{
                  width: 30,
                  height: 40,
                  borderRadius: 3,
                  background: "var(--bg-tint)",
                  border: "1px solid var(--border-subtle)",
                  display: "grid",
                  placeItems: "center",
                  color: "var(--fg-3)",
                  flex: "0 0 30px",
                }}
              >
                <Icon name="book" size={14} />
              </div>
              <div style={{ flex: 1, minWidth: 0 }}>
                <div
                  style={{
                    fontSize: 13.5,
                    fontWeight: 600,
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                    whiteSpace: "nowrap",
                  }}
                >
                  {a.title}
                </div>
                <div
                  className="ll-mono"
                  style={{
                    fontSize: 10.5,
                    color: "var(--fg-3)",
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                    whiteSpace: "nowrap",
                  }}
                >
                  {a.author || "unknown"} · {a.format}
                  {a.note ? " · “" + a.note + "”" : ""}
                </div>
              </div>
              <div
                style={{
                  display: "flex",
                  alignItems: "center",
                  gap: 8,
                  width: 140,
                  flex: "0 0 140px",
                }}
              >
                <Avatar user={u} size={20} />
                <span
                  style={{
                    fontSize: 12,
                    overflow: "hidden",
                    textOverflow: "ellipsis",
                    whiteSpace: "nowrap",
                  }}
                >
                  {u ? u.name : "—"}
                </span>
              </div>
              {acqPill(a.status)}
              <div
                style={{
                  display: "flex",
                  gap: 6,
                  width: 210,
                  justifyContent: "flex-end",
                  flex: "0 0 210px",
                }}
              >
                {a.status === "review" && (
                  <>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => st.declineAcquisition(a.id)}
                    >
                      decline
                    </Button>
                    <Button
                      size="sm"
                      variant="primary"
                      onClick={() => st.setAcquisitionStatus(a.id, "approved")}
                    >
                      approve
                    </Button>
                  </>
                )}
                {a.status === "approved" && (
                  <Button
                    size="sm"
                    variant="secondary"
                    icon="package"
                    onClick={() => st.setAcquisitionStatus(a.id, "ordered")}
                  >
                    mark ordered
                  </Button>
                )}
                {a.status === "ordered" && (
                  <Button
                    size="sm"
                    variant="primary"
                    icon="check"
                    onClick={() => st.setAcquisitionStatus(a.id, "available")}
                  >
                    mark available
                  </Button>
                )}
                {a.status === "available" && (
                  <Button
                    size="sm"
                    variant="ghost"
                    iconRight="chevron-right"
                    onClick={() => nav("book", a.bookId)}
                  >
                    in catalogue
                  </Button>
                )}
                {a.status === "declined" && (
                  <span
                    className="ll-mono"
                    style={{ fontSize: 11, color: "var(--fg-4)" }}
                  >
                    declined
                  </span>
                )}
              </div>
            </div>
          );
        })}
      </Card>
    </div>
  );
}

Object.assign(window, { AdminLoans, AdminRequests });
