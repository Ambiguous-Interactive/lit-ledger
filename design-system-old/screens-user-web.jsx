// User-facing web screens (desktop) — catalog, book detail, my shelf, recs.

function UserCatalog({ layout = "grid", density = "comfortable" }) {
  const filters = ["All", "Fiction", "Tech", "Memoir", "Sci-Fi", "Classic", "Recently added"];
  const [activeFilter, setActiveFilter] = React.useState("All");
  const visible = activeFilter === "All" ? BOOKS : BOOKS.filter(b =>
    activeFilter === "Recently added" ? b.year >= 2018 : b.genre === activeFilter
  );

  return (
    <UserShell active="browse" currentUser={USERS[2]}>
      <div style={{ padding: "32px 36px 48px", maxWidth: 1280, margin: "0 auto" }}>
        <div style={{ display: "flex", alignItems: "flex-end", gap: 16, marginBottom: 24 }}>
          <div style={{ flex: 1 }}>
            <div className="ll-eyebrow">catalogue · 3,247 titles</div>
            <h1 style={{ fontFamily: "var(--font-serif)", fontSize: 42, fontWeight: 500, margin: "6px 0 0", letterSpacing: "-0.025em" }}>
              The shelves.
            </h1>
          </div>
          <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
            <Button variant="secondary" icon="filter" size="sm">Filter</Button>
            <div style={{ display: "flex", background: "var(--bg-card)", border: "1px solid var(--border)", borderRadius: "var(--r-sm)", padding: 2 }}>
              <button style={{ padding: "5px 9px", background: layout === "grid" ? "var(--bg-tint)" : "transparent", border: 0, borderRadius: 4, cursor: "pointer", color: "var(--fg-1)", display: "flex", alignItems: "center" }}>
                <Icon name="grid" size={14} />
              </button>
              <button style={{ padding: "5px 9px", background: layout === "list" ? "var(--bg-tint)" : "transparent", border: 0, borderRadius: 4, cursor: "pointer", color: "var(--fg-2)", display: "flex", alignItems: "center" }}>
                <Icon name="list" size={14} />
              </button>
            </div>
          </div>
        </div>

        {/* filter chips */}
        <div style={{ display: "flex", gap: 6, marginBottom: 28, flexWrap: "wrap" }}>
          {filters.map(f => (
            <button key={f}
              onClick={() => setActiveFilter(f)}
              style={{
                padding: "6px 14px", borderRadius: "var(--r-pill)", border: "1px solid var(--border)",
                background: activeFilter === f ? "var(--fg-1)" : "var(--bg-card)",
                color: activeFilter === f ? "var(--bg-card)" : "var(--fg-2)",
                fontSize: 12.5, fontWeight: 500, cursor: "pointer",
                transition: "background var(--dur-fast)",
              }}>
              {f}
            </button>
          ))}
        </div>

        {layout === "grid" ? (
          <div style={{
            display: "grid",
            gridTemplateColumns: `repeat(auto-fill, minmax(${density === "compact" ? 130 : density === "spacious" ? 180 : 150}px, 1fr))`,
            gap: density === "compact" ? 20 : density === "spacious" ? 40 : 28,
            rowGap: density === "compact" ? 28 : density === "spacious" ? 48 : 36,
          }}>
            {visible.map(b => (
              <div key={b.id} style={{ display: "flex", flexDirection: "column", gap: 10, cursor: "pointer" }}>
                <BookCover book={b} width="100%" style={{ width: "100%", aspectRatio: "2 / 3", height: "auto" }} />
                <div style={{ minHeight: 56 }}>
                  <div style={{ fontSize: 13.5, fontWeight: 600, color: "var(--fg-1)", lineHeight: 1.3, marginTop: 4, textWrap: "balance" }}>
                    {b.title}
                  </div>
                  <div style={{ fontSize: 12, color: "var(--fg-3)", marginTop: 2 }}>{b.author}</div>
                  <div style={{ marginTop: 6 }}>
                    {b.available > 0 ?
                      <Pill tone="ok" size="sm" dot>available</Pill> :
                      <Pill tone="warn" size="sm" dot>all out</Pill>
                    }
                  </div>
                </div>
              </div>
            ))}
          </div>
        ) : (
          <div style={{ background: "var(--bg-card)", border: "1px solid var(--border-subtle)", borderRadius: "var(--r-md)", overflow: "hidden" }}>
            {visible.map((b, i) => (
              <div key={b.id} style={{
                display: "flex", alignItems: "center", gap: 16, padding: "var(--pad-cell)",
                borderBottom: i < visible.length - 1 ? "1px solid var(--border-subtle)" : "none",
                cursor: "pointer",
              }}>
                <BookCover book={b} width={38} />
                <div style={{ flex: 1, minWidth: 0 }}>
                  <div style={{ fontSize: 13.5, fontWeight: 600, color: "var(--fg-1)" }}>{b.title}</div>
                  <div style={{ fontSize: 12, color: "var(--fg-3)" }}>{b.author} · {b.year}</div>
                </div>
                <div style={{ width: 80, fontSize: 11.5, color: "var(--fg-2)" }} className="ll-mono">{b.genre}</div>
                <div style={{ width: 70, fontSize: 11.5, color: "var(--fg-2)" }} className="ll-mono">{b.pages}p</div>
                <Stars rating={b.rating} size={11} />
                {b.available > 0 ?
                  <Pill tone="ok" size="sm" dot>available</Pill> :
                  <Pill tone="warn" size="sm" dot>all out</Pill>
                }
                <Button size="sm" variant="secondary">View</Button>
              </div>
            ))}
          </div>
        )}
      </div>
    </UserShell>
  );
}

// ── Book detail (user view) ────────────────────────────────────────────────
function UserBookDetail({ book = BOOKS[6] }) {
  return (
    <UserShell active="browse" currentUser={USERS[2]}>
      <div style={{ padding: "28px 36px 48px", maxWidth: 1120, margin: "0 auto" }}>
        {/* breadcrumb */}
        <div style={{ display: "flex", alignItems: "center", gap: 6, fontSize: 12.5, color: "var(--fg-3)", marginBottom: 20 }}>
          <span>Browse</span><Icon name="chevron-right" size={12} /><span>Sci-Fi</span><Icon name="chevron-right" size={12} /><span style={{ color: "var(--fg-2)" }}>{book.title}</span>
        </div>

        <div style={{ display: "grid", gridTemplateColumns: "260px 1fr", gap: 48, alignItems: "start" }}>
          {/* cover + actions */}
          <div>
            <BookCover book={book} width={260} style={{ width: 260, boxShadow: "0 12px 32px rgba(74,48,24,0.18), 0 2px 6px rgba(74,48,24,0.12)" }} />
            <div style={{ marginTop: 18, display: "flex", flexDirection: "column", gap: 8 }}>
              {book.available > 0 ? (
                <Button variant="primary" full size="lg" icon="book-open">Check out physical</Button>
              ) : (
                <Button variant="primary" full size="lg" icon="bell">Hold queue · 2 ahead</Button>
              )}
              <Button variant="secondary" full size="md" icon="download">Request digital</Button>
              <Button variant="ghost" full size="md" icon="bookmark">Save to shelf</Button>
            </div>
            <div style={{ marginTop: 18, padding: 14, background: "var(--bg-card)", border: "1px solid var(--border-subtle)", borderRadius: "var(--r-sm)" }}>
              <div className="ll-eyebrow">availability</div>
              <div style={{ marginTop: 8, display: "flex", flexDirection: "column", gap: 6, fontSize: 12.5 }}>
                <div style={{ display: "flex", justifyContent: "space-between" }}>
                  <span style={{ color: "var(--fg-2)" }}>Physical</span>
                  <span className="ll-mono" style={{ color: "var(--fg-1)", fontWeight: 600 }}>{book.available} of {book.physical}</span>
                </div>
                <div style={{ display: "flex", justifyContent: "space-between" }}>
                  <span style={{ color: "var(--fg-2)" }}>Digital</span>
                  <span className="ll-mono" style={{ color: "var(--fg-1)", fontWeight: 600 }}>{book.digital} licenses</span>
                </div>
                <div style={{ display: "flex", justifyContent: "space-between" }}>
                  <span style={{ color: "var(--fg-2)" }}>Shelf</span>
                  <span className="ll-mono" style={{ color: "var(--fg-1)" }}>HQ · floor 3</span>
                </div>
              </div>
            </div>
          </div>

          {/* details */}
          <div>
            <div className="ll-eyebrow">{book.genre} · published {book.year}</div>
            <h1 style={{
              fontFamily: "var(--font-serif)", fontSize: 44, fontWeight: 500, lineHeight: 1.05,
              letterSpacing: "-0.025em", margin: "8px 0 6px", color: "var(--fg-1)", textWrap: "balance",
            }}>
              {book.title}
            </h1>
            <div style={{ fontSize: 17, color: "var(--fg-2)", marginBottom: 16, fontFamily: "var(--font-serif)" }}>
              by <span style={{ color: "var(--fg-1)" }}>{book.author}</span>
            </div>

            <div style={{ display: "flex", gap: 18, alignItems: "center", marginBottom: 24, paddingBottom: 20, borderBottom: "1px solid var(--border-subtle)" }}>
              <div style={{ display: "flex", alignItems: "center", gap: 6 }}>
                <Stars rating={book.rating} size={14} />
                <span className="ll-mono" style={{ fontSize: 12, color: "var(--fg-2)" }}>{book.rating} · 8 ratings</span>
              </div>
              <div style={{ width: 1, height: 16, background: "var(--border)" }} />
              <span className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)" }}>{book.pages} pages · isbn {book.isbn}</span>
            </div>

            <p style={{ fontSize: 15, lineHeight: 1.7, color: "var(--fg-1)", textWrap: "pretty", maxWidth: 640, marginBottom: 28 }}>
              On a thinly-populated planet of forests, mountains, and the occasional steppe, a vast civilization is built around the harvesting of a single substance — and a single boy is sent across the desert to find the family who could change everything. A foundational work of the genre, often cited as the most influential science-fiction novel ever written.
            </p>

            {/* tags */}
            <div style={{ display: "flex", flexWrap: "wrap", gap: 6, marginBottom: 32 }}>
              {["space-opera", "epic", "ecology", "politics", "coming-of-age"].map(t => (
                <Pill key={t} tone="neutral">{t}</Pill>
              ))}
            </div>

            {/* who's reading */}
            <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 16, marginBottom: 28 }}>
              <Card padding={18}>
                <div className="ll-eyebrow" style={{ marginBottom: 10 }}>currently reading</div>
                <div style={{ display: "flex", alignItems: "center", gap: -8 }}>
                  {USERS.slice(0, 3).map((u, i) => (
                    <Avatar key={u.id} user={u} size={28} style={{ marginLeft: i === 0 ? 0 : -8, border: "2px solid var(--bg-card)" }} />
                  ))}
                  <span style={{ marginLeft: 10, fontSize: 12.5, color: "var(--fg-2)" }}>3 teammates</span>
                </div>
              </Card>
              <Card padding={18}>
                <div className="ll-eyebrow" style={{ marginBottom: 10 }}>also recommended</div>
                <div style={{ display: "flex", gap: 6 }}>
                  {[BOOKS[15], BOOKS[22], BOOKS[1]].map(b => <BookCover key={b.id} book={b} width={28} />)}
                </div>
              </Card>
            </div>

            {/* a teammate review */}
            <div className="ll-eyebrow" style={{ marginBottom: 12 }}>notes from teammates</div>
            <Card padding={18}>
              <div style={{ display: "flex", alignItems: "center", gap: 10, marginBottom: 10 }}>
                <Avatar user={USERS[6]} size={28} />
                <div>
                  <div style={{ fontSize: 13, fontWeight: 600 }}>{USERS[6].name}</div>
                  <div className="ll-mono" style={{ fontSize: 11, color: "var(--fg-3)" }}>finished may 18 · ★★★★★</div>
                </div>
              </div>
              <p style={{ fontSize: 14, color: "var(--fg-1)", lineHeight: 1.6, margin: 0 }}>
                Better than I remembered. Read it slow — there's a whole appendix on ecology that's optional but worth it.
              </p>
            </Card>
          </div>
        </div>
      </div>
    </UserShell>
  );
}

// ── My Shelf ───────────────────────────────────────────────────────────────
function UserShelf() {
  const reading = [BOOKS[3], BOOKS[18]];
  const wantToRead = [BOOKS[7], BOOKS[14], BOOKS[19], BOOKS[2]];
  const finished = [BOOKS[8], BOOKS[5], BOOKS[11], BOOKS[16], BOOKS[20]];

  return (
    <UserShell active="shelf" currentUser={USERS[2]}>
      <div style={{ padding: "28px 36px 48px", maxWidth: 1200, margin: "0 auto" }}>
        <div className="ll-eyebrow">your shelf · priya raman</div>
        <h1 style={{ fontFamily: "var(--font-serif)", fontSize: 38, fontWeight: 500, margin: "6px 0 28px", letterSpacing: "-0.02em" }}>
          My shelf.
        </h1>

        {/* currently reading */}
        <section style={{ marginBottom: 36 }}>
          <div style={{ display: "flex", alignItems: "baseline", justifyContent: "space-between", marginBottom: 14 }}>
            <h2 style={{ fontSize: 18, fontWeight: 600, margin: 0 }}>Currently reading</h2>
            <span className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)" }}>{reading.length} books · 1 due in 7 days</span>
          </div>
          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 16 }}>
            {reading.map(b => (
              <Card key={b.id} padding={20}>
                <div style={{ display: "flex", gap: 16 }}>
                  <BookCover book={b} width={80} />
                  <div style={{ flex: 1 }}>
                    <div style={{ fontSize: 15, fontWeight: 600 }}>{b.title}</div>
                    <div style={{ fontSize: 12.5, color: "var(--fg-3)", marginBottom: 12 }}>{b.author}</div>
                    <div style={{ height: 4, background: "var(--bg-tint)", borderRadius: 2, overflow: "hidden", marginBottom: 6 }}>
                      <div style={{ width: "62%", height: "100%", background: "var(--accent)" }} />
                    </div>
                    <div style={{ display: "flex", justifyContent: "space-between", fontSize: 11.5, color: "var(--fg-2)" }} className="ll-mono">
                      <span>page 382 / {b.pages}</span><span>due jun 9</span>
                    </div>
                    <div style={{ display: "flex", gap: 6, marginTop: 14 }}>
                      <Button size="sm" variant="secondary" icon="return">Return</Button>
                      <Button size="sm" variant="ghost">Renew</Button>
                    </div>
                  </div>
                </div>
              </Card>
            ))}
          </div>
        </section>

        {/* want to read */}
        <section style={{ marginBottom: 36 }}>
          <div style={{ display: "flex", alignItems: "baseline", justifyContent: "space-between", marginBottom: 14 }}>
            <h2 style={{ fontSize: 18, fontWeight: 600, margin: 0 }}>Want to read</h2>
            <span className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)" }}>{wantToRead.length} books</span>
          </div>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(140px, 1fr))", gap: 24 }}>
            {wantToRead.map(b => (
              <div key={b.id} style={{ display: "flex", flexDirection: "column", gap: 8 }}>
                <BookCover book={b} width="100%" style={{ width: "100%", aspectRatio: "2/3", height: "auto" }} />
                <div style={{ fontSize: 13, fontWeight: 600, lineHeight: 1.3 }}>{b.title}</div>
                <div style={{ fontSize: 11.5, color: "var(--fg-3)" }}>{b.author}</div>
                {b.available > 0 ? <Pill tone="ok" size="sm" dot>available</Pill> : <Pill tone="warn" size="sm" dot>all out</Pill>}
              </div>
            ))}
          </div>
        </section>

        {/* finished */}
        <section>
          <div style={{ display: "flex", alignItems: "baseline", justifyContent: "space-between", marginBottom: 14 }}>
            <h2 style={{ fontSize: 18, fontWeight: 600, margin: 0 }}>Finished this year</h2>
            <span className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)" }}>{finished.length} books · 1,847 pages</span>
          </div>
          <Card padding={0}>
            {finished.map((b, i) => (
              <div key={b.id} style={{
                display: "flex", alignItems: "center", gap: 14, padding: "12px 18px",
                borderBottom: i < finished.length - 1 ? "1px solid var(--border-subtle)" : "none",
              }}>
                <BookCover book={b} width={34} />
                <div style={{ flex: 1 }}>
                  <div style={{ fontSize: 13.5, fontWeight: 600 }}>{b.title}</div>
                  <div style={{ fontSize: 12, color: "var(--fg-3)" }}>{b.author}</div>
                </div>
                <Stars rating={4 + (i % 2) * 0.5} size={11} />
                <span className="ll-mono" style={{ fontSize: 11.5, color: "var(--fg-3)", width: 80, textAlign: "right" }}>
                  {["mar 14", "feb 02", "jan 28", "jan 12", "jan 04"][i]}
                </span>
              </div>
            ))}
          </Card>
        </section>
      </div>
    </UserShell>
  );
}

// ── Recommendations (user view) ────────────────────────────────────────────
function UserRecommendations() {
  const sections = [
    { title: "Because you finished The Pragmatic Programmer", books: [BOOKS[3], BOOKS[13], BOOKS[18]] },
    { title: "Teammates also borrowed", books: [BOOKS[15], BOOKS[5], BOOKS[16], BOOKS[6]] },
    { title: "New on the shelf", books: [BOOKS[22], BOOKS[19], BOOKS[10], BOOKS[14]] },
  ];

  return (
    <UserShell active="recs" currentUser={USERS[2]}>
      <div style={{ padding: "28px 36px 48px", maxWidth: 1200, margin: "0 auto" }}>
        <div className="ll-eyebrow">for you</div>
        <h1 style={{ fontFamily: "var(--font-serif)", fontSize: 38, fontWeight: 500, margin: "6px 0 32px", letterSpacing: "-0.02em" }}>
          Picks for Priya.
        </h1>

        {sections.map((s, idx) => (
          <section key={idx} style={{ marginBottom: 40 }}>
            <h2 style={{ fontSize: 17, fontWeight: 600, margin: "0 0 14px" }}>{s.title}</h2>
            <div style={{ display: "grid", gridTemplateColumns: `repeat(${s.books.length}, 1fr)`, gap: 16 }}>
              {s.books.map(b => (
                <Card key={b.id} padding={16} hoverable>
                  <BookCover book={b} width="100%" style={{ width: "100%", aspectRatio: "2/3", height: "auto", marginBottom: 12 }} />
                  <div style={{ fontSize: 14, fontWeight: 600, lineHeight: 1.3, marginBottom: 4 }}>{b.title}</div>
                  <div style={{ fontSize: 12, color: "var(--fg-3)", marginBottom: 10 }}>{b.author}</div>
                  <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                    {b.available > 0 ? <Pill tone="ok" size="sm" dot>available</Pill> : <Pill tone="warn" size="sm" dot>all out</Pill>}
                    <span style={{ flex: 1 }} />
                    <Button size="sm" variant="ghost" icon="bookmark" />
                  </div>
                </Card>
              ))}
            </div>
          </section>
        ))}
      </div>
    </UserShell>
  );
}

Object.assign(window, { UserCatalog, UserBookDetail, UserShelf, UserRecommendations });
