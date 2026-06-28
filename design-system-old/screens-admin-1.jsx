// Admin screens — dashboard, library, contacts, loans, overdue, activity, observability.

// ── Refined Dashboard ──────────────────────────────────────────────────────
function AdminDashboard() {
  const stats = [
    { label: "Total titles", value: "3,247", trend: "+12 this week", icon: "book", tone: "neutral" },
    { label: "Active loans", value: "47", trend: "of 64 copies out", icon: "swap", tone: "ok" },
    { label: "Overdue", value: "3", trend: "longest 9d · ines park", icon: "alert", tone: "warn" },
    { label: "Pending requests", value: "8", trend: "2 awaiting approval", icon: "bookmark", tone: "info" },
  ];

  return (
    <AdminShell active="dashboard" currentUser={USERS[0]} status="reconnecting">
      {/* page header */}
      <div style={{ display: "flex", alignItems: "flex-start", justifyContent: "space-between", marginBottom: 28 }}>
        <div>
          <h1 style={{ fontFamily: "var(--font-serif)", fontSize: 38, fontWeight: 500, margin: 0, letterSpacing: "-0.02em" }}>
            Dashboard
          </h1>
          <p style={{ color: "var(--fg-2)", margin: "6px 0 0", fontSize: 14 }}>
            Welcome back, Maya. Here's what's moving today.
          </p>
        </div>
        <div className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)" }}>
          tuesday · may 26, 2026 · 14:32 pt
        </div>
      </div>

      {/* stat strip */}
      <div style={{ display: "grid", gridTemplateColumns: "repeat(4, 1fr)", gap: 16, marginBottom: 28 }}>
        {stats.map(s => (
          <Card key={s.label} padding={20}>
            <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", marginBottom: 14 }}>
              <span className="ll-eyebrow">{s.label}</span>
              <div style={{ width: 28, height: 28, borderRadius: 6, background: "var(--bg-tint)", color: "var(--fg-2)", display: "grid", placeItems: "center" }}>
                <Icon name={s.icon} size={15} />
              </div>
            </div>
            <div className="ll-mono" style={{ fontSize: 32, fontWeight: 600, color: "var(--fg-1)", letterSpacing: "-0.025em", lineHeight: 1 }}>
              {s.value}
            </div>
            <div style={{ fontSize: 12, color: "var(--fg-3)", marginTop: 8 }}>{s.trend}</div>
          </Card>
        ))}
      </div>

      {/* two-column layout */}
      <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 16, marginBottom: 16 }}>
        {/* active loans */}
        <Card padding={0}>
          <div style={{ padding: "18px 22px", borderBottom: "1px solid var(--border-subtle)", display: "flex", justifyContent: "space-between", alignItems: "center" }}>
            <div>
              <div className="ll-eyebrow">queue · 10 active</div>
              <h2 style={{ fontSize: 17, fontWeight: 600, margin: "4px 0 0" }}>Today's loans</h2>
            </div>
            <Button variant="ghost" size="sm" iconRight="arrow-right">View all</Button>
          </div>
          <div>
            {LOANS.slice(0, 5).map((l, i) => {
              const b = BOOKS.find(x => x.id === l.bookId);
              const u = USERS.find(x => x.id === l.userId);
              return (
                <div key={l.id} style={{ display: "flex", alignItems: "center", gap: 12, padding: "12px 22px", borderBottom: i < 4 ? "1px solid var(--border-subtle)" : "none" }}>
                  <BookCover book={b} width={32} />
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <div style={{ fontSize: 13, fontWeight: 600, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{b.title}</div>
                    <div style={{ fontSize: 11.5, color: "var(--fg-3)", display: "flex", alignItems: "center", gap: 4 }}>
                      <Avatar user={u} size={14} /> {u.name}
                    </div>
                  </div>
                  <Pill tone={l.kind === "digital" ? "info" : "neutral"} size="sm">{l.kind}</Pill>
                  <span className="ll-mono" style={{ fontSize: 11, color: l.status === "overdue" ? "var(--error-500)" : "var(--fg-3)", width: 72, textAlign: "right" }}>
                    due {l.dueDate.slice(5)}
                  </span>
                </div>
              );
            })}
          </div>
        </Card>

        {/* requests */}
        <Card padding={0}>
          <div style={{ padding: "18px 22px", borderBottom: "1px solid var(--border-subtle)", display: "flex", justifyContent: "space-between", alignItems: "center" }}>
            <div>
              <div className="ll-eyebrow">requests · 3 pending</div>
              <h2 style={{ fontSize: 17, fontWeight: 600, margin: "4px 0 0" }}>Awaiting your call</h2>
            </div>
            <Button variant="ghost" size="sm" iconRight="arrow-right">All</Button>
          </div>
          <div>
            {REQUESTS.map((r, i) => {
              const b = BOOKS.find(x => x.id === r.bookId);
              const u = USERS.find(x => x.id === r.userId);
              return (
                <div key={r.id} style={{ padding: "16px 22px", borderBottom: i < REQUESTS.length - 1 ? "1px solid var(--border-subtle)" : "none" }}>
                  <div style={{ display: "flex", alignItems: "center", gap: 12, marginBottom: 10 }}>
                    <BookCover book={b} width={32} />
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <div style={{ fontSize: 13, fontWeight: 600 }}>{b.title}</div>
                      <div style={{ fontSize: 11.5, color: "var(--fg-3)" }}>
                        {u.name} wants <span className="ll-mono">{r.format}</span> · {r.requested.slice(5)}
                      </div>
                    </div>
                    <Pill tone={r.status === "approved" ? "ok" : "warn"} size="sm" dot>{r.status}</Pill>
                  </div>
                  <div style={{ display: "flex", gap: 6, paddingLeft: 44 }}>
                    <Button size="sm" variant="primary">Approve</Button>
                    <Button size="sm" variant="ghost">Decline</Button>
                  </div>
                </div>
              );
            })}
          </div>
        </Card>
      </div>

      {/* lower row — recently added + overdue + recommendations callout */}
      <div style={{ display: "grid", gridTemplateColumns: "1.4fr 1fr", gap: 16 }}>
        <Card padding={20}>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "baseline", marginBottom: 14 }}>
            <div>
              <div className="ll-eyebrow">recently added</div>
              <h2 style={{ fontSize: 16, fontWeight: 600, margin: "2px 0 0" }}>This month's intake</h2>
            </div>
            <span className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)" }}>12 books</span>
          </div>
          <div style={{ display: "flex", gap: 14, overflowX: "auto", paddingBottom: 4 }}>
            {BOOKS.slice(-8).map(b => (
              <div key={b.id} style={{ flex: "0 0 86px" }}>
                <BookCover book={b} width={86} />
                <div style={{ fontSize: 11.5, fontWeight: 600, marginTop: 8, lineHeight: 1.25, overflow: "hidden", display: "-webkit-box", WebkitLineClamp: 2, WebkitBoxOrient: "vertical" }}>{b.title}</div>
              </div>
            ))}
          </div>
        </Card>

        <Card padding={20} style={{ background: "var(--warn-bg)", border: "1px solid var(--warn-500)" }}>
          <div style={{ display: "flex", alignItems: "center", gap: 8, marginBottom: 10 }}>
            <Icon name="alert" size={16} style={{ color: "var(--warn-500)" }} />
            <span className="ll-eyebrow" style={{ color: "var(--warn-500)" }}>action · 3 overdue</span>
          </div>
          <div style={{ fontFamily: "var(--font-serif)", fontSize: 22, fontWeight: 500, color: "var(--fg-1)", lineHeight: 1.2, marginBottom: 14, letterSpacing: "-0.01em" }}>
            Two books are over a week late. Time for a friendly nudge.
          </div>
          <div style={{ display: "flex", gap: 8 }}>
            <Button variant="primary" size="sm">Send reminder</Button>
            <Button variant="ghost" size="sm">View list</Button>
          </div>
        </Card>
      </div>
    </AdminShell>
  );
}

// ── Library management (admin catalog) ─────────────────────────────────────
function AdminLibrary() {
  return (
    <AdminShell active="library" currentUser={USERS[0]}>
      <div style={{ display: "flex", alignItems: "flex-end", justifyContent: "space-between", marginBottom: 22 }}>
        <div>
          <h1 style={{ fontFamily: "var(--font-serif)", fontSize: 34, fontWeight: 500, margin: 0, letterSpacing: "-0.02em" }}>
            Library
          </h1>
          <p style={{ color: "var(--fg-2)", margin: "4px 0 0", fontSize: 13.5 }} className="ll-mono">
            3,247 titles · 4,891 copies · 12 shelves
          </p>
        </div>
        <div style={{ display: "flex", gap: 8 }}>
          <Button variant="secondary" icon="upload" size="md">Import</Button>
          <Button variant="secondary" icon="download" size="md">Export</Button>
        </div>
      </div>

      {/* filter row */}
      <div style={{ display: "flex", gap: 8, marginBottom: 16, alignItems: "center" }}>
        <div style={{ flex: 1, maxWidth: 360 }}>
          <Input icon="search" placeholder="Search titles, authors, ISBN…" full />
        </div>
        <Button variant="secondary" size="md" icon="filter">Genre · all</Button>
        <Button variant="secondary" size="md" icon="filter">Status · all</Button>
        <Button variant="secondary" size="md" icon="filter">Shelf · all</Button>
        <div style={{ flex: 1 }} />
        <span className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)" }}>24 of 3,247 shown</span>
      </div>

      {/* table */}
      <Card padding={0}>
        <div style={{
          display: "grid",
          gridTemplateColumns: "44px 2.4fr 1fr 60px 70px 100px 100px 32px",
          padding: "10px 18px", background: "var(--bg-tint)", borderBottom: "1px solid var(--border-subtle)",
          fontSize: 10.5, fontWeight: 600, letterSpacing: "0.06em", textTransform: "uppercase", color: "var(--fg-3)",
        }}>
          <div></div>
          <div>Title</div>
          <div>Author</div>
          <div>Year</div>
          <div>Pages</div>
          <div>Copies</div>
          <div>Status</div>
          <div></div>
        </div>
        {BOOKS.slice(0, 14).map((b, i) => (
          <div key={b.id} style={{
            display: "grid",
            gridTemplateColumns: "44px 2.4fr 1fr 60px 70px 100px 100px 32px",
            alignItems: "center", padding: "10px 18px",
            borderBottom: i < 13 ? "1px solid var(--border-subtle)" : "none",
            fontSize: 13, gap: 8,
          }}>
            <BookCover book={b} width={28} />
            <div>
              <div style={{ fontWeight: 600, color: "var(--fg-1)" }}>{b.title}</div>
              <div className="ll-mono" style={{ fontSize: 10.5, color: "var(--fg-3)" }}>{b.id} · isbn {b.isbn.slice(-8)}</div>
            </div>
            <div style={{ color: "var(--fg-2)" }}>{b.author}</div>
            <div className="ll-mono" style={{ color: "var(--fg-2)" }}>{b.year}</div>
            <div className="ll-mono" style={{ color: "var(--fg-2)" }}>{b.pages}</div>
            <div className="ll-mono" style={{ color: "var(--fg-2)" }}>
              <span style={{ color: "var(--fg-1)", fontWeight: 600 }}>{b.available}</span>/{b.physical} · <span style={{ color: "var(--info-500)" }}>{b.digital}d</span>
            </div>
            <div>
              {b.available === 0 ?
                <Pill tone="warn" size="sm" dot>all out</Pill> :
                b.available === b.physical ?
                  <Pill tone="ok" size="sm" dot>shelved</Pill> :
                  <Pill tone="info" size="sm" dot>active</Pill>
              }
            </div>
            <Icon name="more" size={16} style={{ color: "var(--fg-3)", cursor: "pointer" }} />
          </div>
        ))}
      </Card>

      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginTop: 14, fontSize: 12, color: "var(--fg-3)" }}>
        <span className="ll-mono">showing 1–14 of 3,247</span>
        <div style={{ display: "flex", gap: 4 }}>
          <Button size="sm" variant="ghost" icon="chevron-left" />
          <Button size="sm" variant="secondary">1</Button>
          <Button size="sm" variant="ghost">2</Button>
          <Button size="sm" variant="ghost">3</Button>
          <span style={{ padding: "0 6px", color: "var(--fg-3)" }}>…</span>
          <Button size="sm" variant="ghost">232</Button>
          <Button size="sm" variant="ghost" iconRight="chevron-right" />
        </div>
      </div>
    </AdminShell>
  );
}

// ── Admin book detail / catalog editor ─────────────────────────────────────
function AdminBookEdit({ book = BOOKS[6] }) {
  return (
    <AdminShell active="library" currentUser={USERS[0]}>
      <div style={{ display: "flex", alignItems: "center", gap: 8, fontSize: 13, color: "var(--fg-3)", marginBottom: 18 }}>
        <a href="#" onClick={e=>e.preventDefault()} style={{ color: "var(--fg-2)", textDecoration: "none" }}>Library</a>
        <Icon name="chevron-right" size={12} />
        <span className="ll-mono" style={{ color: "var(--fg-3)" }}>{book.id}</span>
        <Icon name="chevron-right" size={12} />
        <span style={{ color: "var(--fg-1)", fontWeight: 600 }}>{book.title}</span>
      </div>

      <div style={{ display: "grid", gridTemplateColumns: "240px 1fr", gap: 36, alignItems: "start" }}>
        <div>
          <BookCover book={book} width={240} style={{ width: 240 }} />
          <Button variant="ghost" full size="sm" icon="edit" style={{ marginTop: 12 }}>Replace cover</Button>
        </div>

        <div>
          <div style={{ display: "flex", alignItems: "flex-start", justifyContent: "space-between", marginBottom: 22 }}>
            <div style={{ flex: 1 }}>
              <div className="ll-eyebrow">editing</div>
              <h1 style={{ fontFamily: "var(--font-serif)", fontSize: 30, fontWeight: 500, margin: "6px 0 0", letterSpacing: "-0.02em" }}>
                {book.title}
              </h1>
              <div style={{ fontSize: 14, color: "var(--fg-2)", marginTop: 4 }}>{book.author}</div>
            </div>
            <div style={{ display: "flex", gap: 8 }}>
              <Button variant="ghost" size="md">Discard</Button>
              <Button variant="primary" size="md" icon="check">Save changes</Button>
            </div>
          </div>

          {/* tabs */}
          <div style={{ display: "flex", gap: 0, borderBottom: "1px solid var(--border-subtle)", marginBottom: 22 }}>
            {["Details", "Copies & licenses", "Loan history", "Reviews"].map((t, i) => (
              <div key={t} style={{
                padding: "10px 18px", fontSize: 13.5, fontWeight: 600, cursor: "pointer",
                color: i === 0 ? "var(--fg-1)" : "var(--fg-3)",
                borderBottom: i === 0 ? "2px solid var(--accent)" : "2px solid transparent",
                marginBottom: -1,
              }}>{t}</div>
            ))}
          </div>

          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 16, marginBottom: 16 }}>
            <Field label="Title" value={book.title} />
            <Field label="Author(s)" value={book.author} />
            <Field label="ISBN" value={book.isbn} mono />
            <Field label="Year published" value={book.year} mono />
            <Field label="Genre" value={book.genre} />
            <Field label="Pages" value={book.pages} mono />
          </div>

          <Field label="Description" textarea value="On a thinly-populated planet of forests, mountains, and the occasional steppe, a vast civilization is built around the harvesting of a single substance — and a single boy is sent across the desert to find the family who could change everything." />

          <h3 style={{ fontSize: 14, fontWeight: 600, marginTop: 28, marginBottom: 12 }}>Copies on the shelf</h3>
          <Card padding={0}>
            {[
              { id: "cp1", shelf: "HQ · Floor 3", barcode: "ll-0024-001", status: "available" },
              { id: "cp2", shelf: "HQ · Floor 3", barcode: "ll-0024-002", status: "available" },
              { id: "cp3", shelf: "HQ · Floor 3", barcode: "ll-0024-003", status: "checked-out", borrower: "Nadia V." },
              { id: "cp4", shelf: "HQ · Maya's office", barcode: "ll-0024-004", status: "available" },
            ].map((c, i) => (
              <div key={c.id} style={{ display: "grid", gridTemplateColumns: "1fr 1.2fr 1fr 1fr 32px", padding: "10px 16px", borderBottom: i < 3 ? "1px solid var(--border-subtle)" : "none", alignItems: "center", fontSize: 12.5 }}>
                <span className="ll-mono">{c.barcode}</span>
                <span style={{ color: "var(--fg-2)" }}>{c.shelf}</span>
                <Pill tone={c.status === "available" ? "ok" : "info"} size="sm" dot>{c.status}</Pill>
                <span style={{ color: "var(--fg-2)", fontSize: 12 }}>{c.borrower || "—"}</span>
                <Icon name="more" size={15} style={{ color: "var(--fg-3)" }} />
              </div>
            ))}
          </Card>
          <Button variant="ghost" size="sm" icon="plus" style={{ marginTop: 8 }}>Add copy</Button>
        </div>
      </div>
    </AdminShell>
  );
}

function Field({ label, value, mono, textarea }) {
  return (
    <div>
      <div className="ll-eyebrow" style={{ marginBottom: 6 }}>{label}</div>
      {textarea ? (
        <textarea defaultValue={value} style={{
          width: "100%", minHeight: 88, padding: "10px 12px", background: "var(--bg-elev)",
          border: "1px solid var(--border)", borderRadius: "var(--r-sm)", color: "var(--fg-1)",
          fontSize: 13, fontFamily: "var(--font-sans)", resize: "vertical", outline: 0,
          lineHeight: 1.5,
        }} />
      ) : (
        <input defaultValue={value} style={{
          width: "100%", padding: "9px 12px", background: "var(--bg-elev)",
          border: "1px solid var(--border)", borderRadius: "var(--r-sm)", color: "var(--fg-1)",
          fontSize: 13, fontFamily: mono ? "var(--font-mono)" : "var(--font-sans)", outline: 0,
        }} />
      )}
    </div>
  );
}

Object.assign(window, { AdminDashboard, AdminLibrary, AdminBookEdit });
