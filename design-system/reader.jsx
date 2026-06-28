// reader.jsx — the reading experience: a full-screen paginated e-reader and an
// audiobook player. Both open over the patron app (web). Reading position
// persists to the loan via the store, so closing and reopening resumes.

// ── generated book content (original prose, deterministic per title) ─────────
const PROSE = [
  "The morning came in low over the water, gray and unhurried, the way it always did this far north.",
  "She had learned long ago that waiting was its own kind of work, and she was good at it.",
  "Somewhere below the house a door opened and did not close again.",
  "There were facts he trusted and facts he merely repeated, and the trick was telling them apart.",
  "The road bent away from the coast and the smell of salt went with it.",
  "Nobody spoke of the year before, though it sat at every table like an uninvited guest.",
  "He counted the lights on the far shore until the counting stopped meaning anything.",
  "A letter can travel further than the person who wrote it, and arrive saying less.",
  "The machine hummed through the night, indifferent and faithful, keeping its own slow accounts.",
  "What she remembered most was the quiet, and how it had not felt like peace.",
  "They built the thing because it could be built, and asked the harder questions afterward.",
  "Rain found the same gaps in the roof it found every winter, patient as arithmetic.",
  "He thought of his father's hands and the work they had refused to put down.",
  "The town kept its clocks five minutes fast, as if to stay ahead of something.",
  "Every map of the valley was wrong in the same place, and the error had a name.",
  "She set the cup down and the conversation turned, the way weather turns, without permission.",
  "In the archive the dust held the shape of whoever had last reached for the box.",
  "Later he would say it began here, though beginnings are mostly decided in hindsight.",
];
const ROMAN = ["i", "ii", "iii", "iv", "v", "vi", "vii", "viii", "ix", "x"];

function llHash(s) { let h = 0; for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) >>> 0; return h; }

function genChapters(book) {
  const seed = llHash(book.id || "x");
  const N = 8;
  const chapters = [];
  for (let c = 0; c < N; c++) {
    const paras = [];
    const pcount = 7 + ((seed + c * 3) % 4); // 7–10
    for (let p = 0; p < pcount; p++) {
      const slen = 3 + ((seed + c * 7 + p * 5) % 3); // 3–5
      const sent = [];
      for (let s = 0; s < slen; s++) sent.push(PROSE[(seed + c * 13 + p * 5 + s * 11) % PROSE.length]);
      paras.push(sent.join(" "));
    }
    chapters.push({ roman: ROMAN[c], n: c + 1, paras });
  }
  return chapters;
}
function buildPages(chapters) {
  const pages = [];
  chapters.forEach((ch, ci) => {
    for (let i = 0; i < ch.paras.length; i += 4) {
      pages.push({ ci, roman: ch.roman, n: ch.n, paras: ch.paras.slice(i, i + 4), startsChapter: i === 0 });
    }
  });
  return pages;
}

const READER_THEMES = {
  paper: { bg: "#f7f1e3", fg: "#2c2317", faint: "#8a7a5c", edge: "rgba(40,30,15,0.10)", chrome: "#efe7d3" },
  sepia: { bg: "#e9dcbe", fg: "#46371f", faint: "#917a4f", edge: "rgba(60,45,20,0.12)", chrome: "#e1d2ae" },
  night: { bg: "#15120d", fg: "#cabfa6", faint: "#6d6450", edge: "rgba(255,255,255,0.08)", chrome: "#1d1912" },
};

// ── e-reader ─────────────────────────────────────────────────────────────────
function Reader({ bookId, loanId, onClose }) {
  const st = useStore();
  const book = st.bookById(bookId) || st.books[6];
  const rp = st.prefs.reader;
  const th = READER_THEMES[rp.theme] || READER_THEMES.paper;
  const fontFamily = rp.font === "sans" ? "'Plus Jakarta Sans', system-ui, sans-serif" : "'Newsreader', Georgia, serif";

  const chapters = React.useMemo(() => genChapters(book), [book.id]);
  const pages = React.useMemo(() => buildPages(chapters), [chapters]);
  const loan = loanId ? st.loans.find((l) => l.id === loanId) : null;
  const [pageIdx, setPageIdx] = React.useState(() => Math.min(pages.length - 1, Math.max(0, loan?.readerPage || 0)));
  const [panel, setPanel] = React.useState(null); // 'type' | 'toc'
  const page = pages[pageIdx];

  const next = React.useCallback(() => setPageIdx((i) => Math.min(pages.length - 1, i + 1)), [pages.length]);
  const prev = React.useCallback(() => setPageIdx((i) => Math.max(0, i - 1)), []);

  React.useEffect(() => {
    if (loanId) st.setProgress(loanId, { progress: (pageIdx + 1) / pages.length, readerPage: pageIdx });
  }, [pageIdx]);

  React.useEffect(() => {
    const h = (e) => {
      if (e.key === "ArrowRight" || e.key === " ") { e.preventDefault(); next(); }
      else if (e.key === "ArrowLeft") prev();
      else if (e.key === "Escape") { if (panel) setPanel(null); else onClose(); }
    };
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, [next, prev, panel, onClose]);

  const pct = Math.round(((pageIdx + 1) / pages.length) * 100);
  const ctrlBtn = { width: 34, height: 34, borderRadius: 8, border: `1px solid ${th.edge}`, background: "transparent", color: th.fg, display: "grid", placeItems: "center", cursor: "pointer" };

  return (
    <div style={{ position: "fixed", inset: 0, zIndex: 500, background: th.bg, color: th.fg, display: "flex", flexDirection: "column", fontFamily }}>
      {/* top bar */}
      <div style={{ height: 56, flex: "0 0 56px", display: "flex", alignItems: "center", gap: 10, padding: "0 16px", background: th.chrome, borderBottom: `1px solid ${th.edge}` }}>
        <button onClick={onClose} style={{ ...ctrlBtn, width: "auto", padding: "0 12px", gap: 7, fontFamily: "'Plus Jakarta Sans', sans-serif", fontSize: 12.5, fontWeight: 600 }}>
          <Icon name="chevron-left" size={16} /> library
        </button>
        <div style={{ flex: 1, textAlign: "center", minWidth: 0 }}>
          <div style={{ fontSize: 14, fontWeight: 600, fontFamily: "'Newsreader', Georgia, serif', serif", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{book.title}</div>
          <div style={{ fontSize: 11, color: th.faint, fontFamily: "'Plus Jakarta Sans', sans-serif" }}>{book.author}</div>
        </div>
        <button onClick={() => setPanel(panel === "toc" ? null : "toc")} style={{ ...ctrlBtn, background: panel === "toc" ? th.bg : "transparent" }} title="contents"><Icon name="list" size={17} /></button>
        <button onClick={() => setPanel(panel === "type" ? null : "type")} style={{ ...ctrlBtn, background: panel === "type" ? th.bg : "transparent" }} title="display"><Icon name="type" size={16} /></button>
        <button onClick={() => st.toast("bookmarked this page")} style={ctrlBtn} title="bookmark"><Icon name="bookmark" size={16} /></button>
      </div>

      {/* reading area */}
      <div style={{ flex: 1, minHeight: 0, position: "relative", display: "flex", justifyContent: "center" }}>
        {/* tap zones */}
        <div onClick={prev} style={{ position: "absolute", left: 0, top: 0, bottom: 0, width: "28%", cursor: pageIdx > 0 ? "w-resize" : "default", zIndex: 2 }} />
        <div onClick={next} style={{ position: "absolute", right: 0, top: 0, bottom: 0, width: "40%", cursor: pageIdx < pages.length - 1 ? "e-resize" : "default", zIndex: 2 }} />

        {/* arrows */}
        <button onClick={prev} disabled={pageIdx === 0} style={{ position: "absolute", left: 10, top: "50%", transform: "translateY(-50%)", zIndex: 3, ...ctrlBtn, opacity: pageIdx === 0 ? 0.25 : 0.7 }}><Icon name="chevron-left" size={18} /></button>
        <button onClick={next} disabled={pageIdx === pages.length - 1} style={{ position: "absolute", right: 10, top: "50%", transform: "translateY(-50%)", zIndex: 3, ...ctrlBtn, opacity: pageIdx === pages.length - 1 ? 0.25 : 0.7 }}><Icon name="chevron-right" size={18} /></button>

        <div key={pageIdx} className="ll-scroll ll-anim-in" style={{ width: "100%", maxWidth: rp.width, padding: "44px 28px 24px", overflowY: "auto" }}>
          {page.startsChapter && (
            <div style={{ textAlign: "center", marginBottom: 34 }}>
              <div style={{ fontFamily: "'Plus Jakarta Sans', sans-serif", fontSize: 11, letterSpacing: "0.22em", textTransform: "uppercase", color: th.faint, marginBottom: 8 }}>{book.title}</div>
              <div style={{ fontSize: rp.size * 1.9, fontWeight: 500, letterSpacing: "0.04em" }}>{page.roman}</div>
              <div style={{ width: 36, height: 1, background: th.faint, margin: "18px auto 0", opacity: 0.5 }} />
            </div>
          )}
          {page.paras.map((p, i) => (
            <p key={i} style={{ fontSize: rp.size, lineHeight: rp.leading, margin: "0 0 1.05em", textWrap: "pretty", textIndent: page.startsChapter && i === 0 ? 0 : "1.4em", hyphens: "auto" }}>
              {page.startsChapter && i === 0 ? <span style={{ initialLetter: 2 }}><span style={{ float: "left", fontSize: rp.size * 2.6, lineHeight: 0.8, fontWeight: 600, paddingRight: 8, paddingTop: 4 }}>{p.charAt(0)}</span>{p.slice(1)}</span> : p}
            </p>
          ))}
        </div>
      </div>

      {/* bottom progress */}
      <div style={{ flex: "0 0 auto", background: th.chrome, borderTop: `1px solid ${th.edge}`, padding: "0" }}>
        <div style={{ height: 3, background: th.edge }}>
          <div style={{ height: "100%", width: `${pct}%`, background: th.fg, opacity: 0.55, transition: "width var(--dur-base) var(--ease-out)" }} />
        </div>
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", padding: "8px 18px", fontFamily: "'Plus Jakarta Sans', sans-serif", fontSize: 11.5, color: th.faint }}>
          <span>chapter {page.roman}</span>
          <span style={{ fontVariantNumeric: "tabular-nums" }}>page {pageIdx + 1} of {pages.length}</span>
          <span style={{ fontVariantNumeric: "tabular-nums" }}>{pct}%</span>
        </div>
      </div>

      {/* type panel */}
      {panel === "type" && (
        <ReaderPanel th={th} onClose={() => setPanel(null)}>
          <ReaderRow label="theme">
            <div style={{ display: "flex", gap: 6 }}>
              {[["paper", "sun"], ["sepia", "type"], ["night", "moon"]].map(([t, ic]) => (
                <button key={t} onClick={() => st.setReaderPref("theme", t)} title={t}
                  style={{ width: 38, height: 30, borderRadius: 7, cursor: "pointer", border: `1.5px solid ${rp.theme === t ? th.fg : th.edge}`, background: READER_THEMES[t].bg, color: READER_THEMES[t].fg, display: "grid", placeItems: "center" }}>
                  <Icon name={ic} size={14} />
                </button>
              ))}
            </div>
          </ReaderRow>
          <ReaderRow label="font">
            <ReaderToggle th={th} value={rp.font} options={[["serif", "serif"], ["sans", "sans"]]} onChange={(v) => st.setReaderPref("font", v)} />
          </ReaderRow>
          <ReaderRow label="size"><ReaderStepper th={th} value={rp.size} onDec={() => st.setReaderPref("size", Math.max(14, rp.size - 1))} onInc={() => st.setReaderPref("size", Math.min(28, rp.size + 1))} display={`${rp.size}px`} /></ReaderRow>
          <ReaderRow label="spacing"><ReaderStepper th={th} value={rp.leading} onDec={() => st.setReaderPref("leading", Math.max(1.3, +(rp.leading - 0.1).toFixed(1)))} onInc={() => st.setReaderPref("leading", Math.min(2.2, +(rp.leading + 0.1).toFixed(1)))} display={rp.leading.toFixed(1)} /></ReaderRow>
          <ReaderRow label="margins"><ReaderStepper th={th} value={rp.width} onDec={() => st.setReaderPref("width", Math.max(520, rp.width - 40))} onInc={() => st.setReaderPref("width", Math.min(840, rp.width + 40))} display={`${rp.width}px`} /></ReaderRow>
        </ReaderPanel>
      )}

      {/* contents panel */}
      {panel === "toc" && (
        <ReaderPanel th={th} onClose={() => setPanel(null)} title="contents" wide>
          {chapters.map((ch, ci) => {
            const firstPage = pages.findIndex((p) => p.ci === ci);
            const onPage = page.ci === ci;
            return (
              <button key={ci} onClick={() => { setPageIdx(firstPage); setPanel(null); }}
                style={{ display: "flex", alignItems: "baseline", gap: 12, width: "100%", textAlign: "left", padding: "10px 4px", background: "transparent", border: "none", borderBottom: `1px solid ${th.edge}`, cursor: "pointer", color: onPage ? th.fg : th.faint, fontFamily: "'Plus Jakarta Sans', sans-serif" }}>
                <span style={{ width: 28, fontSize: 12, fontWeight: 600 }}>{ch.roman}</span>
                <span style={{ flex: 1, fontSize: 13.5, fontWeight: onPage ? 600 : 500 }}>chapter {ch.n}</span>
                {onPage && <span style={{ fontSize: 10.5 }}>reading</span>}
              </button>
            );
          })}
        </ReaderPanel>
      )}
    </div>
  );
}

function ReaderPanel({ children, th, onClose, title, wide }) {
  return (
    <>
      <div onClick={onClose} style={{ position: "fixed", inset: 0, zIndex: 9 }} />
      <div className="ll-scroll" style={{ position: "absolute", top: 60, right: 16, zIndex: 10, width: wide ? 280 : 248, maxHeight: "70%", overflowY: "auto", background: th.chrome, border: `1px solid ${th.edge}`, borderRadius: 12, boxShadow: "0 16px 40px rgba(0,0,0,0.3)", padding: title ? "8px 14px 12px" : "14px", fontFamily: "'Plus Jakarta Sans', sans-serif" }}>
        {title && <div style={{ fontSize: 11, letterSpacing: "0.12em", textTransform: "uppercase", color: th.faint, padding: "6px 0 10px" }}>{title}</div>}
        {children}
      </div>
    </>
  );
}
function ReaderRow({ label, children }) {
  return (
    <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 12, padding: "9px 0" }}>
      <span style={{ fontSize: 12.5, opacity: 0.8 }}>{label}</span>
      {children}
    </div>
  );
}
function ReaderToggle({ value, options, onChange, th }) {
  return (
    <div style={{ display: "flex", border: `1px solid ${th.edge}`, borderRadius: 7, overflow: "hidden" }}>
      {options.map(([v, l]) => (
        <button key={v} onClick={() => onChange(v)} style={{ padding: "5px 12px", fontSize: 12, fontWeight: 600, border: "none", cursor: "pointer", background: value === v ? th.fg : "transparent", color: value === v ? th.chrome : th.fg, fontFamily: "inherit" }}>{l}</button>
      ))}
    </div>
  );
}
function ReaderStepper({ value, onDec, onInc, display, th }) {
  const b = { width: 28, height: 28, borderRadius: 6, border: `1px solid ${th.edge}`, background: "transparent", color: th.fg, cursor: "pointer", display: "grid", placeItems: "center" };
  return (
    <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
      <button onClick={onDec} style={b}><Icon name="minus" size={14} /></button>
      <span style={{ minWidth: 46, textAlign: "center", fontSize: 12.5, fontVariantNumeric: "tabular-nums" }}>{display}</span>
      <button onClick={onInc} style={b}><Icon name="plus" size={14} /></button>
    </div>
  );
}

// ── audiobook player ─────────────────────────────────────────────────────────
function AudioPlayer({ bookId, onClose }) {
  const st = useStore();
  const book = st.bookById(bookId) || st.books[1];
  const chapters = React.useMemo(() => genChapters(book).map((c, i) => ({ ...c, dur: 1800 + ((llHash(book.id) + i * 97) % 1500) })), [book.id]);
  const total = chapters.reduce((a, c) => a + c.dur, 0);
  const [pos, setPos] = React.useState(Math.round(total * 0.18));
  const [playing, setPlaying] = React.useState(false);
  const [rate, setRate] = React.useState(1);
  const fmt = (s) => { s = Math.max(0, Math.round(s)); const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), ss = s % 60; return (h ? h + ":" : "") + String(m).padStart(h ? 2 : 1, "0") + ":" + String(ss).padStart(2, "0"); };

  React.useEffect(() => {
    if (!playing) return;
    const t = setInterval(() => setPos((p) => Math.min(total, p + rate * 5)), 200);
    return () => clearInterval(t);
  }, [playing, rate, total]);

  // which chapter
  let acc = 0, cur = 0, chPos = pos;
  for (let i = 0; i < chapters.length; i++) { if (pos < acc + chapters[i].dur) { cur = i; chPos = pos - acc; break; } acc += chapters[i].dur; }
  const chStart = chapters.slice(0, cur).reduce((a, c) => a + c.dur, 0);
  const skip = (d) => setPos((p) => Math.max(0, Math.min(total, p + d)));
  const pct = (pos / total) * 100;

  return (
    <div className="ll-root" style={{ position: "fixed", inset: 0, zIndex: 500, background: "var(--bg-canvas)", color: "var(--fg-1)", display: "flex", flexDirection: "column" }}>
      <div style={{ height: 56, flex: "0 0 56px", display: "flex", alignItems: "center", padding: "0 18px", borderBottom: "1px solid var(--border-subtle)" }}>
        <button onClick={onClose} style={{ background: "transparent", border: "none", color: "var(--fg-2)", cursor: "pointer", display: "flex", alignItems: "center", gap: 7, fontSize: 12.5, fontWeight: 600, fontFamily: "var(--font-sans)" }}><Icon name="chevron-left" size={16} /> library</button>
        <div style={{ flex: 1, textAlign: "center" }}><span className="ll-eyebrow">now listening</span></div>
        <button onClick={() => st.toast("sleep timer · 30 min", "info")} style={{ background: "transparent", border: "none", color: "var(--fg-2)", cursor: "pointer" }}><Icon name="clock" size={17} /></button>
      </div>

      <div className="ll-scroll" style={{ flex: 1, minHeight: 0, overflowY: "auto", display: "flex", flexDirection: "column", alignItems: "center", padding: "32px 24px", textAlign: "center" }}>
        <BookCover book={book} width={208} style={{ width: 208, boxShadow: "0 24px 60px rgba(0,0,0,0.35)" }} />
        <h1 className="ll-display" style={{ fontSize: 26, margin: "26px 0 4px" }}>{book.title}</h1>
        <div style={{ fontSize: 14, color: "var(--fg-2)" }}>{book.author}</div>
        <div className="ll-mono" style={{ fontSize: 11.5, color: "var(--fg-3)", marginTop: 8 }}>narrated · chapter {chapters[cur].roman} of {chapters.length}</div>

        <div style={{ width: "100%", maxWidth: 460, marginTop: 30 }}>
          {/* scrubber */}
          <div onClick={(e) => { const r = e.currentTarget.getBoundingClientRect(); setPos(((e.clientX - r.left) / r.width) * total); }}
            style={{ height: 6, background: "var(--bg-tint)", borderRadius: 999, overflow: "hidden", cursor: "pointer" }}>
            <div style={{ height: "100%", width: `${pct}%`, background: "var(--accent)", borderRadius: 999 }} />
          </div>
          <div className="ll-mono" style={{ display: "flex", justifyContent: "space-between", fontSize: 11, color: "var(--fg-3)", marginTop: 7 }}>
            <span>{fmt(pos)}</span><span>-{fmt(total - pos)}</span>
          </div>

          {/* transport */}
          <div style={{ display: "flex", alignItems: "center", justifyContent: "center", gap: 24, marginTop: 22 }}>
            <button onClick={() => skip(-15)} style={transBtn} title="back 15s"><Icon name="skip-back" size={20} /></button>
            <button onClick={() => setPlaying((p) => !p)} style={{ ...transBtn, width: 64, height: 64, background: "var(--accent)", color: "var(--accent-fg)", borderRadius: 999 }}>
              <Icon name={playing ? "pause" : "play"} size={26} />
            </button>
            <button onClick={() => skip(15)} style={transBtn} title="forward 15s"><Icon name="skip-fwd" size={20} /></button>
          </div>

          <div style={{ display: "flex", justifyContent: "center", gap: 8, marginTop: 22 }}>
            {[1, 1.25, 1.5, 2].map((r) => (
              <button key={r} onClick={() => setRate(r)} style={{ padding: "5px 11px", borderRadius: 999, border: `1px solid ${rate === r ? "var(--accent)" : "var(--border)"}`, background: rate === r ? "var(--accent-soft)" : "transparent", color: rate === r ? "var(--accent)" : "var(--fg-2)", fontSize: 12, fontWeight: 600, cursor: "pointer", fontFamily: "var(--font-mono)" }}>{r}×</button>
            ))}
          </div>
        </div>

        {/* chapter list */}
        <div style={{ width: "100%", maxWidth: 460, marginTop: 34, textAlign: "left" }}>
          <div className="ll-eyebrow" style={{ marginBottom: 8 }}>chapters</div>
          <Card padding={0}>
            {chapters.map((ch, i) => {
              const start = chapters.slice(0, i).reduce((a, c) => a + c.dur, 0);
              const on = i === cur;
              return (
                <button key={i} onClick={() => setPos(start)} style={{ display: "flex", alignItems: "center", gap: 12, width: "100%", textAlign: "left", padding: "10px 14px", background: on ? "var(--bg-hover)" : "transparent", border: "none", borderBottom: i < chapters.length - 1 ? "1px solid var(--border-subtle)" : "none", cursor: "pointer" }}>
                  <span style={{ width: 22, color: on ? "var(--accent)" : "var(--fg-3)", fontSize: 12, fontWeight: 600 }}>{on && playing ? <Icon name="pause" size={13} /> : ch.roman}</span>
                  <span style={{ flex: 1, fontSize: 13, fontWeight: on ? 600 : 500, color: "var(--fg-1)" }}>chapter {ch.n}</span>
                  <span className="ll-mono" style={{ fontSize: 11, color: "var(--fg-3)" }}>{fmt(ch.dur)}</span>
                </button>
              );
            })}
          </Card>
        </div>
      </div>
    </div>
  );
}
const transBtn = { width: 44, height: 44, borderRadius: 999, border: "none", background: "transparent", color: "var(--fg-1)", cursor: "pointer", display: "grid", placeItems: "center" };

Object.assign(window, { Reader, AudioPlayer, genChapters, buildPages, READER_THEMES });
