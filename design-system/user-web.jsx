// user-web.jsx — patron web: catalog, book detail, continue-reading strip.
// Shelf / loans / recs live in user-library.jsx; settings in user-settings.jsx.

const PATRON = () => USERS[2]; // Priya

// shown on browse + shelf: pick up where you left off (digital, in progress)
function ContinueReading({ nav }) {
  const st = useStore();
  const items = st.loansFor(CURRENT_PATRON).filter((l) => l.kind === "digital" && (l.progress || 0) > 0 && (l.progress || 0) < 1);
  if (!items.length) return null;
  return (
    <section style={{ marginBottom: 30 }}>
      <div className="ll-eyebrow" style={{ marginBottom: 12 }}>continue reading</div>
      <div style={{ display: "flex", gap: 14, flexWrap: "wrap" }}>
        {items.map((l) => {
          const b = st.bookById(l.bookId);
          return (
            <Card key={l.id} padding={14} hoverable onClick={() => nav("reader", b.id, { loanId: l.id, back: "browse" })} style={{ display: "flex", gap: 14, width: 360, maxWidth: "100%", cursor: "pointer" }}>
              <BookCover book={b} width={56} />
              <div style={{ flex: 1, minWidth: 0, display: "flex", flexDirection: "column", justifyContent: "center" }}>
                <div style={{ fontSize: 13.5, fontWeight: 600, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{b.title}</div>
                <div style={{ fontSize: 11.5, color: "var(--fg-3)", marginBottom: 8 }}>{b.author}</div>
                <Progress value={l.progress} />
                <div className="ll-mono" style={{ fontSize: 10.5, color: "var(--fg-3)", marginTop: 6, display: "flex", justifyContent: "space-between" }}>
                  <span>{Math.round(l.progress * 100)}% · {l.downloaded ? "offline" : "streaming"}</span>
                  <span style={{ color: "var(--accent)", fontWeight: 600 }}>continue →</span>
                </div>
              </div>
            </Card>
          );
        })}
      </div>
    </section>
  );
}

function UserCatalog({ nav }) {
  const st = useStore();
  const [view, setView] = React.useState("grid");
  const [filter, setFilter] = React.useState("All");
  const filters = ["All", "Available", "Fiction", "Tech", "Sci-Fi", "Memoir", "Recently added"];
  const books = st.books.filter((b) => {
    if (filter === "All") return true;
    if (filter === "Available") return b.available > 0 || st.digitalFree(b) > 0;
    if (filter === "Recently added") return b.year >= 2018;
    return b.genre === filter;
  });
  return (
    <div className="ll-anim-in" style={{ padding: "30px 36px 56px", maxWidth: 1280, margin: "0 auto" }}>
      <ContinueReading nav={nav} />
      <div style={{ display: "flex", alignItems: "flex-end", gap: 16, marginBottom: 22 }}>
        <div style={{ flex: 1 }}>
          <div className="ll-eyebrow">catalogue · 3,247 titles</div>
          <h1 className="ll-display" style={{ fontSize: 42, margin: "6px 0 0" }}>the shelves</h1>
        </div>
        <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
          {st.settings.requestsEnabled && <Button size="sm" variant="secondary" icon="plus" onClick={() => nav("request")}>request a book</Button>}
          <Segmented value={view} onChange={setView} size="sm" options={[{ value: "grid", label: "grid", icon: "grid" }, { value: "list", label: "list", icon: "list" }]} />
        </div>
      </div>

      <div style={{ display: "flex", gap: 6, marginBottom: 26, flexWrap: "wrap" }}>
        {filters.map((f) => (
          <button key={f} onClick={() => setFilter(f)} style={{ padding: "6px 14px", borderRadius: "var(--r-pill)", border: "1px solid var(--border)", background: filter === f ? "var(--fg-1)" : "var(--bg-card)", color: filter === f ? "var(--bg-card)" : "var(--fg-2)", fontSize: 12.5, fontWeight: 500, cursor: "pointer", fontFamily: "var(--font-sans)" }}>{f}</button>
        ))}
      </div>

      {view === "grid" ? (
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(155px, 1fr))", gap: "var(--grid-gap)", rowGap: 36 }}>
          {books.map((b) => <BookCard key={b.id} book={b} onOpen={() => nav("book", b.id)} requestsEnabled={st.settings.requestsEnabled} footer={catalogFooter(st, b)} />)}
        </div>
      ) : (
        <Card padding={0}>
          {books.map((b, i) => (
            <div key={b.id} onClick={() => nav("book", b.id)} style={{ display: "flex", alignItems: "center", gap: 16, padding: "var(--pad-cell)", borderBottom: i < books.length - 1 ? "1px solid var(--border-subtle)" : "none", cursor: "pointer" }}
              onMouseOver={(e) => (e.currentTarget.style.background = "var(--bg-hover)")} onMouseOut={(e) => (e.currentTarget.style.background = "transparent")}>
              <BookCover book={b} width={38} />
              <div style={{ flex: 1, minWidth: 0 }}><div style={{ fontSize: 13.5, fontWeight: 600 }}>{b.title}</div><div style={{ fontSize: 12, color: "var(--fg-3)" }}>{b.author} · {b.year}</div></div>
              <span className="ll-mono" style={{ width: 80, fontSize: 11.5, color: "var(--fg-2)" }}>{b.genre}</span>
              <Stars rating={b.rating} size={11} />
              {catalogFooter(st, b)}
              <Button size="sm" variant="secondary">view</Button>
            </div>
          ))}
        </Card>
      )}
    </div>
  );
}

// status chip for a catalog card, reflecting the patron's real options
function catalogFooter(st, b) {
  const mine = st.myDigitalLoan(b.id);
  if (mine) return <Pill tone="accent" size="sm" dot>in your library</Pill>;
  if (b.available > 0) return <Pill tone="ok" size="sm" dot>available</Pill>;
  if (st.digitalFree(b) > 0) return <Pill tone="info" size="sm" dot>borrow digital</Pill>;
  if (b.digital > 0 && st.settings.requestsEnabled) return <Pill tone="warn" size="sm" dot>request</Pill>;
  return <Pill tone="neutral" size="sm" dot>all out</Pill>;
}

function UserBookDetail({ bookId, nav }) {
  const st = useStore();
  const book = st.bookById(bookId) || st.books[6];
  const physAvail = book.available > 0;
  const myLoan = st.myDigitalLoan(book.id);
  const free = st.digitalFree(book);
  const reqOn = st.settings.requestsEnabled;
  const myReq = st.requests.find((r) => r.bookId === book.id && r.userId === CURRENT_PATRON && ["queued", "approved"].includes(r.status));
  const audio = hasAudio(book);
  const openReader = () => nav("reader", book.id, { loanId: myLoan?.id, back: "book" });
  const formats = ["epub", "pdf"].concat(audio ? ["audio"] : []);

  return (
    <div className="ll-anim-in" style={{ padding: "26px 36px 56px", maxWidth: 1120, margin: "0 auto" }}>
      <div style={{ display: "flex", alignItems: "center", gap: 6, fontSize: 12.5, color: "var(--fg-3)", marginBottom: 20 }}>
        <button onClick={() => nav("browse")} style={{ background: "none", border: "none", color: "var(--fg-2)", cursor: "pointer", padding: 0, fontFamily: "var(--font-sans)", fontSize: 12.5 }}>browse</button>
        <Icon name="chevron-right" size={12} /><span>{book.genre}</span><Icon name="chevron-right" size={12} /><span style={{ color: "var(--fg-2)" }}>{book.title}</span>
      </div>
      <div style={{ display: "grid", gridTemplateColumns: "260px 1fr", gap: 48, alignItems: "start" }}>
        <div>
          <BookCover book={book} width={260} style={{ width: 260, boxShadow: "0 12px 32px rgba(0,0,0,0.2), 0 2px 6px rgba(0,0,0,0.12)" }} />

          {/* action stack — reflects real state */}
          <div style={{ marginTop: 18, display: "flex", flexDirection: "column", gap: 8 }}>
            {myLoan ? (
              <>
                <Button variant="primary" full size="lg" icon="book-open" onClick={openReader}>read now</Button>
                <div style={{ display: "flex", gap: 8 }}>
                  {audio && <Button variant="secondary" icon="headphones" style={{ flex: 1 }} onClick={() => nav("listen", book.id, { back: "book" })}>listen</Button>}
                  {myLoan.downloaded
                    ? <Button variant="soft" icon="offline" style={{ flex: 1 }} onClick={() => st.toast("available offline · " + (myLoan.fileSize || "2.6 MB"), "info")}>offline</Button>
                    : <Button variant="secondary" icon="download" style={{ flex: 1 }} onClick={() => st.downloadLoan(myLoan.id)}>download</Button>}
                </div>
                <Button variant="ghost" full icon="return" onClick={() => st.returnLoan(myLoan.id)}>return early</Button>
              </>
            ) : (
              <>
                {physAvail && <Button variant="primary" full size="lg" icon="book-open" onClick={() => nav("checkout", book.id)}>check out physical</Button>}
                {book.digital > 0 && (
                  free > 0
                    ? <Button variant={physAvail ? "secondary" : "primary"} full size={physAvail ? "md" : "lg"} icon="download" onClick={() => st.borrowDigital(book.id)}>borrow digital · read instantly</Button>
                    : myReq
                      ? <Button variant="soft" full size={physAvail ? "md" : "lg"} icon={myReq.status === "approved" ? "sync" : "clock"} onClick={() => nav("loans", "holds")}>{myReq.status === "approved" ? "syncing your copy…" : `on hold · #${myReq.position || 1} in line`}</Button>
                      : reqOn
                        ? <Button variant={physAvail ? "secondary" : "primary"} full size={physAvail ? "md" : "lg"} icon="clock" onClick={() => nav("hold", book.id)}>place a hold</Button>
                        : <div style={{ fontSize: 11.5, color: "var(--fg-4)", padding: "8px 2px" }}>holds are turned off by the library.</div>
                )}
                {!physAvail && book.digital === 0 && <Button variant="secondary" full size="lg" icon="bell" onClick={() => st.toast("we'll notify you when a copy is free", "info")}>join the hold list</Button>}
              </>
            )}
            <Button variant="ghost" full icon="bookmark" onClick={() => st.saveToShelf(book.id)}>save to shelf</Button>
            {st.settings.requestsEnabled && <button onClick={() => nav("request")} style={{ background: "none", border: "none", color: "var(--fg-3)", fontSize: 11.5, cursor: "pointer", padding: "6px 0 0", fontFamily: "var(--font-sans)", textAlign: "center", lineHeight: 1.4 }}>not on our shelves? <span style={{ color: "var(--accent)", fontWeight: 600 }}>request a book →</span></button>}
          </div>

          <Card padding={16} style={{ marginTop: 16 }}>
            <div className="ll-eyebrow" style={{ marginBottom: 8 }}>availability</div>
            <KV label="physical" value={`${book.available} of ${book.physical}`} mono valueColor={physAvail ? "var(--ok-500)" : "var(--warn-500)"} />
            <KV label="digital" value={`${free} of ${book.digital} free`} mono valueColor={free > 0 ? "var(--ok-500)" : "var(--warn-500)"} />
            <KV label="formats" value={formats.join(" · ")} />
            <KV label="shelf" value="HQ · floor 3" />
          </Card>
        </div>

        <div>
          <div className="ll-eyebrow">{book.genre} · published {book.year}</div>
          <h1 className="ll-display" style={{ fontSize: 44, margin: "8px 0 6px" }}>{book.title}</h1>
          <div style={{ fontSize: 17, color: "var(--fg-2)", marginBottom: 16, fontFamily: "var(--font-display)" }}>by <span style={{ color: "var(--fg-1)" }}>{book.author}</span></div>
          <div style={{ display: "flex", gap: 14, alignItems: "center", marginBottom: 24, paddingBottom: 20, borderBottom: "1px solid var(--border-subtle)", flexWrap: "wrap" }}>
            <div style={{ display: "flex", alignItems: "center", gap: 6 }}><Stars rating={book.rating} size={14} /><span className="ll-mono" style={{ fontSize: 12, color: "var(--fg-2)" }}>{book.rating} · 8 ratings</span></div>
            <div style={{ width: 1, height: 16, background: "var(--border)" }} />
            <span className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)" }}>{book.pages} pages · isbn {book.isbn}</span>
            {formats.map((f) => <Pill key={f} tone="neutral" size="sm">{f === "audio" ? <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}><Icon name="headphones" size={11} /> audio</span> : f}</Pill>)}
          </div>
          <p style={{ fontSize: 15, lineHeight: 1.7, color: "var(--fg-1)", textWrap: "pretty", maxWidth: 640, marginBottom: 28 }}>
            A celebrated work in the {book.genre.toLowerCase()} canon. {book.title} follows its characters across a richly imagined world, balancing big ideas with the small, human moments that make them land. A frequent staff pick and one of the most-borrowed titles on the shelf.
          </p>
          <div style={{ display: "flex", flexWrap: "wrap", gap: 6, marginBottom: 32 }}>
            {["staff pick", book.genre.toLowerCase(), "award-winner", "book club"].map((t) => <Pill key={t} tone="neutral">{t}</Pill>)}
          </div>
          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 16, marginBottom: 28 }}>
            <Card padding={18}>
              <div className="ll-eyebrow" style={{ marginBottom: 10 }}>currently reading</div>
              <div style={{ display: "flex", alignItems: "center" }}>
                {USERS.slice(0, 3).map((u, i) => <Avatar key={u.id} user={u} size={28} style={{ marginLeft: i === 0 ? 0 : -8, border: "2px solid var(--bg-card)" }} />)}
                <span style={{ marginLeft: 10, fontSize: 12.5, color: "var(--fg-2)" }}>3 teammates</span>
              </div>
            </Card>
            <Card padding={18}>
              <div className="ll-eyebrow" style={{ marginBottom: 10 }}>also recommended</div>
              <div style={{ display: "flex", gap: 6 }}>{[st.books[15], st.books[22], st.books[1]].map((b) => <BookCover key={b.id} book={b} width={28} />)}</div>
            </Card>
          </div>
          <div className="ll-eyebrow" style={{ marginBottom: 12 }}>a note from a teammate</div>
          <Card padding={18}>
            <div style={{ display: "flex", alignItems: "center", gap: 10, marginBottom: 10 }}>
              <Avatar user={USERS[6]} size={28} />
              <div><div style={{ fontSize: 13, fontWeight: 600 }}>{USERS[6].name}</div><div className="ll-mono" style={{ fontSize: 11, color: "var(--fg-3)" }}>finished may 18 · ★★★★★</div></div>
            </div>
            <p style={{ fontSize: 14, color: "var(--fg-1)", lineHeight: 1.6, margin: 0 }}>Better than I remembered. Read it slow — worth every page.</p>
          </Card>
        </div>
      </div>
    </div>
  );
}

Object.assign(window, { UserCatalog, UserBookDetail, ContinueReading, catalogFooter, PATRON });
