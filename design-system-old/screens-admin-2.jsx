// Admin screens part 2 — contacts, loans, overdue, activity, observability.

// ── Contacts (members) ─────────────────────────────────────────────────────
function AdminContacts() {
  return (
    <AdminShell active="contacts" currentUser={USERS[0]}>
      <div
        style={{
          display: "flex",
          alignItems: "flex-end",
          justifyContent: "space-between",
          marginBottom: 22,
        }}
      >
        <div>
          <h1
            style={{
              fontFamily: "var(--font-serif)",
              fontSize: 34,
              fontWeight: 500,
              margin: 0,
              letterSpacing: "-0.02em",
            }}
          >
            Contacts
          </h1>
          <p
            style={{ color: "var(--fg-2)", margin: "4px 0 0", fontSize: 13.5 }}
            className="ll-mono"
          >
            12 members · 1 admin · 0 invited
          </p>
        </div>
        <div style={{ display: "flex", gap: 8 }}>
          <Button variant="secondary" icon="users" size="md">
            Manage roles
          </Button>
          <Button variant="primary" icon="plus" size="md">
            Invite member
          </Button>
        </div>
      </div>

      <div
        style={{
          display: "flex",
          gap: 8,
          marginBottom: 16,
          alignItems: "center",
        }}
      >
        <div style={{ flex: 1, maxWidth: 360 }}>
          <Input icon="search" placeholder="Search members…" full />
        </div>
        <Button variant="secondary" size="md" icon="filter">
          Role · all
        </Button>
        <Button variant="secondary" size="md" icon="filter">
          Status · active
        </Button>
      </div>

      <Card padding={0}>
        <div
          style={{
            display: "grid",
            gridTemplateColumns: "2fr 2fr 90px 90px 120px 120px 32px",
            padding: "10px 18px",
            background: "var(--bg-tint)",
            borderBottom: "1px solid var(--border-subtle)",
            fontSize: 10.5,
            fontWeight: 600,
            letterSpacing: "0.06em",
            textTransform: "uppercase",
            color: "var(--fg-3)",
          }}
        >
          <div>Name</div>
          <div>Email</div>
          <div>Role</div>
          <div>Loans</div>
          <div>Joined</div>
          <div>Last active</div>
          <div></div>
        </div>
        {USERS.map((u, i) => (
          <div
            key={u.id}
            style={{
              display: "grid",
              gridTemplateColumns: "2fr 2fr 90px 90px 120px 120px 32px",
              alignItems: "center",
              padding: "12px 18px",
              borderBottom:
                i < USERS.length - 1
                  ? "1px solid var(--border-subtle)"
                  : "none",
              fontSize: 13,
              gap: 8,
            }}
          >
            <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
              <Avatar user={u} size={32} />
              <div>
                <div style={{ fontWeight: 600, color: "var(--fg-1)" }}>
                  {u.name}
                </div>
                <div
                  className="ll-mono"
                  style={{ fontSize: 10.5, color: "var(--fg-3)" }}
                >
                  {u.id}
                </div>
              </div>
            </div>
            <div
              style={{ color: "var(--fg-2)", fontSize: 12.5 }}
              className="ll-mono"
            >
              {u.email}
            </div>
            <div>
              {u.role === "admin" ? (
                <Pill tone="accent" size="sm">
                  admin
                </Pill>
              ) : (
                <Pill tone="neutral" size="sm">
                  member
                </Pill>
              )}
            </div>
            <div
              className="ll-mono"
              style={{
                color: u.loans > 3 ? "var(--accent)" : "var(--fg-2)",
                fontWeight: u.loans > 3 ? 600 : 500,
              }}
            >
              {u.loans}
            </div>
            <div
              className="ll-mono"
              style={{ color: "var(--fg-3)", fontSize: 12 }}
            >
              {u.joined}
            </div>
            <div
              className="ll-mono"
              style={{ color: "var(--fg-3)", fontSize: 12 }}
            >
              {
                [
                  "2h ago",
                  "1d",
                  "3d",
                  "5h",
                  "1w",
                  "2d",
                  "4h",
                  "—",
                  "3d",
                  "12d",
                  "1d",
                  "2h",
                ][i % 12]
              }
            </div>
            <Icon
              name="more"
              size={16}
              style={{ color: "var(--fg-3)", cursor: "pointer" }}
            />
          </div>
        ))}
      </Card>
    </AdminShell>
  );
}

// ── Loan management ────────────────────────────────────────────────────────
function AdminLoans() {
  const [tab, setTab] = React.useState("active");
  const loanCounts = {
    active: LOANS.filter((l) => l.status === "active").length,
    overdue: LOANS.filter((l) => l.status === "overdue").length,
    returned: LOANS.filter((l) => l.status === "returned").length,
    all: LOANS.length,
  };
  const tabs = [
    { id: "active", label: "Active", count: loanCounts.active },
    {
      id: "overdue",
      label: "Overdue",
      count: loanCounts.overdue,
      tone: "error",
    },
    { id: "returned", label: "Returned", count: loanCounts.returned },
    { id: "all", label: "All time", count: loanCounts.all },
  ];
  const visibleLoans =
    tab === "all" ? LOANS : LOANS.filter((l) => l.status === tab);
  return (
    <AdminShell active="loans" currentUser={USERS[0]}>
      <div
        style={{
          display: "flex",
          alignItems: "flex-end",
          justifyContent: "space-between",
          marginBottom: 22,
        }}
      >
        <div>
          <h1
            style={{
              fontFamily: "var(--font-serif)",
              fontSize: 34,
              fontWeight: 500,
              margin: 0,
              letterSpacing: "-0.02em",
            }}
          >
            Loans
          </h1>
          <p
            style={{ color: "var(--fg-2)", margin: "4px 0 0", fontSize: 13.5 }}
            className="ll-mono"
          >
            {loanCounts.active} active · {loanCounts.overdue} overdue ·{" "}
            {loanCounts.returned} returned
          </p>
        </div>
        <div style={{ display: "flex", gap: 8 }}>
          <Button variant="secondary" icon="return" size="md">
            Quick return
          </Button>
          <Button variant="primary" icon="plus" size="md">
            New loan
          </Button>
        </div>
      </div>

      {/* tab bar */}
      <div
        style={{
          display: "flex",
          gap: 0,
          borderBottom: "1px solid var(--border-subtle)",
          marginBottom: 18,
        }}
      >
        {tabs.map((t) => (
          <div
            key={t.id}
            onClick={() => setTab(t.id)}
            style={{
              padding: "10px 16px",
              fontSize: 13.5,
              fontWeight: 600,
              cursor: "pointer",
              color: tab === t.id ? "var(--fg-1)" : "var(--fg-3)",
              borderBottom:
                tab === t.id
                  ? "2px solid var(--accent)"
                  : "2px solid transparent",
              marginBottom: -1,
              display: "flex",
              alignItems: "center",
              gap: 8,
            }}
          >
            {t.label}
            <Pill tone={t.tone || "neutral"} size="sm">
              {t.count}
            </Pill>
          </div>
        ))}
      </div>

      <Card padding={0}>
        <div
          style={{
            display: "grid",
            gridTemplateColumns: "44px 2fr 1.4fr 90px 100px 110px 110px 100px",
            padding: "10px 18px",
            background: "var(--bg-tint)",
            borderBottom: "1px solid var(--border-subtle)",
            fontSize: 10.5,
            fontWeight: 600,
            letterSpacing: "0.06em",
            textTransform: "uppercase",
            color: "var(--fg-3)",
          }}
        >
          <div></div>
          <div>Book</div>
          <div>Borrower</div>
          <div>Kind</div>
          <div>Checked out</div>
          <div>Due</div>
          <div>Status</div>
          <div>Action</div>
        </div>
        {visibleLoans.map((l, i) => {
          const b = BOOKS.find((x) => x.id === l.bookId);
          const u = USERS.find((x) => x.id === l.userId);
          const isOverdue = l.status === "overdue";
          const isReturned = l.status === "returned";
          return (
            <div
              key={l.id}
              style={{
                display: "grid",
                gridTemplateColumns:
                  "44px 2fr 1.4fr 90px 100px 110px 110px 100px",
                alignItems: "center",
                padding: "10px 18px",
                borderBottom:
                  i < visibleLoans.length - 1
                    ? "1px solid var(--border-subtle)"
                    : "none",
                fontSize: 13,
                gap: 8,
                background: isOverdue
                  ? "rgba(179, 64, 43, 0.04)"
                  : "transparent",
              }}
            >
              <BookCover book={b} width={28} />
              <div>
                <div style={{ fontWeight: 600 }}>{b.title}</div>
                <div
                  className="ll-mono"
                  style={{ fontSize: 10.5, color: "var(--fg-3)" }}
                >
                  {l.id} · {l.copy}
                </div>
              </div>
              <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                <Avatar user={u} size={22} />
                <span style={{ fontSize: 12.5 }}>{u.name}</span>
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
                  color: isOverdue ? "var(--error-500)" : "var(--fg-2)",
                  fontSize: 12,
                  fontWeight: isOverdue ? 600 : 500,
                }}
              >
                {(isReturned ? l.returnedAt : l.dueDate).slice(5)}
              </span>
              {isOverdue ? (
                <Pill tone="error" size="sm" dot>
                  overdue 7d
                </Pill>
              ) : isReturned ? (
                <Pill tone="neutral" size="sm" dot>
                  returned
                </Pill>
              ) : (
                <Pill tone="ok" size="sm" dot>
                  active
                </Pill>
              )}
              <Button size="sm" variant="ghost" iconRight="more">
                ···
              </Button>
            </div>
          );
        })}
        {visibleLoans.length === 0 && (
          <div
            style={{ padding: "24px 18px", color: "var(--fg-3)", fontSize: 13 }}
          >
            No loans match this status.
          </div>
        )}
      </Card>
    </AdminShell>
  );
}

// ── Activity log ───────────────────────────────────────────────────────────
function AdminActivity() {
  const kindMap = {
    loan: { icon: "swap", tone: "neutral" },
    catalog: { icon: "plus", tone: "ok" },
    request: { icon: "bookmark", tone: "info" },
    alert: { icon: "alert", tone: "warn" },
    shelf: { icon: "bookmark", tone: "accent" },
  };
  return (
    <AdminShell active="activity" currentUser={USERS[0]}>
      <div
        style={{
          display: "flex",
          alignItems: "flex-end",
          justifyContent: "space-between",
          marginBottom: 22,
        }}
      >
        <div>
          <h1
            style={{
              fontFamily: "var(--font-serif)",
              fontSize: 34,
              fontWeight: 500,
              margin: 0,
              letterSpacing: "-0.02em",
            }}
          >
            Activity
          </h1>
          <p
            style={{ color: "var(--fg-2)", margin: "4px 0 0", fontSize: 13.5 }}
          >
            What's been moving through the library.
          </p>
        </div>
        <div style={{ display: "flex", gap: 8 }}>
          <Button variant="secondary" size="md" icon="filter">
            Kind · all
          </Button>
          <Button variant="secondary" size="md" icon="calendar">
            Range · 7 days
          </Button>
          <Button variant="ghost" size="md" icon="download" />
        </div>
      </div>

      <div
        style={{
          display: "grid",
          gridTemplateColumns: "1fr 280px",
          gap: 16,
          alignItems: "start",
        }}
      >
        <Card padding={0}>
          {ACTIVITY.map((ev, i) => {
            const k = kindMap[ev.kind];
            const u = USERS.find((x) => x.id === ev.actor);
            const b = BOOKS.find((x) => x.id === ev.target);
            return (
              <div
                key={ev.id}
                style={{
                  display: "flex",
                  alignItems: "center",
                  gap: 14,
                  padding: "14px 20px",
                  borderBottom:
                    i < ACTIVITY.length - 1
                      ? "1px solid var(--border-subtle)"
                      : "none",
                }}
              >
                <div
                  style={{
                    width: 34,
                    height: 34,
                    borderRadius: 8,
                    background: `var(--${k.tone === "warn" ? "warn-bg" : k.tone === "info" ? "info-bg" : k.tone === "accent" ? "accent-soft" : k.tone === "ok" ? "ok-bg" : "bg-tint"})`,
                    color: `var(--${k.tone === "warn" ? "warn-500" : k.tone === "info" ? "info-500" : k.tone === "accent" ? "accent" : k.tone === "ok" ? "ok-500" : "fg-2"})`,
                    display: "grid",
                    placeItems: "center",
                    flex: "0 0 34px",
                  }}
                >
                  <Icon name={k.icon} size={15} />
                </div>
                <div style={{ flex: 1, minWidth: 0 }}>
                  <div style={{ fontSize: 13.5 }}>
                    <Avatar
                      user={u}
                      size={16}
                      style={{ verticalAlign: "middle", marginRight: 6 }}
                    />
                    <span style={{ fontWeight: 600 }}>{u.name}</span>{" "}
                    <span style={{ color: "var(--fg-2)" }}>{ev.action}</span>{" "}
                    <span style={{ fontWeight: 600, color: "var(--accent)" }}>
                      {b.title}
                    </span>
                  </div>
                  <div
                    className="ll-mono"
                    style={{ fontSize: 11, color: "var(--fg-3)", marginTop: 2 }}
                  >
                    {ev.id} · {ev.target}
                  </div>
                </div>
                <div
                  className="ll-mono"
                  style={{ fontSize: 11, color: "var(--fg-3)" }}
                >
                  {ev.at}
                </div>
              </div>
            );
          })}
        </Card>

        {/* sidebar — quick filters */}
        <Card padding={20}>
          <div className="ll-eyebrow" style={{ marginBottom: 12 }}>
            this week
          </div>
          <div style={{ display: "flex", flexDirection: "column", gap: 12 }}>
            {[
              { label: "Checkouts", count: 18, icon: "swap" },
              { label: "Returns", count: 14, icon: "return" },
              { label: "Added", count: 5, icon: "plus" },
              { label: "Requests", count: 8, icon: "bookmark" },
              { label: "Alerts", count: 3, icon: "alert", warn: true },
            ].map((r) => (
              <div
                key={r.label}
                style={{ display: "flex", alignItems: "center", gap: 10 }}
              >
                <div
                  style={{
                    width: 28,
                    height: 28,
                    borderRadius: 6,
                    background: r.warn ? "var(--warn-bg)" : "var(--bg-tint)",
                    color: r.warn ? "var(--warn-500)" : "var(--fg-2)",
                    display: "grid",
                    placeItems: "center",
                  }}
                >
                  <Icon name={r.icon} size={13} />
                </div>
                <div style={{ flex: 1, fontSize: 13 }}>{r.label}</div>
                <div
                  className="ll-mono"
                  style={{ fontSize: 13, fontWeight: 600 }}
                >
                  {r.count}
                </div>
              </div>
            ))}
          </div>
        </Card>
      </div>
    </AdminShell>
  );
}

// ── Observability ──────────────────────────────────────────────────────────
function AdminObservability() {
  const days = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
  const checkoutData = [4, 7, 3, 9, 12, 5, 2];
  const returnData = [3, 5, 6, 4, 8, 7, 3];

  return (
    <AdminShell active="observability" currentUser={USERS[0]}>
      <div
        style={{
          display: "flex",
          alignItems: "flex-end",
          justifyContent: "space-between",
          marginBottom: 22,
        }}
      >
        <div>
          <h1
            style={{
              fontFamily: "var(--font-serif)",
              fontSize: 34,
              fontWeight: 500,
              margin: 0,
              letterSpacing: "-0.02em",
            }}
          >
            Observability
          </h1>
          <p
            style={{ color: "var(--fg-2)", margin: "4px 0 0", fontSize: 13.5 }}
          >
            How the library is breathing.
          </p>
        </div>
        <div style={{ display: "flex", gap: 8 }}>
          <Button variant="secondary" size="md" icon="calendar">
            Last 7 days
          </Button>
        </div>
      </div>

      {/* kpi strip */}
      <div
        style={{
          display: "grid",
          gridTemplateColumns: "repeat(4, 1fr)",
          gap: 16,
          marginBottom: 16,
        }}
      >
        {[
          {
            label: "Checkout velocity",
            value: "5.7",
            unit: "/day",
            trend: "+18% w/w",
          },
          {
            label: "Avg loan length",
            value: "19",
            unit: "days",
            trend: "-2d vs target",
          },
          {
            label: "Catalog utilization",
            value: "73",
            unit: "%",
            trend: "47 of 64 out",
          },
          {
            label: "Pages read (est)",
            value: "4.2k",
            unit: "/day",
            trend: "via ebook sync",
          },
        ].map((k) => (
          <Card key={k.label} padding={20}>
            <div className="ll-eyebrow">{k.label}</div>
            <div
              style={{
                display: "flex",
                alignItems: "baseline",
                gap: 4,
                marginTop: 10,
              }}
            >
              <span
                className="ll-mono"
                style={{
                  fontSize: 28,
                  fontWeight: 600,
                  letterSpacing: "-0.02em",
                }}
              >
                {k.value}
              </span>
              <span style={{ fontSize: 12, color: "var(--fg-3)" }}>
                {k.unit}
              </span>
            </div>
            <div
              style={{ fontSize: 11.5, color: "var(--fg-3)", marginTop: 4 }}
              className="ll-mono"
            >
              {k.trend}
            </div>
          </Card>
        ))}
      </div>

      {/* main chart + side */}
      <div
        style={{
          display: "grid",
          gridTemplateColumns: "1.6fr 1fr",
          gap: 16,
          marginBottom: 16,
        }}
      >
        <Card padding={22}>
          <div className="ll-eyebrow" style={{ marginBottom: 6 }}>
            checkouts vs returns · this week
          </div>
          <div
            style={{
              display: "flex",
              alignItems: "center",
              gap: 14,
              marginBottom: 18,
            }}
          >
            <span
              style={{
                fontSize: 12,
                color: "var(--fg-2)",
                display: "flex",
                alignItems: "center",
                gap: 6,
              }}
            >
              <span
                style={{
                  width: 10,
                  height: 10,
                  background: "var(--accent)",
                  borderRadius: 2,
                }}
              />{" "}
              checkouts
            </span>
            <span
              style={{
                fontSize: 12,
                color: "var(--fg-2)",
                display: "flex",
                alignItems: "center",
                gap: 6,
              }}
            >
              <span
                style={{
                  width: 10,
                  height: 10,
                  background: "var(--ok-500)",
                  borderRadius: 2,
                }}
              />{" "}
              returns
            </span>
          </div>
          <div
            style={{
              display: "flex",
              alignItems: "flex-end",
              gap: 18,
              height: 180,
              padding: "0 6px",
            }}
          >
            {days.map((d, i) => (
              <div
                key={d}
                style={{
                  flex: 1,
                  display: "flex",
                  flexDirection: "column",
                  alignItems: "center",
                  gap: 6,
                }}
              >
                <div
                  style={{
                    display: "flex",
                    gap: 4,
                    alignItems: "flex-end",
                    height: 160,
                  }}
                >
                  <div
                    style={{
                      width: 14,
                      height: (checkoutData[i] / 12) * 160,
                      background: "var(--accent)",
                      borderRadius: "2px 2px 0 0",
                    }}
                  />
                  <div
                    style={{
                      width: 14,
                      height: (returnData[i] / 12) * 160,
                      background: "var(--ok-500)",
                      borderRadius: "2px 2px 0 0",
                      opacity: 0.85,
                    }}
                  />
                </div>
                <div
                  className="ll-mono"
                  style={{ fontSize: 10.5, color: "var(--fg-3)" }}
                >
                  {d}
                </div>
              </div>
            ))}
          </div>
        </Card>

        <Card padding={22}>
          <div className="ll-eyebrow" style={{ marginBottom: 12 }}>
            top genres · by check-outs
          </div>
          <div style={{ display: "flex", flexDirection: "column", gap: 14 }}>
            {[
              { g: "Tech", c: 28, pct: 100 },
              { g: "Fiction", c: 22, pct: 78 },
              { g: "Sci-Fi", c: 18, pct: 64 },
              { g: "Memoir", c: 9, pct: 32 },
              { g: "Psychology", c: 7, pct: 25 },
            ].map((r) => (
              <div key={r.g}>
                <div
                  style={{
                    display: "flex",
                    justifyContent: "space-between",
                    marginBottom: 4,
                  }}
                >
                  <span style={{ fontSize: 12.5, fontWeight: 600 }}>{r.g}</span>
                  <span
                    className="ll-mono"
                    style={{ fontSize: 11.5, color: "var(--fg-3)" }}
                  >
                    {r.c} loans
                  </span>
                </div>
                <div
                  style={{
                    height: 4,
                    background: "var(--bg-tint)",
                    borderRadius: 2,
                    overflow: "hidden",
                  }}
                >
                  <div
                    style={{
                      width: `${r.pct}%`,
                      height: "100%",
                      background: "var(--accent)",
                    }}
                  />
                </div>
              </div>
            ))}
          </div>
        </Card>
      </div>

      {/* services */}
      <Card padding={22}>
        <div
          style={{
            display: "flex",
            alignItems: "baseline",
            justifyContent: "space-between",
            marginBottom: 14,
          }}
        >
          <div>
            <div className="ll-eyebrow">system</div>
            <h2 style={{ fontSize: 16, fontWeight: 600, margin: "2px 0 0" }}>
              Service health
            </h2>
          </div>
          <span
            className="ll-mono"
            style={{ fontSize: 11.5, color: "var(--fg-3)" }}
          >
            last check · 14:32 PT
          </span>
        </div>
        <div
          style={{
            display: "grid",
            gridTemplateColumns: "repeat(4, 1fr)",
            gap: 12,
          }}
        >
          {[
            { name: "API", uptime: "99.98%", tone: "ok" },
            { name: "Worker · scans", uptime: "99.92%", tone: "ok" },
            {
              name: "Ebook Sync",
              uptime: "97.40%",
              tone: "warn",
              note: "kobo timeout",
            },
            { name: "Storage", uptime: "100%", tone: "ok" },
          ].map((s) => (
            <div
              key={s.name}
              style={{
                padding: 14,
                background: "var(--bg-tint)",
                borderRadius: "var(--r-sm)",
              }}
            >
              <div
                style={{
                  display: "flex",
                  alignItems: "center",
                  justifyContent: "space-between",
                  marginBottom: 6,
                }}
              >
                <span style={{ fontSize: 12.5, fontWeight: 600 }}>
                  {s.name}
                </span>
                <Pill tone={s.tone} size="sm" dot>
                  {s.tone === "ok" ? "healthy" : "degraded"}
                </Pill>
              </div>
              <div
                className="ll-mono"
                style={{ fontSize: 17, fontWeight: 600, color: "var(--fg-1)" }}
              >
                {s.uptime}
              </div>
              <div style={{ fontSize: 11, color: "var(--fg-3)" }}>
                {s.note || "uptime · 30d"}
              </div>
            </div>
          ))}
        </div>
      </Card>
    </AdminShell>
  );
}

Object.assign(window, {
  AdminContacts,
  AdminLoans,
  AdminActivity,
  AdminObservability,
});
