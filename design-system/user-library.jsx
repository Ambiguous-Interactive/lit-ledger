// user-library.jsx — patron shelf, loans (active / requests / holds / history), recs.

function UserShelf({ nav }) {
  const st = useStore();
  const get = (ids) => ids.map((id) => st.bookById(id)).filter(Boolean);
  const want = get(st.shelf.want);
  const finished = get(st.shelf.finished);
  return (
    <div className="ll-anim-in" style={{ padding: "28px 36px 56px", maxWidth: 1100, margin: "0 auto" }}>
      <div className="ll-eyebrow">your shelf · priya raman</div>
      <h1 className="ll-display" style={{ fontSize: 38, margin: "6px 0 28px" }}>my shelf</h1>

      <ContinueReading nav={nav} />

      <section style={{ marginBottom: 36 }}>
        <div style={{ display: "flex", alignItems: "baseline", justifyContent: "space-between", marginBottom: 14 }}>
          <h2 className="ll-heading" style={{ fontSize: 18, margin: 0 }}>want to read</h2>
          <span className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)" }}>{want.length} books</span>
        </div>
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(150px, 1fr))", gap: "var(--grid-gap)", rowGap: 32 }}>
          {want.map((b) => <BookCard key={b.id} book={b} onOpen={() => nav("book", b.id)} requestsEnabled={st.settings.requestsEnabled} footer={catalogFooter(st, b)} />)}
        </div>
      </section>

      <section>
        <div style={{ display: "flex", alignItems: "baseline", justifyContent: "space-between", marginBottom: 14 }}>
          <h2 className="ll-heading" style={{ fontSize: 18, margin: 0 }}>finished this year</h2>
          <span className="ll-mono" style={{ fontSize: 12, color: "var(--fg-3)" }}>{finished.length} books</span>
        </div>
        <Card padding={0}>
          {finished.map((b, i) => (
            <div key={b.id + i} onClick={() => nav("book", b.id)} style={{ display: "flex", alignItems: "center", gap: 14, padding: "12px 18px", borderBottom: i < finished.length - 1 ? "1px solid var(--border-subtle)" : "none", cursor: "pointer" }}>
              <BookCover book={b} width={34} />
              <div style={{ flex: 1 }}><div style={{ fontSize: 13.5, fontWeight: 600 }}>{b.title}</div><div style={{ fontSize: 12, color: "var(--fg-3)" }}>{b.author}</div></div>
              <Stars rating={4 + (i % 2) * 0.5} size={11} />
              <span className="ll-mono" style={{ fontSize: 11.5, color: "var(--fg-3)", width: 70, textAlign: "right" }}>{["mar 14", "feb 02", "jan 28", "jan 12", "jan 04"][i % 5]}</span>
            </div>
          ))}
        </Card>
      </section>
    </div>
  );
}

function UserLoans({ nav, initialTab }) {
  const st = useStore();
  const mine = st.loansFor(CURRENT_PATRON);
  const acquisitions = st.acquisitionsFor(CURRENT_PATRON);
  const digitalQueue = st.requests.filter((r) => r.userId === CURRENT_PATRON && ["queued", "approved", "ready"].includes(r.status));
  const holds = [{ id: "hold_1", bookId: "bk_1f8c", position: 1, of: 2 }];
  const history = st.shelf.finished.map((id, i) => ({ id: "h" + i, bookId: id, returned: ["mar 14", "feb 02", "jan 28", "jan 12", "jan 04"][i % 5], kind: i % 2 ? "digital" : "physical" }));

  const tabs = [
    { id: "active", label: "active", count: mine.length },
    { id: "requests", label: "requests", count: acquisitions.filter((a) => a.status !== "declined").length },
    { id: "holds", label: "holds", count: holds.length + digitalQueue.length },
    { id: "history", label: "history", count: history.length },
  ];
  const [tab, setTab] = React.useState(initialTab || "active");

  return (
    <div className="ll-anim-in" style={{ padding: "28px 36px 56px", maxWidth: 1040, margin: "0 auto" }}>
      <div className="ll-eyebrow">your loans</div>
      <h1 className="ll-display" style={{ fontSize: 38, margin: "6px 0 8px" }}>borrowed & on hold</h1>
      <p style={{ color: "var(--fg-2)", fontSize: 14, marginBottom: 24 }}><span className="ll-mono">{mine.length}</span> of {st.settings.maxConcurrentLoans} loans active</p>

      <div style={{ display: "flex", borderBottom: "1px solid var(--border-subtle)", marginBottom: 22 }}>
        {tabs.map((t) => (
          <button key={t.id} onClick={() => setTab(t.id)} style={{ padding: "10px 16px", fontSize: 13.5, fontWeight: 600, cursor: "pointer", background: "none", border: "none", color: tab === t.id ? "var(--fg-1)" : "var(--fg-3)", borderBottom: tab === t.id ? "2px solid var(--accent)" : "2px solid transparent", marginBottom: -1, display: "flex", alignItems: "center", gap: 8, fontFamily: "var(--font-sans)" }}>
            {t.label}<Pill tone="neutral" size="sm">{t.count}</Pill>
          </button>
        ))}
      </div>

      {tab === "active" && (
        mine.length === 0
          ? <Card padding={0}><EmptyState icon="book-open" title="nothing checked out" body="browse the shelves and borrow something." action={<Button variant="primary" onClick={() => nav("browse")}>browse</Button>} /></Card>
          : <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 16 }}>{mine.map((l) => <LoanCard key={l.id} loan={l} nav={nav} />)}</div>
      )}

      {tab === "requests" && (
        <>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 12, marginBottom: 14 }}>
            <p style={{ fontSize: 13, color: "var(--fg-2)", margin: 0, maxWidth: 460 }}>titles you've asked the library to add. you'll be notified when one is available to borrow.</p>
            {st.settings.requestsEnabled && <Button size="sm" variant="primary" icon="plus" onClick={() => nav("request")}>request a book</Button>}
          </div>
          {acquisitions.length === 0
            ? <Card padding={0}><EmptyState icon="bookmark" title="no requests yet" body="ask the library to track down a title it doesn't own." action={st.settings.requestsEnabled ? <Button variant="primary" icon="plus" onClick={() => nav("request")}>request a book</Button> : null} /></Card>
            : <Card padding={0}>{acquisitions.map((a, i) => (
                <div key={a.id} style={{ display: "flex", alignItems: "center", gap: 14, padding: "14px 18px", borderBottom: i < acquisitions.length - 1 ? "1px solid var(--border-subtle)" : "none" }}>
                  <div style={{ width: 34, height: 46, borderRadius: 3, background: "var(--bg-tint)", border: "1px solid var(--border-subtle)", display: "grid", placeItems: "center", color: "var(--fg-3)", flex: "0 0 34px" }}><Icon name="book" size={16} /></div>
                  <div style={{ flex: 1, minWidth: 0 }}>
                    <div style={{ fontSize: 13.5, fontWeight: 600 }}>{a.title}</div>
                    <div className="ll-mono" style={{ fontSize: 11, color: "var(--fg-3)" }}>{a.author || "unknown author"} · {a.format} · {a.requested.slice(5)}</div>
                  </div>
                  {acqPill(a.status)}
                  {a.status === "available" && a.bookId
                    ? <Button size="sm" variant="primary" onClick={() => nav("book", a.bookId)}>borrow</Button>
                    : <span style={{ width: 56 }} />}
                </div>
              ))}</Card>}
        </>
      )}

      {tab === "holds" && (
        (holds.length + digitalQueue.length) === 0
          ? <Card padding={0}><EmptyState icon="clock" title="no holds" body="place a hold on any title whose copies are all out." /></Card>
          : <Card padding={0}>
              {digitalQueue.map((r) => {
                const b = st.bookById(r.bookId);
                return (
                  <div key={r.id} style={{ display: "flex", alignItems: "center", gap: 14, padding: "14px 18px", borderBottom: "1px solid var(--border-subtle)" }}>
                    <BookCover book={b} width={34} />
                    <div style={{ flex: 1, minWidth: 0 }}><div style={{ fontSize: 13.5, fontWeight: 600 }}>{b ? b.title : "—"}</div><div className="ll-mono" style={{ fontSize: 11, color: "var(--fg-3)" }}>{r.format} · digital hold</div></div>
                    <JobPill state={r.status === "ready" ? "ready" : r.status === "approved" ? "syncing" : "queued"} />
                    <Button size="sm" variant="ghost" onClick={() => st.declineRequest(r.id)}>cancel</Button>
                  </div>
                );
              })}
              {holds.map((h, i) => {
                const b = st.bookById(h.bookId);
                return (
                  <div key={h.id} style={{ display: "flex", alignItems: "center", gap: 14, padding: "14px 18px", borderBottom: i < holds.length - 1 ? "1px solid var(--border-subtle)" : "none" }}>
                    <BookCover book={b} width={34} />
                    <div style={{ flex: 1 }}><div style={{ fontSize: 13.5, fontWeight: 600 }}>{b.title}</div><div style={{ fontSize: 12, color: "var(--fg-3)" }}>{b.author} · physical hold</div></div>
                    <Pill tone="info" size="sm" dot>#{h.position} of {h.of}</Pill>
                    <span className="ll-mono" style={{ fontSize: 11, color: "var(--fg-3)" }}>~5 days</span>
                    <Button size="sm" variant="ghost" onClick={() => st.toast("hold canceled", "warn")}>cancel</Button>
                  </div>
                );
              })}
            </Card>
      )}

      {tab === "history" && (
        <Card padding={0}>
          {history.map((h, i) => {
            const b = st.bookById(h.bookId);
            return (
              <div key={h.id} onClick={() => nav("book", b.id)} style={{ display: "flex", alignItems: "center", gap: 14, padding: "12px 18px", borderBottom: i < history.length - 1 ? "1px solid var(--border-subtle)" : "none", cursor: "pointer" }}>
                <BookCover book={b} width={30} />
                <div style={{ flex: 1 }}><div style={{ fontSize: 13, fontWeight: 600 }}>{b.title}</div><div style={{ fontSize: 11.5, color: "var(--fg-3)" }}>{b.author}</div></div>
                <Pill tone={h.kind === "digital" ? "info" : "neutral"} size="sm">{h.kind}</Pill>
                <span className="ll-mono" style={{ fontSize: 11, color: "var(--fg-3)", width: 96, textAlign: "right" }}>returned {h.returned}</span>
                <Button size="sm" variant="ghost" onClick={(e) => { e.stopPropagation(); st.borrowDigital(b.id); }}>borrow again</Button>
              </div>
            );
          })}
        </Card>
      )}
    </div>
  );
}

function LoanCard({ loan, nav }) {
  const st = useStore();
  const b = st.bookById(loan.bookId);
  const digital = loan.kind === "digital";
  const audio = hasAudio(b);
  return (
    <Card padding={18}>
      <div style={{ display: "flex", gap: 16 }}>
        <BookCover book={b} width={70} />
        <div style={{ flex: 1, minWidth: 0 }}>
          <div style={{ fontSize: 14.5, fontWeight: 600 }}>{b.title}</div>
          <div style={{ fontSize: 12, color: "var(--fg-3)", marginBottom: 10 }}>{b.author}</div>
          <div style={{ display: "flex", alignItems: "center", gap: 6, marginBottom: 10, flexWrap: "wrap" }}>
            <Pill tone={digital ? "info" : "neutral"} size="sm">{loan.kind}</Pill>
            {digital && loan.downloaded && <Pill tone="ok" size="sm"><span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}><Icon name="offline" size={10} /> offline</span></Pill>}
            <span className="ll-mono" style={{ fontSize: 11, color: loan.status === "overdue" ? "var(--error-500)" : "var(--fg-3)" }}>due {loan.dueDate.slice(5)}</span>
          </div>
          {digital && (loan.progress || 0) > 0 && <div style={{ marginBottom: 10 }}><Progress value={loan.progress} /></div>}
          <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
            {digital ? (
              <>
                <Button size="sm" variant="primary" icon="book-open" onClick={() => nav("reader", b.id, { loanId: loan.id, back: "loans" })}>{(loan.progress || 0) > 0 ? "continue" : "read"}</Button>
                {audio && <Button size="sm" variant="ghost" icon="headphones" onClick={() => nav("listen", b.id, { back: "loans" })}>listen</Button>}
                {!loan.downloaded && <Button size="sm" variant="ghost" icon="download" onClick={() => st.downloadLoan(loan.id)}>download</Button>}
              </>
            ) : (
              <Button size="sm" variant="secondary" icon="location" onClick={() => st.toast("pickup · HQ floor 3 · tag P-RAMAN", "info")}>pickup</Button>
            )}
            <Button size="sm" variant="ghost" icon="return" onClick={() => st.returnLoan(loan.id)}>return</Button>
            {st.settings.allowRenewals && <Button size="sm" variant="ghost" onClick={() => st.renewLoan(loan.id)}>renew</Button>}
          </div>
        </div>
      </div>
    </Card>
  );
}

function UserRecommendations({ nav }) {
  const st = useStore();
  const sections = [
    { title: "because you finished The Pragmatic Programmer", books: [st.books[3], st.books[13], st.books[18]] },
    { title: "teammates also borrowed", books: [st.books[15], st.books[5], st.books[16], st.books[6]] },
    { title: "new on the shelf", books: [st.books[24], st.books[25], st.books[23], st.books[10]] },
  ];
  return (
    <div className="ll-anim-in" style={{ padding: "28px 36px 56px", maxWidth: 1100, margin: "0 auto" }}>
      <div className="ll-eyebrow">for you</div>
      <h1 className="ll-display" style={{ fontSize: 38, margin: "6px 0 32px" }}>picks for Priya</h1>
      {sections.map((s, idx) => (
        <section key={idx} style={{ marginBottom: 40 }}>
          <h2 className="ll-heading" style={{ fontSize: 17, margin: "0 0 14px" }}>{s.title}</h2>
          <div style={{ display: "grid", gridTemplateColumns: `repeat(${s.books.length}, 1fr)`, gap: 16 }}>
            {s.books.filter(Boolean).map((b) => (
              <Card key={b.id} padding={16} hoverable onClick={() => nav("book", b.id)}>
                <BookCover book={b} width="100%" style={{ width: "100%", aspectRatio: "2/3", height: "auto", marginBottom: 12 }} />
                <div style={{ fontSize: 14, fontWeight: 600, lineHeight: 1.3, height: 36, overflow: "hidden", display: "-webkit-box", WebkitLineClamp: 2, WebkitBoxOrient: "vertical" }}>{b.title}</div>
                <div style={{ fontSize: 12, color: "var(--fg-3)", margin: "2px 0 10px" }}>{b.author}</div>
                <div style={{ display: "flex", alignItems: "center", gap: 8 }}>{catalogFooter(st, b)}</div>
              </Card>
            ))}
          </div>
        </section>
      ))}
    </div>
  );
}

Object.assign(window, { UserShelf, UserLoans, UserRecommendations, LoanCard });
