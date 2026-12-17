// admin-core.jsx — dashboard, library catalog, book detail/edit, contacts.
// Content-only (the router wraps these in <AdminShell>).

function formatOverdueLoanMessage(count) {
  if (count === 0) {
    return "nothing overdue. the shelves are in good order.";
  }
  return count === 1
    ? "1 loan is overdue. time for a friendly nudge."
    : `${count} loans are overdue. time for a friendly nudge.`;
}

function AdminDashboard({ nav }) {
  const st = useStore();
  const pending = st.requests.filter((r) => r.status === "queued");
  const overdue = st.loans.filter((l) => l.status === "overdue");
  const activeLoans = st.loans.filter((l) => l.status !== "overdue");
  const syncing = st.syncJobs.filter(
    (j) => j.state === "syncing" || j.state === "queued",
  );

  return (
    <div className="ll-anim-in">
      <div
        style={{
          display: "flex",
          alignItems: "flex-start",
          justifyContent: "space-between",
          marginBottom: 24,
        }}
      >
        <div>
          <h1 className="ll-display" style={{ fontSize: 38, margin: 0 }}>
            dashboard
          </h1>
          <p style={{ color: "var(--fg-2)", margin: "6px 0 0", fontSize: 14 }}>
            welcome back, Maya. here's what's moving today.
          </p>
        </div>
        <div className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)" }}>
          tue · may 26, 2026 · 14:32 pt
        </div>
      </div>

      <div style={{ marginBottom: 24 }}>
        <StatRail
          stats={[
            {
              label: "total titles",
              value: "3,247",
              trend: "+12 this week",
              icon: "book",
            },
            {
              label: "active loans",
              value: String(activeLoans.length),
              trend: `${overdue.length} overdue`,
              icon: "swap",
              tone: "ok",
            },
            {
              label: "pending requests",
              value: String(pending.length),
              trend: st.settings.requestsEnabled
                ? "requests on"
                : "requests off",
              icon: "bookmark",
              tone: "info",
            },
            {
              label: "sync jobs",
              value: String(syncing.length),
              trend: syncing.length ? "in flight" : "idle",
              icon: "sync",
              tone: "warn",
            },
          ]}
        />
      </div>

      <div
        style={{
          display: "grid",
          gridTemplateColumns: "1fr 1fr",
          gap: 16,
          marginBottom: 16,
        }}
      >
        {/* requests → the live loop */}
        <Card padding={0}>
          <div
            style={{
              padding: "16px 20px",
              borderBottom: "1px solid var(--border-subtle)",
              display: "flex",
              justifyContent: "space-between",
              alignItems: "center",
            }}
          >
            <div>
              <div className="ll-eyebrow">
                requests · {pending.length} pending
              </div>
              <h2
                className="ll-heading"
                style={{ fontSize: 17, margin: "4px 0 0" }}
              >
                awaiting your call
              </h2>
            </div>
            <Button
              variant="ghost"
              size="sm"
              iconRight="arrow-right"
              onClick={() => nav("requests")}
            >
              all
            </Button>
          </div>
          <div>
            {pending.length === 0 && (
              <EmptyState
                icon="check"
                title="queue is clear"
                body="no digital requests waiting on you."
              />
            )}
            {pending.slice(0, 4).map((r, i) => {
              const b = st.bookById(r.bookId),
                u = st.userById(r.userId);
              return (
                <div
                  key={r.id}
                  style={{
                    padding: "13px 20px",
                    borderBottom:
                      i < Math.min(pending.length, 4) - 1
                        ? "1px solid var(--border-subtle)"
                        : "none",
                    display: "flex",
                    alignItems: "center",
                    gap: 12,
                  }}
                >
                  <BookCover book={b} width={30} />
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <div
                      style={{
                        fontSize: 13,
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
                      style={{ fontSize: 10.5, color: "var(--fg-3)" }}
                    >
                      {u.name.split(" ")[0].toLowerCase()} · {r.format}
                    </div>
                  </div>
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
              );
            })}
          </div>
        </Card>

        {/* sync activity */}
        <Card padding={0}>
          <div
            style={{
              padding: "16px 20px",
              borderBottom: "1px solid var(--border-subtle)",
              display: "flex",
              justifyContent: "space-between",
              alignItems: "center",
            }}
          >
            <div>
              <div
                className="ll-eyebrow"
                style={{ display: "flex", alignItems: "center", gap: 8 }}
              >
                ebook sync{" "}
                {syncing.length > 0 && (
                  <span className="ll-led" style={{ width: 6, height: 6 }} />
                )}
              </div>
              <h2
                className="ll-heading"
                style={{ fontSize: 17, margin: "4px 0 0" }}
              >
                fulfillment engine
              </h2>
            </div>
            <Button
              variant="ghost"
              size="sm"
              iconRight="arrow-right"
              onClick={() => nav("sync")}
            >
              queue
            </Button>
          </div>
          <div>
            {st.syncJobs.slice(0, 5).map((j, i) => (
              <JobRow
                key={j.id}
                job={j}
                onRetry={st.retryJob}
                last={i === Math.min(st.syncJobs.length, 5) - 1}
              />
            ))}
          </div>
        </Card>
      </div>

      <div
        style={{ display: "grid", gridTemplateColumns: "1.5fr 1fr", gap: 16 }}
      >
        <Card padding={20}>
          <div
            style={{
              display: "flex",
              justifyContent: "space-between",
              alignItems: "baseline",
              marginBottom: 14,
            }}
          >
            <div>
              <div className="ll-eyebrow">recently added</div>
              <h2
                className="ll-heading"
                style={{ fontSize: 16, margin: "2px 0 0" }}
              >
                this month's intake
              </h2>
            </div>
            <Button variant="ghost" size="sm" onClick={() => nav("library")}>
              library
            </Button>
          </div>
          <div
            style={{
              display: "flex",
              gap: 14,
              overflowX: "auto",
              paddingBottom: 4,
            }}
            className="ll-scroll"
          >
            {st.books.slice(-9).map((b) => (
              <div
                key={b.id}
                style={{ flex: "0 0 80px", cursor: "pointer" }}
                onClick={() => nav("book", b.id)}
              >
                <BookCover book={b} width={80} />
                <div
                  style={{
                    fontSize: 11,
                    fontWeight: 600,
                    marginTop: 7,
                    lineHeight: 1.2,
                    height: 26,
                    overflow: "hidden",
                    display: "-webkit-box",
                    WebkitLineClamp: 2,
                    WebkitBoxOrient: "vertical",
                  }}
                >
                  {b.title}
                </div>
              </div>
            ))}
          </div>
        </Card>

        <Card
          padding={20}
          style={{
            background: overdue.length ? "var(--warn-bg)" : "var(--bg-card)",
            border: overdue.length
              ? "1px solid var(--warn-500)"
              : "1px solid var(--border-subtle)",
          }}
        >
          <div
            style={{
              display: "flex",
              alignItems: "center",
              gap: 8,
              marginBottom: 10,
            }}
          >
            <Icon name="alert" size={16} style={{ color: "var(--warn-fg)" }} />
            <span className="ll-eyebrow" style={{ color: "var(--warn-fg)" }}>
              action · {overdue.length} overdue
            </span>
          </div>
          <div
            className="ll-heading"
            style={{
              fontSize: 20,
              color: "var(--fg-1)",
              lineHeight: 1.25,
              marginBottom: 14,
            }}
          >
            {formatOverdueLoanMessage(overdue.length)}
          </div>
          <div style={{ display: "flex", gap: 8 }}>
            <Button
              variant="primary"
              size="sm"
              onClick={() => {
                st.toast("reminders sent", "info");
              }}
            >
              send reminder
            </Button>
            <Button variant="ghost" size="sm" onClick={() => nav("loans")}>
              view list
            </Button>
          </div>
        </Card>
      </div>
    </div>
  );
}

// ── Library catalog ─────────────────────────────────────────────────────────
function AdminLibrary({ nav }) {
  const st = useStore();
  const [q, setQ] = React.useState("");
  const [view, setView] = React.useState("table");
  const books = st.books.filter(
    (b) => !q || (b.title + b.author).toLowerCase().includes(q.toLowerCase()),
  );

  return (
    <div className="ll-anim-in">
      <OpHeader
        title="library"
        subtitle={`3,247 titles · 4,891 copies · 12 shelves · showing ${books.length}`}
        actions={
          <>
            <Segmented
              value={view}
              onChange={setView}
              size="sm"
              options={[
                { value: "table", label: "table", icon: "list" },
                { value: "grid", label: "grid", icon: "grid" },
              ]}
            />
            <Button
              variant="secondary"
              icon="package"
              onClick={() => nav("import")}
            >
              import
            </Button>
            <Button
              variant="primary"
              icon="plus"
              onClick={() => st.toast("add-book form (stub)", "info")}
            >
              add book
            </Button>
          </>
        }
      />

      <div
        style={{
          display: "flex",
          gap: 8,
          marginBottom: 16,
          alignItems: "center",
        }}
      >
        <div style={{ flex: 1, maxWidth: 360 }}>
          <Input
            icon="search"
            placeholder="search titles, authors, ISBN…"
            value={q}
            onChange={setQ}
            full
          />
        </div>
        <Button variant="secondary" size="md" icon="filter">
          genre
        </Button>
        <Button variant="secondary" size="md" icon="filter">
          status
        </Button>
        <div style={{ flex: 1 }} />
        <span
          className="ll-mono"
          style={{ fontSize: 12, color: "var(--fg-3)" }}
        >
          {books.length} of 3,247
        </span>
      </div>

      {view === "grid" ? (
        <div
          style={{
            display: "grid",
            gridTemplateColumns: "repeat(auto-fill, minmax(150px, 1fr))",
            gap: "var(--grid-gap)",
            rowGap: 32,
          }}
        >
          {books.map((b) => (
            <BookCard
              key={b.id}
              book={b}
              onOpen={() => nav("book", b.id)}
              requestsEnabled={st.settings.requestsEnabled}
            />
          ))}
        </div>
      ) : (
        <Card padding={0}>
          <div
            style={{
              display: "grid",
              gridTemplateColumns: "40px 2.4fr 1fr 56px 64px 110px 96px 30px",
              padding: "10px 18px",
              background: "var(--bg-tint)",
              borderBottom: "1px solid var(--border-subtle)",
            }}
          >
            {[
              "",
              "title",
              "author",
              "year",
              "pages",
              "copies",
              "status",
              "",
            ].map((h, i) => (
              <span key={i} className="ll-eyebrow">
                {h}
              </span>
            ))}
          </div>
          {books.map((b, i) => (
            <div
              key={b.id}
              onClick={() => nav("book", b.id)}
              style={{
                display: "grid",
                gridTemplateColumns: "40px 2.4fr 1fr 56px 64px 110px 96px 30px",
                alignItems: "center",
                padding: "10px 18px",
                borderBottom:
                  i < books.length - 1
                    ? "1px solid var(--border-subtle)"
                    : "none",
                fontSize: 13,
                gap: 8,
                cursor: "pointer",
              }}
              onMouseOver={(e) =>
                (e.currentTarget.style.background = "var(--bg-hover)")
              }
              onMouseOut={(e) =>
                (e.currentTarget.style.background = "transparent")
              }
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
                  {b.id} · {b.isbn.slice(-10)}
                </div>
              </div>
              <div
                style={{
                  color: "var(--fg-2)",
                  overflow: "hidden",
                  textOverflow: "ellipsis",
                  whiteSpace: "nowrap",
                }}
              >
                {b.author}
              </div>
              <div className="ll-mono" style={{ color: "var(--fg-2)" }}>
                {b.year}
              </div>
              <div className="ll-mono" style={{ color: "var(--fg-2)" }}>
                {b.pages}
              </div>
              <div className="ll-mono" style={{ color: "var(--fg-2)" }}>
                <span style={{ color: "var(--fg-1)", fontWeight: 600 }}>
                  {b.available}
                </span>
                /{b.physical} ·{" "}
                <span style={{ color: "var(--info-500)" }}>{b.digital}d</span>
              </div>
              <div>
                {b.available === 0 ? (
                  <Pill tone="warn" size="sm" dot>
                    all out
                  </Pill>
                ) : b.available === b.physical ? (
                  <Pill tone="ok" size="sm" dot>
                    shelved
                  </Pill>
                ) : (
                  <Pill tone="info" size="sm" dot>
                    active
                  </Pill>
                )}
              </div>
              <Icon
                name="chevron-right"
                size={15}
                style={{ color: "var(--fg-3)" }}
              />
            </div>
          ))}
        </Card>
      )}
    </div>
  );
}

// ── Book detail / edit (admin) ──────────────────────────────────────────────
function AdminBookDetail({ bookId, nav }) {
  const st = useStore();
  const book = st.bookById(bookId) || st.books[6];
  const [tab, setTab] = React.useState("details");
  const copies = [
    { barcode: "ll-0024-001", shelf: "HQ · floor 3", status: "available" },
    { barcode: "ll-0024-002", shelf: "HQ · floor 3", status: "available" },
    {
      barcode: "ll-0024-003",
      shelf: "HQ · floor 3",
      status: "checked-out",
      borrower: "Nadia V.",
    },
    {
      barcode: "ll-0024-004",
      shelf: "HQ · Maya's office",
      status: "available",
    },
  ];
  return (
    <div className="ll-anim-in">
      <div
        style={{
          display: "flex",
          alignItems: "center",
          gap: 8,
          fontSize: 13,
          color: "var(--fg-3)",
          marginBottom: 18,
        }}
      >
        <button
          onClick={() => nav("library")}
          style={{
            background: "none",
            border: "none",
            color: "var(--fg-2)",
            cursor: "pointer",
            padding: 0,
            fontFamily: "var(--font-sans)",
            fontSize: 13,
          }}
        >
          library
        </button>
        <Icon name="chevron-right" size={12} />
        <span className="ll-mono">{book.id}</span>
        <Icon name="chevron-right" size={12} />
        <span style={{ color: "var(--fg-1)", fontWeight: 600 }}>
          {book.title}
        </span>
      </div>
      <div
        style={{
          display: "grid",
          gridTemplateColumns: "230px 1fr",
          gap: 36,
          alignItems: "start",
        }}
      >
        <div>
          <BookCover book={book} width={230} style={{ width: 230 }} />
          <Button
            variant="secondary"
            full
            size="sm"
            icon="edit"
            style={{ marginTop: 12 }}
          >
            replace cover
          </Button>
          <Card padding={16} style={{ marginTop: 12 }}>
            <div className="ll-eyebrow" style={{ marginBottom: 8 }}>
              availability
            </div>
            <KV
              label="physical"
              value={`${book.available} of ${book.physical}`}
              mono
            />
            <KV label="digital licenses" value={book.digital} mono />
            <KV label="shelf" value="HQ · floor 3" />
            <KV
              label="storage"
              value={STORAGE_BACKENDS[st.settings.storageBackend].label}
            />
          </Card>
        </div>
        <div>
          <div
            style={{
              display: "flex",
              alignItems: "flex-start",
              justifyContent: "space-between",
              marginBottom: 20,
            }}
          >
            <div style={{ flex: 1 }}>
              <div className="ll-eyebrow">editing</div>
              <h1
                className="ll-display"
                style={{ fontSize: 30, margin: "6px 0 0" }}
              >
                {book.title}
              </h1>
              <div style={{ fontSize: 14, color: "var(--fg-2)", marginTop: 4 }}>
                {book.author}
              </div>
            </div>
            <div style={{ display: "flex", gap: 8 }}>
              <Button variant="ghost" onClick={() => nav("library")}>
                discard
              </Button>
              <Button
                variant="primary"
                icon="check"
                onClick={() => {
                  st.toast("changes saved");
                  nav("library");
                }}
              >
                save
              </Button>
            </div>
          </div>
          <div
            style={{
              display: "flex",
              borderBottom: "1px solid var(--border-subtle)",
              marginBottom: 20,
            }}
          >
            {["details", "copies", "loan history", "reviews"].map((t) => (
              <button
                key={t}
                onClick={() => setTab(t)}
                style={{
                  padding: "10px 16px",
                  fontSize: 13.5,
                  fontWeight: 600,
                  cursor: "pointer",
                  background: "none",
                  border: "none",
                  color: tab === t ? "var(--fg-1)" : "var(--fg-3)",
                  borderBottom:
                    tab === t
                      ? "2px solid var(--accent)"
                      : "2px solid transparent",
                  marginBottom: -1,
                  fontFamily: "var(--font-sans)",
                }}
              >
                {t}
              </button>
            ))}
          </div>
          {tab === "details" && (
            <div
              style={{
                display: "grid",
                gridTemplateColumns: "1fr 1fr",
                gap: 16,
              }}
            >
              <AdminField label="title" value={book.title} />
              <AdminField label="author(s)" value={book.author} />
              <AdminField label="ISBN" value={book.isbn} mono />
              <AdminField label="year" value={book.year} mono />
              <AdminField label="genre" value={book.genre} />
              <AdminField label="pages" value={book.pages} mono />
              <div style={{ gridColumn: "1 / -1" }}>
                <AdminField
                  label="description"
                  textarea
                  value="A foundational work of the genre, set on a desert planet where a single substance shapes a civilization."
                />
              </div>
            </div>
          )}
          {tab === "copies" && (
            <Card padding={0}>
              {copies.map((c, i) => (
                <div
                  key={c.barcode}
                  style={{
                    display: "grid",
                    gridTemplateColumns: "1fr 1.2fr 1fr 1fr 30px",
                    padding: "11px 16px",
                    borderBottom:
                      i < copies.length - 1
                        ? "1px solid var(--border-subtle)"
                        : "none",
                    alignItems: "center",
                    fontSize: 12.5,
                  }}
                >
                  <span className="ll-mono">{c.barcode}</span>
                  <span style={{ color: "var(--fg-2)" }}>{c.shelf}</span>
                  <span>
                    <Pill
                      tone={c.status === "available" ? "ok" : "info"}
                      size="sm"
                      dot
                    >
                      {c.status}
                    </Pill>
                  </span>
                  <span style={{ color: "var(--fg-2)", fontSize: 12 }}>
                    {c.borrower || "—"}
                  </span>
                  <Icon
                    name="more"
                    size={15}
                    style={{ color: "var(--fg-3)" }}
                  />
                </div>
              ))}
            </Card>
          )}
          {(tab === "loan history" || tab === "reviews") && (
            <EmptyState
              icon={tab === "reviews" ? "star" : "swap"}
              title={`${tab} (stub)`}
              body="wired in the full build."
            />
          )}
        </div>
      </div>
    </div>
  );
}

function AdminField({ label, value, mono, textarea }) {
  return (
    <div>
      <div className="ll-eyebrow" style={{ marginBottom: 6 }}>
        {label}
      </div>
      {textarea ? (
        <textarea
          defaultValue={value}
          style={{
            width: "100%",
            minHeight: 80,
            padding: "10px 12px",
            background: "var(--bg-elevated)",
            border: "1px solid var(--border)",
            borderRadius: "var(--r-input)",
            color: "var(--fg-1)",
            fontSize: 13,
            fontFamily: "var(--font-sans)",
            resize: "vertical",
            outline: "none",
            lineHeight: 1.5,
          }}
        />
      ) : (
        <input
          defaultValue={value}
          style={{
            width: "100%",
            padding: "9px 12px",
            background: "var(--bg-elevated)",
            border: "1px solid var(--border)",
            borderRadius: "var(--r-input)",
            color: "var(--fg-1)",
            fontSize: 13,
            fontFamily: mono ? "var(--font-mono)" : "var(--font-sans)",
            outline: "none",
          }}
        />
      )}
    </div>
  );
}

// ── Contacts ────────────────────────────────────────────────────────────────
function AdminContacts({ nav }) {
  const st = useStore();
  return (
    <div className="ll-anim-in">
      <OpHeader
        title="contacts"
        subtitle="12 members · 1 admin · 0 invited"
        actions={
          <>
            <Button variant="secondary" icon="users">
              roles
            </Button>
            <Button
              variant="primary"
              icon="plus"
              onClick={() => st.toast("invite sent", "info")}
            >
              invite member
            </Button>
          </>
        }
      />
      <div style={{ display: "flex", gap: 8, marginBottom: 16, maxWidth: 360 }}>
        <Input icon="search" placeholder="search members…" full />
      </div>
      <Card padding={0}>
        <div
          style={{
            display: "grid",
            gridTemplateColumns: "2fr 2fr 90px 80px 110px 30px",
            padding: "10px 18px",
            background: "var(--bg-tint)",
            borderBottom: "1px solid var(--border-subtle)",
          }}
        >
          {["name", "email", "role", "loans", "joined", ""].map((h, i) => (
            <span key={i} className="ll-eyebrow">
              {h}
            </span>
          ))}
        </div>
        {USERS.map((u, i) => {
          const cnt = st.loansFor(u.id).length;
          return (
            <div
              key={u.id}
              style={{
                display: "grid",
                gridTemplateColumns: "2fr 2fr 90px 80px 110px 30px",
                alignItems: "center",
                padding: "11px 18px",
                borderBottom:
                  i < USERS.length - 1
                    ? "1px solid var(--border-subtle)"
                    : "none",
                fontSize: 13,
                gap: 8,
              }}
              onMouseOver={(e) =>
                (e.currentTarget.style.background = "var(--bg-hover)")
              }
              onMouseOut={(e) =>
                (e.currentTarget.style.background = "transparent")
              }
            >
              <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
                <Avatar user={u} size={30} />
                <div>
                  <div style={{ fontWeight: 600 }}>{u.name}</div>
                  <div
                    className="ll-mono"
                    style={{ fontSize: 10, color: "var(--fg-3)" }}
                  >
                    {u.id}
                  </div>
                </div>
              </div>
              <div
                className="ll-mono"
                style={{
                  color: "var(--fg-2)",
                  fontSize: 12,
                  overflow: "hidden",
                  textOverflow: "ellipsis",
                  whiteSpace: "nowrap",
                }}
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
                  color: cnt > 3 ? "var(--accent)" : "var(--fg-2)",
                  fontWeight: cnt > 3 ? 600 : 500,
                }}
              >
                {cnt}
              </div>
              <div
                className="ll-mono"
                style={{ color: "var(--fg-3)", fontSize: 12 }}
              >
                {u.joined}
              </div>
              <Icon
                name="more"
                size={16}
                style={{ color: "var(--fg-3)", cursor: "pointer" }}
              />
            </div>
          );
        })}
      </Card>
    </div>
  );
}

Object.assign(window, {
  AdminDashboard,
  AdminLibrary,
  AdminBookDetail,
  AdminContacts,
  AdminField,
});
