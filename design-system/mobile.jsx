// mobile.jsx — interactive patron mobile app inside <IOSDevice>. Shares the
// store with web; full parity: reader, audiobook, borrow / hold / request-a-book,
// downloads, and settings.

const STATUS_PAD = 50;

function MobileApp() {
  const [route, setRoute] = React.useState({ screen: "browse" });
  const nav = (screen, id, extra) => setRoute({ screen, id, extra });
  const tab = ["browse", "shelf", "loans", "recs"].includes(route.screen) ? route.screen : null;

  let body;
  switch (route.screen) {
    case "browse": body = <MBrowse nav={nav} />; break;
    case "book": body = <MDetail bookId={route.id} nav={nav} />; break;
    case "checkout": body = <MCheckout bookId={route.id} nav={nav} />; break;
    case "hold": body = <MHold bookId={route.id} nav={nav} />; break;
    case "request": body = <MRequestBook nav={nav} />; break;
    case "reader": body = <MReader bookId={route.id} loanId={route.extra?.loanId} nav={nav} back={route.extra?.back} />; break;
    case "listen": body = <MListen bookId={route.id} nav={nav} back={route.extra?.back} />; break;
    case "settings": body = <MSettings nav={nav} />; break;
    case "shelf": body = <MShelf nav={nav} />; break;
    case "loans": body = <MLoans nav={nav} />; break;
    case "recs": body = <MRecs nav={nav} />; break;
    default: body = <MBrowse nav={nav} />;
  }

  return (
    <div className="ll-root" style={{ display: "flex", flexDirection: "column", height: "100%" }}>
      <div style={{ height: STATUS_PAD, flex: `0 0 ${STATUS_PAD}px`, background: "var(--bg-canvas)" }} />
      <div style={{ flex: 1, minHeight: 0, display: "flex", flexDirection: "column", position: "relative" }}>{body}</div>
      {tab && <MobileTabBar active={tab} onNav={nav} />}
    </div>
  );
}

// continue-reading strip
function MContinue({ nav }) {
  const st = useStore();
  const items = st.loansFor(CURRENT_PATRON).filter((l) => l.kind === "digital" && (l.progress || 0) > 0 && (l.progress || 0) < 1);
  if (!items.length) return null;
  return (
    <div style={{ marginBottom: 18 }}>
      <div className="ll-eyebrow" style={{ marginBottom: 10 }}>continue reading</div>
      {items.map((l) => {
        const b = st.bookById(l.bookId);
        return (
          <Card key={l.id} padding={12} hoverable onClick={() => nav("reader", b.id, { loanId: l.id, back: "browse" })} style={{ marginBottom: 10 }}>
            <div style={{ display: "flex", gap: 12, alignItems: "center" }}>
              <BookCover book={b} width={42} />
              <div style={{ flex: 1, minWidth: 0 }}>
                <div style={{ fontSize: 13, fontWeight: 600, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{b.title}</div>
                <div style={{ margin: "7px 0 5px" }}><Progress value={l.progress} /></div>
                <div className="ll-mono" style={{ fontSize: 10, color: "var(--fg-3)", display: "flex", justifyContent: "space-between" }}><span>{Math.round(l.progress * 100)}%</span><span style={{ color: "var(--accent)", fontWeight: 600 }}>continue →</span></div>
              </div>
            </div>
          </Card>
        );
      })}
    </div>
  );
}

function MBrowse({ nav }) {
  const st = useStore();
  const [filter, setFilter] = React.useState("All");
  const filters = ["All", "Available", "Fiction", "Tech", "Sci-Fi"];
  const books = st.books.filter((b) => filter === "All" ? true : filter === "Available" ? (b.available > 0 || st.digitalFree(b) > 0) : b.genre === filter);
  return (
    <>
      <MobileTopBar large title="library" trailing={
        <div style={{ display: "flex", gap: 6 }}>
          <button style={mobileIconBtn} onClick={() => nav("settings")}><Icon name="settings" size={16} /></button>
          <button style={mobileIconBtn}><Icon name="bell" size={16} /></button>
        </div>
      } />
      <div style={{ padding: "2px 18px 10px" }}>
        <Input icon="search" placeholder="search the library…" full />
        <div style={{ display: "flex", gap: 6, marginTop: 10, overflowX: "auto", paddingBottom: 2 }} className="ll-scroll">
          {filters.map((f) => <button key={f} onClick={() => setFilter(f)} style={{ padding: "5px 12px", borderRadius: 999, border: "1px solid var(--border)", background: filter === f ? "var(--fg-1)" : "var(--bg-card)", color: filter === f ? "var(--bg-card)" : "var(--fg-2)", fontSize: 12, fontWeight: 500, whiteSpace: "nowrap", cursor: "pointer", fontFamily: "var(--font-sans)" }}>{f}</button>)}
        </div>
      </div>
      <div className="ll-scroll" style={{ flex: 1, padding: "0 18px 18px" }}>
        <MContinue nav={nav} />
        {st.settings.requestsEnabled && (
          <button onClick={() => nav("request")} style={{ display: "flex", alignItems: "center", gap: 10, width: "100%", padding: "12px 14px", marginBottom: 18, background: "var(--bg-card)", border: "1px dashed var(--border-strong)", borderRadius: "var(--r-card)", cursor: "pointer", fontFamily: "var(--font-sans)", textAlign: "left" }}>
            <div style={{ width: 30, height: 30, borderRadius: "var(--r-chip)", background: "var(--accent-soft)", color: "var(--accent)", display: "grid", placeItems: "center", flex: "0 0 30px" }}><Icon name="plus" size={15} /></div>
            <div style={{ flex: 1 }}><div style={{ fontSize: 12.5, fontWeight: 600, color: "var(--fg-1)" }}>request a book</div><div style={{ fontSize: 11, color: "var(--fg-3)" }}>not on our shelves? ask us to add it</div></div>
            <Icon name="chevron-right" size={16} style={{ color: "var(--fg-3)" }} />
          </button>
        )}
        <div className="ll-eyebrow" style={{ marginBottom: 10 }}>browse · {books.length}</div>
        <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr 1fr", gap: 14, rowGap: 20 }}>
          {books.map((b) => (
            <div key={b.id} onClick={() => nav("book", b.id)} style={{ cursor: "pointer" }}>
              <BookCover book={b} width="100%" style={{ width: "100%", aspectRatio: "2/3", height: "auto" }} />
              <div style={{ fontSize: 11, fontWeight: 600, marginTop: 6, lineHeight: 1.25, height: 27, overflow: "hidden", display: "-webkit-box", WebkitLineClamp: 2, WebkitBoxOrient: "vertical" }}>{b.title}</div>
            </div>
          ))}
        </div>
      </div>
    </>
  );
}

function MDetail({ bookId, nav }) {
  const st = useStore();
  const book = st.bookById(bookId) || st.books[6];
  const physAvail = book.available > 0;
  const myLoan = st.myDigitalLoan(book.id);
  const free = st.digitalFree(book);
  const reqOn = st.settings.requestsEnabled;
  const myReq = st.requests.find((r) => r.bookId === book.id && r.userId === CURRENT_PATRON && ["queued", "approved"].includes(r.status));
  const audio = hasAudio(book);
  const openReader = () => nav("reader", book.id, { loanId: myLoan?.id, back: "book" });

  return (
    <>
      <MobileTopBar leading={<button style={mobileIconBtn} onClick={() => nav("browse")}><Icon name="chevron-left" size={17} /></button>} trailing={<button style={mobileIconBtn} onClick={() => st.saveToShelf(book.id)}><Icon name="bookmark" size={16} /></button>} />
      <div className="ll-scroll" style={{ flex: 1, padding: "8px 22px 16px", textAlign: "center" }}>
        <BookCover book={book} width={150} style={{ width: 150, margin: "10px auto 20px", boxShadow: "0 16px 36px rgba(0,0,0,0.25)" }} />
        <div className="ll-eyebrow">{book.genre} · {book.year}</div>
        <h1 className="ll-display" style={{ fontSize: 25, margin: "6px 0 4px", lineHeight: 1.1 }}>{book.title}</h1>
        <div style={{ fontSize: 14, color: "var(--fg-2)" }}>{book.author}</div>
        <div style={{ display: "flex", justifyContent: "center", alignItems: "center", gap: 14, marginTop: 14, paddingTop: 14, borderTop: "1px solid var(--border-subtle)" }}>
          <div><Stars rating={book.rating} size={12} /><div className="ll-mono" style={{ fontSize: 10, color: "var(--fg-3)", marginTop: 2 }}>{book.rating}</div></div>
          <div style={{ width: 1, height: 26, background: "var(--border-subtle)" }} />
          <div><div className="ll-mono" style={{ fontSize: 14, fontWeight: 600 }}>{book.pages}</div><div style={{ fontSize: 10, color: "var(--fg-3)" }}>pages</div></div>
          <div style={{ width: 1, height: 26, background: "var(--border-subtle)" }} />
          <div><div className="ll-mono" style={{ fontSize: 14, fontWeight: 600, color: physAvail ? "var(--ok-500)" : "var(--warn-500)" }}>{book.available}/{book.physical}</div><div style={{ fontSize: 10, color: "var(--fg-3)" }}>copies</div></div>
        </div>
        <div style={{ display: "flex", justifyContent: "center", gap: 5, marginTop: 14, flexWrap: "wrap" }}>
          {["epub", "pdf"].concat(audio ? ["audio"] : []).map((f) => <Pill key={f} tone="neutral" size="sm">{f}</Pill>)}
        </div>
        <p style={{ fontSize: 13, lineHeight: 1.6, color: "var(--fg-1)", textAlign: "left", marginTop: 18, textWrap: "pretty" }}>A celebrated work in the {book.genre.toLowerCase()} canon — a frequent staff pick and one of the most-borrowed titles on the shelf.</p>
        {reqOn && <button onClick={() => nav("request")} style={{ background: "none", border: "none", color: "var(--fg-3)", fontSize: 11.5, cursor: "pointer", padding: "14px 0 0", fontFamily: "var(--font-sans)" }}>not on our shelves? <span style={{ color: "var(--accent)", fontWeight: 600 }}>request a book →</span></button>}
      </div>
      <div style={{ padding: "12px 18px 18px", background: "var(--bg-canvas)", borderTop: "1px solid var(--border-subtle)", display: "flex", flexDirection: "column", gap: 8 }}>
        {myLoan ? (
          <>
            <Button variant="primary" full size="lg" icon="book-open" onClick={openReader}>read now</Button>
            <div style={{ display: "flex", gap: 8 }}>
              {audio && <Button variant="secondary" icon="headphones" style={{ flex: 1 }} onClick={() => nav("listen", book.id, { back: "book" })}>listen</Button>}
              {myLoan.downloaded
                ? <Button variant="soft" icon="offline" style={{ flex: 1 }} onClick={() => st.toast("available offline", "info")}>offline</Button>
                : <Button variant="secondary" icon="download" style={{ flex: 1 }} onClick={() => st.downloadLoan(myLoan.id)}>download</Button>}
            </div>
          </>
        ) : physAvail ? (
          <>
            <Button variant="primary" full size="lg" icon="book-open" onClick={() => nav("checkout", book.id)}>check out</Button>
            {free > 0 && <Button variant="secondary" full icon="download" onClick={() => st.borrowDigital(book.id)}>borrow digital</Button>}
          </>
        ) : free > 0 ? (
          <Button variant="primary" full size="lg" icon="download" onClick={() => st.borrowDigital(book.id)}>borrow digital · read now</Button>
        ) : myReq ? (
          <Button variant="soft" full size="lg" icon="clock" onClick={() => nav("loans")}>on hold · #{myReq.position || 1} in line</Button>
        ) : reqOn ? (
          <Button variant="primary" full size="lg" icon="clock" onClick={() => nav("hold", book.id)}>place a hold</Button>
        ) : (
          <Button variant="secondary" full size="lg" disabled>all copies out</Button>
        )}
      </div>
    </>
  );
}

function MCheckout({ bookId, nav }) {
  const st = useStore();
  const book = st.bookById(bookId) || st.books[6];
  const [done, setDone] = React.useState(false);
  const due = new Date(2026, 4, 26); due.setDate(due.getDate() + st.settings.physicalLoanDays);
  const dueStr = due.toLocaleDateString("en-US", { month: "short", day: "numeric" });
  return (
    <>
      <MobileTopBar title={done ? "" : "confirm"} leading={!done && <button style={mobileIconBtn} onClick={() => nav("book", bookId)}><Icon name="chevron-left" size={17} /></button>} />
      <div className="ll-scroll" style={{ flex: 1, padding: 18 }}>
        {!done ? (
          <>
            <Card padding={16} style={{ marginBottom: 14 }}>
              <div style={{ display: "flex", gap: 14 }}><BookCover book={book} width={72} /><div style={{ flex: 1 }}><div style={{ fontSize: 15, fontWeight: 600 }}>{book.title}</div><div style={{ fontSize: 12, color: "var(--fg-2)", marginBottom: 8 }}>{book.author}</div><Pill tone="ok" size="sm" dot>available</Pill></div></div>
            </Card>
            <Card padding={0}>
              {[["location", "pickup at", "HQ · floor 3"], ["calendar", "due", dueStr], ["clock", "length", `${st.settings.physicalLoanDays} days`]].map(([ic, l, v], i) => (
                <div key={l} style={{ display: "flex", alignItems: "center", gap: 12, padding: "12px 14px", borderBottom: i < 2 ? "1px solid var(--border-subtle)" : "none" }}>
                  <div style={{ width: 30, height: 30, borderRadius: "var(--r-chip)", background: "var(--accent-soft)", color: "var(--accent)", display: "grid", placeItems: "center" }}><Icon name={ic} size={14} /></div>
                  <div style={{ flex: 1, fontSize: 13, color: "var(--fg-2)" }}>{l}</div>
                  <div className="ll-mono" style={{ fontSize: 13, fontWeight: 600 }}>{v}</div>
                </div>
              ))}
            </Card>
          </>
        ) : (
          <div style={{ textAlign: "center", paddingTop: 12 }}>
            <div style={{ display: "inline-flex", padding: 12, background: "var(--ok-bg)", color: "var(--ok-500)", borderRadius: 999, marginBottom: 14 }}><Icon name="check" size={24} strokeWidth={2.5} /></div>
            <h1 className="ll-display" style={{ fontSize: 25, margin: "0 0 4px" }}>it's yours</h1>
            <p style={{ fontSize: 13, color: "var(--fg-2)", margin: "0 0 18px" }}>pick up on floor 3 · tag <span className="ll-mono" style={{ color: "var(--accent)" }}>P-RAMAN</span></p>
            <Card padding={16}><div style={{ display: "flex", gap: 12, alignItems: "center" }}><BookCover book={book} width={48} /><div style={{ flex: 1, textAlign: "left" }}><div style={{ fontSize: 13.5, fontWeight: 600 }}>{book.title}</div><div className="ll-mono" style={{ fontSize: 10.5, color: "var(--fg-3)", marginTop: 3 }}>due {dueStr}</div></div><div style={{ width: 48, height: 48, background: "var(--bg-tint)", borderRadius: 6, display: "grid", placeItems: "center", color: "var(--fg-2)" }}><Icon name="qr" size={30} strokeWidth={1.2} /></div></div></Card>
          </div>
        )}
      </div>
      <div style={{ padding: "12px 18px 18px", background: "var(--bg-canvas)", borderTop: "1px solid var(--border-subtle)" }}>
        {!done ? <Button variant="primary" full size="lg" iconRight="check" onClick={() => { if (st.checkoutPhysical(bookId)) setDone(true); }}>confirm checkout</Button>
          : <Button variant="primary" full size="lg" onClick={() => nav("loans")}>view my loans</Button>}
      </div>
    </>
  );
}

// place a hold on an all-out existing title
function MHold({ bookId, nav }) {
  const st = useStore();
  const book = st.bookById(bookId) || st.books[1];
  const [fmt, setFmt] = React.useState("epub");
  const [done, setDone] = React.useState(false);
  const [auto, setAuto] = React.useState(false);
  return (
    <>
      <MobileTopBar title={done ? "" : "place a hold"} leading={!done && <button style={mobileIconBtn} onClick={() => nav("book", bookId)}><Icon name="chevron-left" size={17} /></button>} />
      <div className="ll-scroll" style={{ flex: 1, padding: 18 }}>
        {!done ? (
          <>
            <Card padding={16} style={{ marginBottom: 14 }}>
              <div style={{ display: "flex", gap: 14 }}><BookCover book={book} width={64} /><div style={{ flex: 1 }}><div style={{ fontSize: 14.5, fontWeight: 600 }}>{book.title}</div><div style={{ fontSize: 12, color: "var(--fg-2)", marginBottom: 8 }}>{book.author}</div><Pill tone="warn" size="sm" dot>all copies out</Pill></div></div>
            </Card>
            <div className="ll-eyebrow" style={{ marginBottom: 8 }}>preferred format</div>
            <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr 1fr", gap: 8 }}>
              {["epub", "pdf", "audio"].map((id) => <button key={id} onClick={() => setFmt(id)} style={{ padding: "12px 6px", background: fmt === id ? "var(--accent-soft)" : "var(--bg-elevated)", border: `1.5px solid ${fmt === id ? "var(--accent)" : "var(--border)"}`, borderRadius: "var(--r-control)", cursor: "pointer", fontFamily: "var(--font-sans)", fontSize: 13, fontWeight: 600, textTransform: "uppercase", color: fmt === id ? "var(--accent)" : "var(--fg-1)" }}>{id}</button>)}
            </div>
          </>
        ) : (
          <div style={{ textAlign: "center", paddingTop: 12 }}>
            <div style={{ display: "inline-flex", padding: 12, background: auto ? "var(--accent-soft)" : "var(--info-bg)", color: auto ? "var(--accent)" : "var(--info-500)", borderRadius: 999, marginBottom: 14 }}><Icon name={auto ? "sync" : "bookmark"} size={24} /></div>
            <h1 className="ll-display" style={{ fontSize: 24, margin: "0 0 4px" }}>{auto ? "syncing your copy" : "you're in line"}</h1>
            <p style={{ fontSize: 13, color: "var(--fg-2)", margin: "0 0 18px" }}>{auto ? "the engine is delivering it now." : "we'll notify you when a copy frees up."}</p>
            <Card padding={16}><div style={{ display: "flex", gap: 12, alignItems: "center" }}><BookCover book={book} width={44} /><div style={{ flex: 1, textAlign: "left" }}><div style={{ fontSize: 13, fontWeight: 600 }}>{book.title}</div><div className="ll-mono" style={{ fontSize: 10.5, color: "var(--fg-3)", marginTop: 3 }}>{fmt} · hold</div></div><JobPill state={auto ? "syncing" : "queued"} /></div></Card>
          </div>
        )}
      </div>
      <div style={{ padding: "12px 18px 18px", background: "var(--bg-canvas)", borderTop: "1px solid var(--border-subtle)" }}>
        {!done ? <Button variant="primary" full size="lg" iconRight="check" onClick={() => { st.requestDigital(bookId, fmt); setAuto(st.settings.digitalAutoApprove); setDone(true); }}>place hold</Button>
          : <Button variant="primary" full size="lg" onClick={() => nav("loans")}>view my holds</Button>}
      </div>
    </>
  );
}

// request the library acquire a NEW title
function MRequestBook({ nav }) {
  const st = useStore();
  const [title, setTitle] = React.useState("");
  const [author, setAuthor] = React.useState("");
  const [format, setFormat] = React.useState("any");
  const [note, setNote] = React.useState("");
  const [done, setDone] = React.useState(false);
  const input = { width: "100%", padding: "9px 12px", background: "var(--bg-elevated)", border: "1px solid var(--border)", borderRadius: "var(--r-input)", color: "var(--fg-1)", fontSize: 13, fontFamily: "var(--font-sans)", outline: "none" };

  if (!st.settings.requestsEnabled) {
    return (<>
      <MobileTopBar title="request a book" leading={<button style={mobileIconBtn} onClick={() => nav("browse")}><Icon name="chevron-left" size={17} /></button>} />
      <div style={{ flex: 1, padding: 18 }}><Card padding={0}><EmptyState icon="bookmark" title="requests are off" body="the library has paused acquisition requests." /></Card></div>
    </>);
  }

  const submit = () => { if (title.trim().length < 2) { st.toast("add a title first", "warn"); return; } st.requestAcquisition({ title: title.trim(), author: author.trim(), format, note: note.trim() }); setDone(true); };

  return (
    <>
      <MobileTopBar title={done ? "" : "request a book"} leading={!done && <button style={mobileIconBtn} onClick={() => nav("browse")}><Icon name="chevron-left" size={17} /></button>} />
      <div className="ll-scroll" style={{ flex: 1, padding: 18 }}>
        {!done ? (
          <>
            <p style={{ fontSize: 13, color: "var(--fg-2)", margin: "0 0 16px" }}>can't find it on our shelves? tell us what to get and the library will track down a copy.</p>
            <div className="ll-eyebrow" style={{ marginBottom: 6 }}>title</div>
            <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="e.g. The Creative Act" style={{ ...input, marginBottom: 12 }} />
            <div className="ll-eyebrow" style={{ marginBottom: 6 }}>author · optional</div>
            <input value={author} onChange={(e) => setAuthor(e.target.value)} placeholder="e.g. Rick Rubin" style={{ ...input, marginBottom: 12 }} />
            <div className="ll-eyebrow" style={{ marginBottom: 6 }}>preferred format</div>
            <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8, marginBottom: 12 }}>
              {[["physical", "physical"], ["ebook", "ebook"], ["audio", "audiobook"], ["any", "no preference"]].map(([id, l]) => <button key={id} onClick={() => setFormat(id)} style={{ padding: "10px 6px", background: format === id ? "var(--accent-soft)" : "var(--bg-elevated)", border: `1.5px solid ${format === id ? "var(--accent)" : "var(--border)"}`, borderRadius: "var(--r-control)", cursor: "pointer", fontFamily: "var(--font-sans)", fontSize: 12, fontWeight: 600, color: format === id ? "var(--accent)" : "var(--fg-2)" }}>{l}</button>)}
            </div>
            <div className="ll-eyebrow" style={{ marginBottom: 6 }}>why? · optional</div>
            <textarea value={note} onChange={(e) => setNote(e.target.value)} placeholder="a sentence helps us prioritise" style={{ ...input, minHeight: 64, resize: "vertical", lineHeight: 1.5 }} />
          </>
        ) : (
          <div style={{ textAlign: "center", paddingTop: 16 }}>
            <div style={{ display: "inline-flex", padding: 12, background: "var(--ok-bg)", color: "var(--ok-500)", borderRadius: 999, marginBottom: 14 }}><Icon name="check" size={24} strokeWidth={2.5} /></div>
            <h1 className="ll-display" style={{ fontSize: 24, margin: "0 0 4px" }}>request submitted</h1>
            <p style={{ fontSize: 13, color: "var(--fg-2)", margin: "0 0 18px" }}>a librarian will review <strong style={{ color: "var(--fg-1)" }}>{title}</strong> and track down a copy. you'll be notified when it's available.</p>
            <Card padding={16} style={{ textAlign: "left" }}>
              {[["search", "a librarian reviews it"], ["package", "we order or license a copy"], ["bell", "you're notified when it's ready"]].map(([ic, t], i) => (
                <div key={i} style={{ display: "flex", alignItems: "center", gap: 12, padding: "6px 0" }}>
                  <div style={{ width: 26, height: 26, borderRadius: 999, background: "var(--bg-tint)", display: "grid", placeItems: "center", color: "var(--fg-2)", flex: "0 0 26px" }}><Icon name={ic} size={13} /></div>
                  <span style={{ fontSize: 12.5 }}>{t}</span>
                </div>
              ))}
            </Card>
          </div>
        )}
      </div>
      <div style={{ padding: "12px 18px 18px", background: "var(--bg-canvas)", borderTop: "1px solid var(--border-subtle)" }}>
        {!done ? <Button variant="primary" full size="lg" iconRight="arrow-right" onClick={submit}>submit request</Button>
          : <Button variant="primary" full size="lg" onClick={() => nav("loans")}>view my requests</Button>}
      </div>
    </>
  );
}

// ── mobile reader ────────────────────────────────────────────────────────────
function MReader({ bookId, loanId, nav, back }) {
  const st = useStore();
  const book = st.bookById(bookId) || st.books[6];
  const rp = st.prefs.reader;
  const th = READER_THEMES[rp.theme] || READER_THEMES.paper;
  const fontFamily = rp.font === "sans" ? "'Plus Jakarta Sans', system-ui, sans-serif" : "'Newsreader', Georgia, serif";
  const chapters = React.useMemo(() => genChapters(book), [book.id]);
  const pages = React.useMemo(() => buildPages(chapters), [chapters]);
  const loan = loanId ? st.loans.find((l) => l.id === loanId) : null;
  const [pageIdx, setPageIdx] = React.useState(() => Math.min(pages.length - 1, Math.max(0, loan?.readerPage || 0)));
  const [panel, setPanel] = React.useState(false);
  const page = pages[pageIdx];
  const next = () => setPageIdx((i) => Math.min(pages.length - 1, i + 1));
  const prev = () => setPageIdx((i) => Math.max(0, i - 1));
  React.useEffect(() => { if (loanId) st.setProgress(loanId, { progress: (pageIdx + 1) / pages.length, readerPage: pageIdx }); }, [pageIdx]);
  const pct = Math.round(((pageIdx + 1) / pages.length) * 100);
  const ctrl = { width: 32, height: 32, borderRadius: 8, border: `1px solid ${th.edge}`, background: "transparent", color: th.fg, display: "grid", placeItems: "center", cursor: "pointer" };
  return (
    <div style={{ position: "absolute", inset: 0, background: th.bg, color: th.fg, display: "flex", flexDirection: "column", fontFamily }}>
      <div style={{ height: 48, flex: "0 0 48px", display: "flex", alignItems: "center", gap: 8, padding: "0 12px", background: th.chrome, borderBottom: `1px solid ${th.edge}` }}>
        <button onClick={() => nav(back || "loans")} style={ctrl}><Icon name="chevron-left" size={16} /></button>
        <div style={{ flex: 1, textAlign: "center", minWidth: 0 }}><div style={{ fontSize: 12.5, fontWeight: 600, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{book.title}</div></div>
        <button onClick={() => setPanel(!panel)} style={{ ...ctrl, background: panel ? th.bg : "transparent" }}><Icon name="type" size={15} /></button>
      </div>
      <div style={{ flex: 1, minHeight: 0, position: "relative" }}>
        <div onClick={prev} style={{ position: "absolute", left: 0, top: 0, bottom: 0, width: "32%", zIndex: 2 }} />
        <div onClick={next} style={{ position: "absolute", right: 0, top: 0, bottom: 0, width: "44%", zIndex: 2 }} />
        <div key={pageIdx} className="ll-scroll ll-anim-in" style={{ height: "100%", overflowY: "auto", padding: "26px 26px 16px" }}>
          {page.startsChapter && (
            <div style={{ textAlign: "center", marginBottom: 26 }}>
              <div style={{ fontFamily: "'Plus Jakarta Sans', sans-serif", fontSize: 10, letterSpacing: "0.2em", textTransform: "uppercase", color: th.faint, marginBottom: 6 }}>{book.title}</div>
              <div style={{ fontSize: rp.size * 1.8, fontWeight: 500 }}>{page.roman}</div>
            </div>
          )}
          {page.paras.map((p, i) => (
            <p key={i} style={{ fontSize: rp.size, lineHeight: rp.leading, margin: "0 0 1em", textWrap: "pretty", textIndent: page.startsChapter && i === 0 ? 0 : "1.3em" }}>
              {page.startsChapter && i === 0 ? <><span style={{ float: "left", fontSize: rp.size * 2.4, lineHeight: 0.8, fontWeight: 600, paddingRight: 7, paddingTop: 3 }}>{p.charAt(0)}</span>{p.slice(1)}</> : p}
            </p>
          ))}
        </div>
      </div>
      <div style={{ flex: "0 0 auto", background: th.chrome, borderTop: `1px solid ${th.edge}` }}>
        <div style={{ height: 3, background: th.edge }}><div style={{ height: "100%", width: `${pct}%`, background: th.fg, opacity: 0.5 }} /></div>
        <div style={{ display: "flex", justifyContent: "space-between", padding: "7px 16px 10px", fontFamily: "'Plus Jakarta Sans', sans-serif", fontSize: 11, color: th.faint }}>
          <span>ch {page.roman}</span><span style={{ fontVariantNumeric: "tabular-nums" }}>{pageIdx + 1} / {pages.length}</span><span>{pct}%</span>
        </div>
      </div>
      {panel && (
        <>
          <div onClick={() => setPanel(false)} style={{ position: "absolute", inset: 0, zIndex: 9 }} />
          <div style={{ position: "absolute", left: 0, right: 0, bottom: 0, zIndex: 10, background: th.chrome, borderTop: `1px solid ${th.edge}`, padding: "16px 18px 22px", fontFamily: "'Plus Jakarta Sans', sans-serif" }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 14 }}>
              <span style={{ fontSize: 12, opacity: 0.8 }}>theme</span>
              <div style={{ display: "flex", gap: 6 }}>
                {[["paper", "sun"], ["sepia", "type"], ["night", "moon"]].map(([t, ic]) => <button key={t} onClick={() => st.setReaderPref("theme", t)} style={{ width: 40, height: 30, borderRadius: 7, cursor: "pointer", border: `1.5px solid ${rp.theme === t ? th.fg : th.edge}`, background: READER_THEMES[t].bg, color: READER_THEMES[t].fg, display: "grid", placeItems: "center" }}><Icon name={ic} size={14} /></button>)}
              </div>
            </div>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 14 }}>
              <span style={{ fontSize: 12, opacity: 0.8 }}>font</span>
              <div style={{ display: "flex", border: `1px solid ${th.edge}`, borderRadius: 7, overflow: "hidden" }}>
                {[["serif", "serif"], ["sans", "sans"]].map(([v, l]) => <button key={v} onClick={() => st.setReaderPref("font", v)} style={{ padding: "5px 14px", fontSize: 12, fontWeight: 600, border: "none", cursor: "pointer", background: rp.font === v ? th.fg : "transparent", color: rp.font === v ? th.chrome : th.fg, fontFamily: "inherit" }}>{l}</button>)}
              </div>
            </div>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
              <span style={{ fontSize: 12, opacity: 0.8 }}>size</span>
              <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
                <button onClick={() => st.setReaderPref("size", Math.max(14, rp.size - 1))} style={{ ...ctrl, width: 30, height: 30 }}><Icon name="minus" size={14} /></button>
                <span style={{ minWidth: 40, textAlign: "center", fontSize: 12.5, fontVariantNumeric: "tabular-nums" }}>{rp.size}px</span>
                <button onClick={() => st.setReaderPref("size", Math.min(26, rp.size + 1))} style={{ ...ctrl, width: 30, height: 30 }}><Icon name="plus" size={14} /></button>
              </div>
            </div>
          </div>
        </>
      )}
    </div>
  );
}

// ── mobile audiobook player ──────────────────────────────────────────────────
function MListen({ bookId, nav, back }) {
  const st = useStore();
  const book = st.bookById(bookId) || st.books[1];
  const chapters = React.useMemo(() => genChapters(book).map((c, i) => ({ ...c, dur: 1800 + ((llHashM(book.id) + i * 97) % 1500) })), [book.id]);
  const total = chapters.reduce((a, c) => a + c.dur, 0);
  const [pos, setPos] = React.useState(Math.round(total * 0.12));
  const [playing, setPlaying] = React.useState(false);
  const [rate, setRate] = React.useState(1);
  React.useEffect(() => { if (!playing) return; const t = setInterval(() => setPos((p) => Math.min(total, p + rate * 5)), 200); return () => clearInterval(t); }, [playing, rate, total]);
  const fmt = (s) => { s = Math.max(0, Math.round(s)); const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), ss = s % 60; return (h ? h + ":" : "") + String(m).padStart(h ? 2 : 1, "0") + ":" + String(ss).padStart(2, "0"); };
  let acc = 0, cur = 0; for (let i = 0; i < chapters.length; i++) { if (pos < acc + chapters[i].dur) { cur = i; break; } acc += chapters[i].dur; }
  const pct = (pos / total) * 100;
  const tb = { width: 44, height: 44, borderRadius: 999, border: "none", background: "transparent", color: "var(--fg-1)", cursor: "pointer", display: "grid", placeItems: "center" };
  return (
    <>
      <MobileTopBar title="" leading={<button style={mobileIconBtn} onClick={() => nav(back || "loans")}><Icon name="chevron-left" size={17} /></button>} />
      <div className="ll-scroll" style={{ flex: 1, overflowY: "auto", display: "flex", flexDirection: "column", alignItems: "center", padding: "12px 24px 24px", textAlign: "center" }}>
        <BookCover book={book} width={172} style={{ width: 172, boxShadow: "0 24px 60px rgba(0,0,0,0.35)" }} />
        <h1 className="ll-display" style={{ fontSize: 22, margin: "22px 0 4px" }}>{book.title}</h1>
        <div style={{ fontSize: 13, color: "var(--fg-2)" }}>{book.author}</div>
        <div className="ll-mono" style={{ fontSize: 11, color: "var(--fg-3)", marginTop: 6 }}>chapter {chapters[cur].roman} of {chapters.length}</div>
        <div style={{ width: "100%", marginTop: 22 }}>
          <div onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); setPos(((e.clientX - r.left) / r.width) * total); }} style={{ height: 6, background: "var(--bg-tint)", borderRadius: 999, overflow: "hidden", cursor: "pointer" }}>
            <div style={{ height: "100%", width: `${pct}%`, background: "var(--accent)", borderRadius: 999 }} />
          </div>
          <div className="ll-mono" style={{ display: "flex", justifyContent: "space-between", fontSize: 10.5, color: "var(--fg-3)", marginTop: 6 }}><span>{fmt(pos)}</span><span>-{fmt(total - pos)}</span></div>
          <div style={{ display: "flex", alignItems: "center", justifyContent: "center", gap: 20, marginTop: 18 }}>
            <button onClick={() => setPos((p) => Math.max(0, p - 15))} style={tb}><Icon name="skip-back" size={20} /></button>
            <button onClick={() => setPlaying(!playing)} style={{ ...tb, width: 62, height: 62, background: "var(--accent)", color: "var(--accent-fg)" }}><Icon name={playing ? "pause" : "play"} size={24} /></button>
            <button onClick={() => setPos((p) => Math.min(total, p + 15))} style={tb}><Icon name="skip-fwd" size={20} /></button>
          </div>
          <div style={{ display: "flex", justifyContent: "center", gap: 8, marginTop: 18 }}>
            {[1, 1.5, 2].map((r) => <button key={r} onClick={() => setRate(r)} style={{ padding: "5px 12px", borderRadius: 999, border: `1px solid ${rate === r ? "var(--accent)" : "var(--border)"}`, background: rate === r ? "var(--accent-soft)" : "transparent", color: rate === r ? "var(--accent)" : "var(--fg-2)", fontSize: 12, fontWeight: 600, cursor: "pointer", fontFamily: "var(--font-mono)" }}>{r}×</button>)}
          </div>
        </div>
      </div>
    </>
  );
}
function llHashM(s) { let h = 0; for (let i = 0; i < (s || "").length; i++) h = (h * 31 + s.charCodeAt(i)) >>> 0; return h; }

function MShelf({ nav }) {
  const st = useStore();
  const want = st.shelf.want.map((id) => st.bookById(id)).filter(Boolean);
  return (
    <>
      <MobileTopBar large title="my shelf" trailing={<button style={mobileIconBtn} onClick={() => nav("settings")}><Icon name="settings" size={16} /></button>} />
      <div className="ll-scroll" style={{ flex: 1, padding: "0 18px 18px" }}>
        <MContinue nav={nav} />
        <div className="ll-eyebrow" style={{ marginBottom: 10 }}>want to read · {want.length}</div>
        <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr 1fr", gap: 14, rowGap: 20 }}>
          {want.map((b, i) => (
            <div key={b.id + i} onClick={() => nav("book", b.id)} style={{ cursor: "pointer" }}>
              <BookCover book={b} width="100%" style={{ width: "100%", aspectRatio: "2/3", height: "auto" }} />
              <div style={{ fontSize: 11, fontWeight: 600, marginTop: 6, lineHeight: 1.25, height: 27, overflow: "hidden", display: "-webkit-box", WebkitLineClamp: 2, WebkitBoxOrient: "vertical" }}>{b.title}</div>
            </div>
          ))}
        </div>
      </div>
    </>
  );
}

function MLoans({ nav }) {
  const st = useStore();
  const mine = st.loansFor(CURRENT_PATRON);
  const acqs = st.acquisitionsFor(CURRENT_PATRON);
  const queue = st.requests.filter((r) => r.userId === CURRENT_PATRON && ["queued", "approved", "ready"].includes(r.status));
  return (
    <>
      <MobileTopBar large title="loans" />
      <div className="ll-scroll" style={{ flex: 1, padding: "0 18px 18px" }}>
        <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr 1fr", gap: 8, marginBottom: 18 }}>
          {[[String(mine.length), `of ${st.settings.maxConcurrentLoans}`], [String(acqs.filter((a) => a.status !== "declined").length), "requests"], [String(queue.length), "holds"]].map(([v, l], i) => (
            <div key={i} style={{ padding: 12, background: "var(--bg-card)", border: "1px solid var(--border-subtle)", borderRadius: "var(--r-control)" }}><div className="ll-mono" style={{ fontSize: 22, fontWeight: 600 }}>{v}</div><div style={{ fontSize: 10.5, color: "var(--fg-3)" }}>{l}</div></div>
          ))}
        </div>

        <div className="ll-eyebrow" style={{ margin: "4px 0 10px" }}>checked out · {mine.length}</div>
        {mine.length === 0 ? <EmptyState icon="book-open" title="nothing checked out" body="browse and borrow something." /> :
          mine.map((l) => { const b = st.bookById(l.bookId); const audio = hasAudio(b); return (
            <Card key={l.id} padding={12} style={{ marginBottom: 10 }}>
              <div style={{ display: "flex", gap: 12 }}>
                <BookCover book={b} width={50} />
                <div style={{ flex: 1, minWidth: 0 }}>
                  <div style={{ fontSize: 13.5, fontWeight: 600 }}>{b.title}</div>
                  <div style={{ display: "flex", alignItems: "center", gap: 6, margin: "4px 0 8px" }}><Pill tone={l.kind === "digital" ? "info" : "neutral"} size="sm">{l.kind}</Pill>{l.downloaded && <Pill tone="ok" size="sm">offline</Pill>}<span className="ll-mono" style={{ fontSize: 10.5, color: "var(--fg-3)" }}>due {l.dueDate.slice(5)}</span></div>
                  {l.kind === "digital" && (l.progress || 0) > 0 && <div style={{ marginBottom: 8 }}><Progress value={l.progress} /></div>}
                  <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                    {l.kind === "digital" ? <>
                      <Button size="sm" variant="primary" icon="book-open" onClick={() => nav("reader", b.id, { loanId: l.id, back: "loans" })}>{(l.progress || 0) > 0 ? "continue" : "read"}</Button>
                      {audio && <Button size="sm" variant="ghost" icon="headphones" onClick={() => nav("listen", b.id, { back: "loans" })}>listen</Button>}
                      {!l.downloaded && <Button size="sm" variant="ghost" icon="download" onClick={() => st.downloadLoan(l.id)}>get</Button>}
                    </> : <Button size="sm" variant="secondary" icon="return" onClick={() => st.returnLoan(l.id)}>return</Button>}
                  </div>
                </div>
              </div>
            </Card>
          ); })}

        {acqs.length > 0 && <>
          <div className="ll-eyebrow" style={{ margin: "18px 0 10px", display: "flex", justifyContent: "space-between" }}><span>requests · {acqs.length}</span>{st.settings.requestsEnabled && <span onClick={() => nav("request")} style={{ color: "var(--accent)", cursor: "pointer", textTransform: "none", letterSpacing: 0 }}>+ new</span>}</div>
          {acqs.map((a) => (
            <Card key={a.id} padding={12} style={{ marginBottom: 10 }}>
              <div style={{ display: "flex", gap: 12, alignItems: "center" }}>
                <div style={{ width: 34, height: 46, borderRadius: 3, background: "var(--bg-tint)", border: "1px solid var(--border-subtle)", display: "grid", placeItems: "center", color: "var(--fg-3)", flex: "0 0 34px" }}><Icon name="book" size={15} /></div>
                <div style={{ flex: 1, minWidth: 0 }}><div style={{ fontSize: 13, fontWeight: 600 }}>{a.title}</div><div className="ll-mono" style={{ fontSize: 10.5, color: "var(--fg-3)" }}>{a.format}</div></div>
                {acqPill(a.status)}
                {a.status === "available" && a.bookId && <Button size="sm" variant="primary" onClick={() => nav("book", a.bookId)}>borrow</Button>}
              </div>
            </Card>
          ))}
        </>}

        {queue.length > 0 && <>
          <div className="ll-eyebrow" style={{ margin: "18px 0 10px" }}>holds · {queue.length}</div>
          {queue.map((r) => { const b = st.bookById(r.bookId); return (
            <Card key={r.id} padding={12} style={{ marginBottom: 10 }}><div style={{ display: "flex", gap: 12, alignItems: "center" }}><BookCover book={b} width={40} /><div style={{ flex: 1 }}><div style={{ fontSize: 13, fontWeight: 600 }}>{b ? b.title : "—"}</div><div className="ll-mono" style={{ fontSize: 10.5, color: "var(--fg-3)" }}>{r.format} · hold</div></div><JobPill state={r.status === "ready" ? "ready" : r.status === "approved" ? "syncing" : "queued"} /></div></Card>
          ); })}
        </>}
      </div>
    </>
  );
}

function MRecs({ nav }) {
  const st = useStore();
  const picks = [st.books[3], st.books[15], st.books[5], st.books[22], st.books[16], st.books[6]];
  return (
    <>
      <MobileTopBar large title="for you" />
      <div className="ll-scroll" style={{ flex: 1, padding: "0 18px 18px" }}>
        <div className="ll-eyebrow" style={{ marginBottom: 12 }}>picks for Priya</div>
        {picks.map((b) => (
          <Card key={b.id} padding={12} hoverable onClick={() => nav("book", b.id)} style={{ marginBottom: 10 }}>
            <div style={{ display: "flex", gap: 14, alignItems: "center" }}>
              <BookCover book={b} width={48} />
              <div style={{ flex: 1 }}><div style={{ fontSize: 13.5, fontWeight: 600 }}>{b.title}</div><div style={{ fontSize: 11.5, color: "var(--fg-3)", margin: "2px 0 6px" }}>{b.author}</div>{b.available > 0 ? <Pill tone="ok" size="sm" dot>available</Pill> : st.digitalFree(b) > 0 ? <Pill tone="info" size="sm" dot>borrow digital</Pill> : <Pill tone="warn" size="sm" dot>hold</Pill>}</div>
              <Icon name="chevron-right" size={16} style={{ color: "var(--fg-3)" }} />
            </div>
          </Card>
        ))}
      </div>
    </>
  );
}

// ── mobile settings ──────────────────────────────────────────────────────────
const M_THEMES = [["warm", "warm", ["#faf1dd", "#9a5224", "#3b2618"]], ["paper", "paper", ["#ffffff", "#9a5224", "#2b1f14"]], ["dusk", "dusk", ["#1f1812", "#c4742f", "#f3e6cf"]], ["dispatch", "dispatch", ["#131312", "#ff4023", "#ffffff"]]];
const M_ACCENTS = ["#9a5224", "#1f5d8e", "#3a5d3a", "#7a3a8a", "#155e63", "#a23b2c"];

function MSettings({ nav }) {
  const st = useStore();
  const cfg = window.useAppCfg();
  const n = st.prefs.notifications;
  const rp = st.prefs.reader;
  const lockAccent = cfg.theme === "dispatch";
  return (
    <>
      <MobileTopBar large title="settings" leading={<button style={mobileIconBtn} onClick={() => nav("browse")}><Icon name="chevron-left" size={17} /></button>} />
      <div className="ll-scroll" style={{ flex: 1, padding: "0 18px 18px" }}>
        {/* account */}
        <Card padding={14} style={{ marginBottom: 16, display: "flex", alignItems: "center", gap: 12 }}>
          <Avatar user={USERS[2]} size={42} />
          <div style={{ flex: 1, minWidth: 0 }}><div style={{ fontSize: 14, fontWeight: 600 }}>{USERS[2].name}</div><div className="ll-mono" style={{ fontSize: 10.5, color: "var(--fg-3)", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{USERS[2].email}</div></div>
          <Pill tone="neutral" size="sm">member</Pill>
        </Card>

        <div className="ll-eyebrow" style={{ marginBottom: 10 }}>appearance</div>
        <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8, marginBottom: 14 }}>
          {M_THEMES.map(([id, label, sw]) => {
            const on = cfg.theme === id;
            return (
              <button key={id} onClick={() => cfg.setTweak("theme", id)} style={{ display: "flex", alignItems: "center", gap: 10, padding: 10, borderRadius: "var(--r-card)", cursor: "pointer", textAlign: "left", background: on ? "var(--bg-selected)" : "var(--bg-elevated)", border: `1.5px solid ${on ? "var(--accent)" : "var(--border)"}`, fontFamily: "var(--font-sans)" }}>
                <div style={{ display: "flex", flexDirection: "column", width: 26, height: 26, borderRadius: 6, overflow: "hidden", flex: "0 0 26px", border: "1px solid var(--border-subtle)" }}>{sw.map((c, i) => <div key={i} style={{ flex: 1, background: c }} />)}</div>
                <span style={{ fontSize: 12.5, fontWeight: 600, flex: 1 }}>{label}</span>
                {on && <Icon name="check" size={14} style={{ color: "var(--accent)" }} />}
              </button>
            );
          })}
        </div>
        <div style={{ display: "flex", gap: 8, marginBottom: 14, opacity: lockAccent ? 0.4 : 1, pointerEvents: lockAccent ? "none" : "auto" }}>
          {M_ACCENTS.map((a) => <button key={a} onClick={() => cfg.setTweak("accent", a)} style={{ width: 30, height: 30, borderRadius: 999, background: a, border: cfg.accent === a ? "2px solid var(--fg-1)" : "2px solid transparent", boxShadow: "0 0 0 1px var(--border)", cursor: "pointer" }} />)}
        </div>
        <div style={{ marginBottom: 20 }}><Segmented value={cfg.density} onChange={(v) => cfg.setTweak("density", v)} size="sm" options={[{ value: "compact", label: "compact" }, { value: "comfortable", label: "comfy" }, { value: "spacious", label: "roomy" }]} /></div>

        <div className="ll-eyebrow" style={{ marginBottom: 10 }}>reading</div>
        <Card padding={14} style={{ marginBottom: 20 }}>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
            <span style={{ fontSize: 13, color: "var(--fg-2)" }}>reader theme</span>
            <div style={{ display: "flex", gap: 6 }}>{[["paper", "sun"], ["sepia", "type"], ["night", "moon"]].map(([t, ic]) => <button key={t} onClick={() => st.setReaderPref("theme", t)} style={{ width: 38, height: 28, borderRadius: 7, cursor: "pointer", border: `1.5px solid ${rp.theme === t ? "var(--accent)" : "var(--border)"}`, background: READER_THEMES[t].bg, color: READER_THEMES[t].fg, display: "grid", placeItems: "center" }}><Icon name={ic} size={13} /></button>)}</div>
          </div>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
            <span style={{ fontSize: 13, color: "var(--fg-2)" }}>text size</span>
            <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
              <button onClick={() => st.setReaderPref("size", Math.max(14, rp.size - 1))} style={mStep}><Icon name="minus" size={13} /></button>
              <span className="ll-mono" style={{ minWidth: 38, textAlign: "center", fontSize: 12.5, fontWeight: 600 }}>{rp.size}px</span>
              <button onClick={() => st.setReaderPref("size", Math.min(26, rp.size + 1))} style={mStep}><Icon name="plus" size={13} /></button>
            </div>
          </div>
        </Card>

        <div className="ll-eyebrow" style={{ marginBottom: 10 }}>notifications</div>
        <Card padding={0} style={{ marginBottom: 20 }}>
          {[["dueReminders", "due-date reminders"], ["holdReady", "hold ready"], ["newArrivals", "new arrivals"], ["teamActivity", "teammate activity"]].map(([k, l], i) => (
            <div key={k} style={{ display: "flex", alignItems: "center", justifyContent: "space-between", padding: "12px 14px", borderBottom: i < 3 ? "1px solid var(--border-subtle)" : "none" }}>
              <span style={{ fontSize: 13 }}>{l}</span><Toggle on={n[k]} onChange={(v) => st.setNotif(k, v)} size={18} />
            </div>
          ))}
        </Card>

        <Button variant="secondary" full icon="log-out" onClick={() => st.toast("signed out", "warn")}>sign out</Button>
      </div>
    </>
  );
}
const mStep = { width: 28, height: 28, borderRadius: 6, border: "1px solid var(--border)", background: "var(--bg-elevated)", color: "var(--fg-2)", cursor: "pointer", display: "grid", placeItems: "center" };

Object.assign(window, { MobileApp });
