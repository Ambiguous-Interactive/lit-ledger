// user-flows.jsx — patron flows:
//   CheckoutFlow  — borrow an existing physical copy
//   HoldFlow      — wait in line for an existing title whose copies are all out
//   RequestBook   — ask the library to ACQUIRE a title it doesn't own (the
//                   "go get a copy and make it available to me" request)

function StepBar({ steps, active }) {
  return (
    <div style={{ display: "flex", gap: 8, marginBottom: 26 }}>
      {steps.map((s, i) => (
        <div key={s} style={{ flex: 1 }}>
          <div style={{ height: 3, borderRadius: 2, background: i <= active ? "var(--accent)" : "var(--border)", transition: "background var(--dur-base)" }} />
          <div className="ll-mono" style={{ fontSize: 11, marginTop: 6, fontWeight: i === active ? 600 : 500, color: i <= active ? "var(--fg-1)" : "var(--fg-3)" }}>{String(i + 1).padStart(2, "0")} · {s}</div>
        </div>
      ))}
    </div>
  );
}

function DetailRow({ icon, label, value, mono }) {
  return (
    <div style={{ display: "flex", alignItems: "center", gap: 12, padding: "12px 0", borderTop: "1px solid var(--border-subtle)" }}>
      <div style={{ width: 32, height: 32, borderRadius: "var(--r-chip)", background: "var(--accent-soft)", color: "var(--accent)", display: "grid", placeItems: "center", flex: "0 0 32px" }}><Icon name={icon} size={15} /></div>
      <div style={{ flex: 1 }}><div className="ll-eyebrow">{label}</div><div className={mono ? "ll-mono" : ""} style={{ fontSize: 13.5, color: "var(--fg-1)", fontWeight: 600, marginTop: 1 }}>{value}</div></div>
    </div>
  );
}

// ── Physical checkout ───────────────────────────────────────────────────────
function CheckoutFlow({ bookId, nav }) {
  const st = useStore();
  const book = st.bookById(bookId) || st.books[6];
  const [step, setStep] = React.useState(0);
  const due = new Date(2026, 4, 26); due.setDate(due.getDate() + st.settings.physicalLoanDays);
  const dueStr = due.toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" });
  const confirm = () => { if (st.checkoutPhysical(bookId)) setStep(1); };
  return (
    <div className="ll-anim-in" style={{ padding: "32px 36px 56px", maxWidth: 700, margin: "0 auto" }}>
      <StepBar steps={["pick book", "confirm", "pickup"]} active={step === 0 ? 1 : 2} />
      {step === 0 ? (
        <>
          <div className="ll-eyebrow">check out a physical book</div>
          <h1 className="ll-display" style={{ fontSize: 32, margin: "6px 0 24px" }}>one more look before you go</h1>
          <Card padding={24}>
            <div style={{ display: "flex", gap: 20, marginBottom: 20 }}>
              <BookCover book={book} width={96} />
              <div style={{ flex: 1 }}><div style={{ fontSize: 17, fontWeight: 600 }}>{book.title}</div><div style={{ fontSize: 13, color: "var(--fg-2)", marginBottom: 12 }}>{book.author} · {book.year}</div><Pill tone="ok" dot>{book.available} copies available</Pill></div>
            </div>
            <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: "0 18px" }}>
              <DetailRow icon="location" label="pickup at" value="HQ · floor 3 lounge" />
              <DetailRow icon="calendar" label="due back" value={dueStr} mono />
              <DetailRow icon="clock" label="loan length" value={`${st.settings.physicalLoanDays} days`} />
              <DetailRow icon="book" label="your loans" value={`${st.loansFor(CURRENT_PATRON).length} of ${st.settings.maxConcurrentLoans}`} mono />
            </div>
            <label style={{ display: "flex", gap: 10, fontSize: 13, color: "var(--fg-2)", padding: 12, background: "var(--bg-tint)", borderRadius: "var(--r-control)", cursor: "pointer", marginTop: 14 }}>
              <input type="checkbox" defaultChecked style={{ marginTop: 2, accentColor: "var(--accent)" }} />
              <span>remind me {st.settings.reminderDays} days before the due date.</span>
            </label>
          </Card>
          <div style={{ display: "flex", justifyContent: "space-between", marginTop: 24 }}>
            <Button variant="ghost" icon="chevron-left" onClick={() => nav("book", bookId)}>back to book</Button>
            <div style={{ display: "flex", gap: 10 }}><Button variant="secondary" onClick={() => nav("browse")}>cancel</Button><Button variant="primary" size="lg" iconRight="check" onClick={confirm}>confirm checkout</Button></div>
          </div>
        </>
      ) : (
        <Card padding={36} style={{ textAlign: "center" }}>
          <div style={{ display: "inline-flex", padding: 14, background: "var(--ok-bg)", color: "var(--ok-500)", borderRadius: 14, marginBottom: 18 }}><Icon name="check" size={28} strokeWidth={2.4} /></div>
          <h1 className="ll-display" style={{ fontSize: 32, margin: "0 0 6px" }}>it's yours, Priya</h1>
          <p style={{ fontSize: 14.5, color: "var(--fg-2)", margin: "0 auto 26px", maxWidth: 360 }}>pick up the book from the shelf labelled <strong style={{ color: "var(--fg-1)" }}>checked out</strong> on floor 3.</p>
          <div style={{ display: "flex", gap: 24, justifyContent: "center", alignItems: "center", padding: "20px 0", background: "var(--bg-tint)", borderRadius: "var(--r-card)", marginBottom: 20 }}>
            <BookCover book={book} width={70} />
            <div style={{ textAlign: "left" }}>
              <div style={{ fontSize: 16, fontWeight: 600 }}>{book.title}</div>
              <div style={{ fontSize: 12.5, color: "var(--fg-3)", marginBottom: 10 }}>{book.author}</div>
              <div className="ll-mono" style={{ fontSize: 11.5, color: "var(--fg-2)" }}>due {dueStr}<br />pickup tag · <span style={{ color: "var(--accent)" }}>P-RAMAN</span></div>
            </div>
            <div style={{ width: 70, height: 70, background: "var(--bg-card)", border: "1px solid var(--border)", borderRadius: 7, display: "grid", placeItems: "center", color: "var(--fg-2)" }}><Icon name="qr" size={42} strokeWidth={1.2} /></div>
          </div>
          <div style={{ display: "flex", gap: 10, justifyContent: "center" }}><Button variant="secondary" icon="calendar" onClick={() => st.toast("added to calendar", "info")}>add to calendar</Button><Button variant="primary" iconRight="arrow-right" onClick={() => nav("loans")}>view my loans</Button></div>
        </Card>
      )}
    </div>
  );
}

// ── Hold on an existing all-out title ───────────────────────────────────────
function HoldFlow({ bookId, nav }) {
  const st = useStore();
  const book = st.bookById(bookId) || st.books[1];
  const [step, setStep] = React.useState(0);
  const [fmt, setFmt] = React.useState("epub");
  const [auto, setAuto] = React.useState(false);
  const queued = st.requests.filter((r) => r.bookId === bookId && r.status === "queued").length;
  const submit = () => { st.requestDigital(bookId, fmt); setAuto(st.settings.digitalAutoApprove); setStep(1); };
  return (
    <div className="ll-anim-in" style={{ padding: "32px 36px 56px", maxWidth: 700, margin: "0 auto" }}>
      <StepBar steps={["pick title", "format", "in line"]} active={step === 0 ? 1 : 2} />
      {step === 0 ? (
        <>
          <div className="ll-eyebrow">place a hold</div>
          <h1 className="ll-display" style={{ fontSize: 32, margin: "6px 0 24px" }}>we'll save the next free copy for you</h1>
          <Card padding={24}>
            <div style={{ display: "flex", gap: 20, marginBottom: 20 }}>
              <BookCover book={book} width={84} />
              <div style={{ flex: 1 }}><div style={{ fontSize: 16, fontWeight: 600 }}>{book.title}</div><div style={{ fontSize: 12.5, color: "var(--fg-2)", marginBottom: 12 }}>{book.author}</div><Pill tone="warn" dot>all copies checked out</Pill></div>
            </div>
            <div className="ll-eyebrow" style={{ marginBottom: 8 }}>preferred format</div>
            <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr 1fr", gap: 8, marginBottom: 20 }}>
              {[["epub", "kindle, kobo, books"], ["pdf", "any device"], ["audio", "if available"]].map(([id, note]) => (
                <button key={id} onClick={() => setFmt(id)} style={{ padding: 14, background: fmt === id ? "var(--accent-soft)" : "var(--bg-elevated)", border: `1.5px solid ${fmt === id ? "var(--accent)" : "var(--border)"}`, borderRadius: "var(--r-control)", textAlign: "left", cursor: "pointer", fontFamily: "var(--font-sans)" }}>
                  <div style={{ fontSize: 14, fontWeight: 600, color: fmt === id ? "var(--accent)" : "var(--fg-1)", marginBottom: 4, textTransform: "uppercase" }}>{id}</div>
                  <div style={{ fontSize: 11, color: "var(--fg-3)" }}>{note}</div>
                </button>
              ))}
            </div>
            <div className="ll-eyebrow" style={{ marginBottom: 8 }}>queue</div>
            <div style={{ padding: "10px 14px", background: "var(--bg-tint)", borderRadius: "var(--r-control)", fontSize: 13, color: "var(--fg-2)", display: "flex", alignItems: "center", gap: 10 }}>
              <Icon name="clock" size={15} style={{ color: "var(--warn-500)" }} />
              <span>{st.settings.digitalAutoApprove ? <><strong style={{ color: "var(--fg-1)" }}>auto-fill is on</strong> — your copy syncs as soon as one frees up.</> : <><strong style={{ color: "var(--fg-1)" }}>{queued} ahead</strong> of you. you'll be notified when it's ready.</>}</span>
            </div>
          </Card>
          <div style={{ display: "flex", justifyContent: "space-between", marginTop: 24 }}>
            <Button variant="ghost" icon="chevron-left" onClick={() => nav("book", bookId)}>back to book</Button>
            <Button variant="primary" size="lg" iconRight="check" onClick={submit}>place hold</Button>
          </div>
        </>
      ) : (
        <Card padding={36} style={{ textAlign: "center" }}>
          <div style={{ display: "inline-flex", padding: 14, background: auto ? "var(--accent-soft)" : "var(--info-bg)", color: auto ? "var(--accent)" : "var(--info-500)", borderRadius: 14, marginBottom: 18 }}><Icon name={auto ? "sync" : "bookmark"} size={26} strokeWidth={1.8} /></div>
          <h1 className="ll-display" style={{ fontSize: 32, margin: "0 0 6px" }}>{auto ? "syncing your copy" : "you're in line"}</h1>
          <p style={{ fontSize: 14.5, color: "var(--fg-2)", margin: "0 auto 26px", maxWidth: 380 }}>{auto ? "the fulfillment engine is delivering your copy now. it'll appear in your loans in a moment." : "we'll email you the moment a copy frees up. no further action needed."}</p>
          <div style={{ display: "flex", gap: 20, alignItems: "center", padding: "20px 24px", background: "var(--bg-tint)", borderRadius: "var(--r-card)", justifyContent: "center", marginBottom: 20 }}>
            <BookCover book={book} width={64} />
            <div style={{ textAlign: "left" }}>
              <div style={{ fontSize: 15, fontWeight: 600 }}>{book.title}</div>
              <div className="ll-mono" style={{ fontSize: 11.5, color: "var(--fg-3)", marginTop: 4 }}>{fmt} · {auto ? "fulfill job dispatched" : `queue position ${queued + 1}`}</div>
              <div style={{ marginTop: 8 }}><JobPill state={auto ? "syncing" : "queued"} /></div>
            </div>
          </div>
          <div style={{ display: "flex", gap: 10, justifyContent: "center" }}><Button variant="secondary" onClick={() => nav("loans")}>view my holds</Button><Button variant="primary" iconRight="arrow-right" onClick={() => nav("browse")}>keep browsing</Button></div>
        </Card>
      )}
    </div>
  );
}

// ── Request the library acquire a NEW title ─────────────────────────────────
const ACQ_FORMATS = [["physical", "physical copy"], ["ebook", "ebook"], ["audio", "audiobook"], ["any", "no preference"]];

function RequestBook({ nav }) {
  const st = useStore();
  const [title, setTitle] = React.useState("");
  const [author, setAuthor] = React.useState("");
  const [isbn, setIsbn] = React.useState("");
  const [format, setFormat] = React.useState("any");
  const [note, setNote] = React.useState("");
  const [notify, setNotify] = React.useState(true);
  const [done, setDone] = React.useState(null);

  if (!st.settings.requestsEnabled) {
    return (
      <div className="ll-anim-in" style={{ padding: "32px 36px 56px", maxWidth: 640, margin: "0 auto" }}>
        <Card padding={0}><EmptyState icon="bookmark" title="requests are turned off" body="the library has paused acquisition requests for now. check back later." action={<Button variant="primary" onClick={() => nav("browse")}>back to browse</Button>} /></Card>
      </div>
    );
  }

  const match = title.trim().length > 2 ? st.books.find((b) => b.title.toLowerCase().includes(title.trim().toLowerCase())) : null;
  const submit = () => {
    if (title.trim().length < 2) { st.toast("add a title first", "warn"); return; }
    st.requestAcquisition({ title: title.trim(), author: author.trim(), isbn: isbn.trim(), format, note: note.trim() });
    setDone({ title: title.trim(), author: author.trim(), format });
  };

  if (done) {
    return (
      <div className="ll-anim-in" style={{ padding: "32px 36px 56px", maxWidth: 640, margin: "0 auto" }}>
        <Card padding={36} style={{ textAlign: "center" }}>
          <div style={{ display: "inline-flex", padding: 14, background: "var(--ok-bg)", color: "var(--ok-500)", borderRadius: 14, marginBottom: 18 }}><Icon name="check" size={28} strokeWidth={2.4} /></div>
          <h1 className="ll-display" style={{ fontSize: 30, margin: "0 0 6px" }}>request submitted</h1>
          <p style={{ fontSize: 14.5, color: "var(--fg-2)", margin: "0 auto 24px", maxWidth: 380 }}>a librarian will review <strong style={{ color: "var(--fg-1)" }}>{done.title}</strong> and track down a copy.</p>
          <div style={{ textAlign: "left", background: "var(--bg-tint)", borderRadius: "var(--r-card)", padding: "16px 18px", marginBottom: 20 }}>
            <div className="ll-eyebrow" style={{ marginBottom: 10 }}>what happens next</div>
            {[["search", "a librarian reviews your request"], ["package", "we order or license a copy"], ["bell", "you're notified when it's available to borrow"]].map(([ic, t], i) => (
              <div key={i} style={{ display: "flex", alignItems: "center", gap: 12, padding: "7px 0" }}>
                <div style={{ width: 26, height: 26, borderRadius: 999, background: "var(--bg-card)", border: "1px solid var(--border)", display: "grid", placeItems: "center", color: "var(--fg-2)", flex: "0 0 26px" }}><Icon name={ic} size={13} /></div>
                <span style={{ fontSize: 13, color: "var(--fg-1)" }}>{t}</span>
              </div>
            ))}
          </div>
          <div style={{ display: "flex", gap: 10, justifyContent: "center" }}>
            <Button variant="secondary" onClick={() => { setDone(null); setTitle(""); setAuthor(""); setIsbn(""); setNote(""); }}>request another</Button>
            <Button variant="primary" iconRight="arrow-right" onClick={() => nav("loans", "requests")}>view my requests</Button>
          </div>
        </Card>
      </div>
    );
  }

  return (
    <div className="ll-anim-in" style={{ padding: "32px 36px 56px", maxWidth: 640, margin: "0 auto" }}>
      <div className="ll-eyebrow">request a book</div>
      <h1 className="ll-display" style={{ fontSize: 34, margin: "6px 0 6px" }}>ask us to add a title</h1>
      <p style={{ fontSize: 14.5, color: "var(--fg-2)", margin: "0 0 24px", maxWidth: 480 }}>can't find it on our shelves? tell us what to get and the library will track down a copy and make it available to you.</p>

      <Card padding={24}>
        <AcqField label="title" value={title} onChange={setTitle} placeholder="e.g. The Creative Act" />
        {match && (
          <div onClick={() => nav("book", match.id)} style={{ display: "flex", alignItems: "center", gap: 10, padding: "10px 12px", background: "var(--info-bg)", borderRadius: "var(--r-control)", marginBottom: 14, cursor: "pointer" }}>
            <Icon name="search" size={14} style={{ color: "var(--info-500)" }} />
            <span style={{ fontSize: 12.5, color: "var(--fg-1)", flex: 1 }}>we may already have <strong>{match.title}</strong> — view it instead?</span>
            <Icon name="chevron-right" size={14} style={{ color: "var(--info-500)" }} />
          </div>
        )}
        <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 14 }}>
          <AcqField label="author" value={author} onChange={setAuthor} placeholder="e.g. Rick Rubin" optional />
          <AcqField label="ISBN" value={isbn} onChange={setIsbn} placeholder="helps us find the edition" optional mono />
        </div>
        <div className="ll-eyebrow" style={{ marginBottom: 8 }}>preferred format</div>
        <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr 1fr 1fr", gap: 8, marginBottom: 16 }}>
          {ACQ_FORMATS.map(([id, label]) => (
            <button key={id} onClick={() => setFormat(id)} style={{ padding: "10px 6px", background: format === id ? "var(--accent-soft)" : "var(--bg-elevated)", border: `1.5px solid ${format === id ? "var(--accent)" : "var(--border)"}`, borderRadius: "var(--r-control)", cursor: "pointer", fontFamily: "var(--font-sans)", fontSize: 12, fontWeight: 600, color: format === id ? "var(--accent)" : "var(--fg-2)" }}>{label}</button>
          ))}
        </div>
        <div className="ll-eyebrow" style={{ marginBottom: 8 }}>why should we add it? <span style={{ textTransform: "none", letterSpacing: 0, color: "var(--fg-4)" }}>· optional</span></div>
        <textarea value={note} onChange={(e) => setNote(e.target.value)} placeholder="a sentence helps the librarian prioritise" style={{ width: "100%", minHeight: 70, padding: "10px 12px", background: "var(--bg-elevated)", border: "1px solid var(--border)", borderRadius: "var(--r-input)", color: "var(--fg-1)", fontSize: 13, fontFamily: "var(--font-sans)", resize: "vertical", outline: "none", lineHeight: 1.5, marginBottom: 14 }} />
        <label style={{ display: "flex", gap: 10, fontSize: 13, color: "var(--fg-2)", cursor: "pointer", alignItems: "center" }}>
          <Toggle on={notify} onChange={setNotify} size={18} />
          <span>notify me when it's available to borrow</span>
        </label>
      </Card>

      <div style={{ display: "flex", justifyContent: "space-between", marginTop: 24 }}>
        <Button variant="ghost" icon="chevron-left" onClick={() => nav("browse")}>cancel</Button>
        <Button variant="primary" size="lg" iconRight="arrow-right" onClick={submit}>submit request</Button>
      </div>
    </div>
  );
}

function AcqField({ label, value, onChange, placeholder, optional, mono }) {
  return (
    <div style={{ marginBottom: 14 }}>
      <div className="ll-eyebrow" style={{ marginBottom: 6 }}>{label}{optional && <span style={{ textTransform: "none", letterSpacing: 0, color: "var(--fg-4)" }}> · optional</span>}</div>
      <input value={value} onChange={(e) => onChange(e.target.value)} placeholder={placeholder} style={{ width: "100%", padding: "9px 12px", background: "var(--bg-elevated)", border: "1px solid var(--border)", borderRadius: "var(--r-input)", color: "var(--fg-1)", fontSize: 13, fontFamily: mono ? "var(--font-mono)" : "var(--font-sans)", outline: "none" }} />
    </div>
  );
}

// status pill mapping shared by patron + admin
function acqPill(status) {
  const m = { review: ["warn", "under review"], approved: ["info", "approved"], ordered: ["info", "ordered"], available: ["ok", "available"], declined: ["neutral", "declined"] }[status] || ["neutral", status];
  return <Pill tone={m[0]} size="sm" dot>{m[1]}</Pill>;
}

Object.assign(window, { CheckoutFlow, HoldFlow, RequestBook, StepBar, acqPill });
