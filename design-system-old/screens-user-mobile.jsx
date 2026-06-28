// Mobile screens — designed to live inside IOSDevice frames.
// Each is a full-height column with its own top bar + bottom tab bar.

function MobileCatalog() {
  return (
    <div
      className="ll-root"
      style={{ display: "flex", flexDirection: "column" }}
    >
      <MobileTopBar
        large
        title="Library"
        trailing={
          <div style={{ display: "flex", gap: 6 }}>
            <button style={iconBtn}>
              <Icon name="filter" size={17} />
            </button>
            <button style={iconBtn}>
              <Icon name="bell" size={17} />
            </button>
          </div>
        }
      />
      <div style={{ padding: "4px 18px 12px" }}>
        <Input icon="search" placeholder="Search the library…" full />
        <div
          style={{
            display: "flex",
            gap: 6,
            marginTop: 12,
            overflowX: "auto",
            paddingBottom: 4,
          }}
        >
          {["All", "Available", "Fiction", "Tech", "Sci-Fi", "Memoir"].map(
            (f, i) => (
              <button
                key={f}
                style={{
                  padding: "5px 12px",
                  borderRadius: 999,
                  border: "1px solid var(--border)",
                  background: i === 0 ? "var(--fg-1)" : "var(--bg-card)",
                  color: i === 0 ? "var(--bg-card)" : "var(--fg-2)",
                  fontSize: 12,
                  fontWeight: 500,
                  whiteSpace: "nowrap",
                  cursor: "pointer",
                }}
              >
                {f}
              </button>
            ),
          )}
        </div>
      </div>

      <div className="ll-scroll" style={{ flex: 1, padding: "0 18px 18px" }}>
        {/* featured banner */}
        <div
          style={{
            padding: 16,
            background: "var(--bg-tint)",
            borderRadius: "var(--r-md)",
            display: "flex",
            gap: 14,
            alignItems: "center",
            marginBottom: 22,
          }}
        >
          <BookCover book={BOOKS[2]} width={56} />
          <div style={{ flex: 1 }}>
            <div className="ll-eyebrow" style={{ marginBottom: 2 }}>
              featured · classic
            </div>
            <div
              style={{
                fontFamily: "var(--font-serif)",
                fontSize: 17,
                fontWeight: 600,
                lineHeight: 1.2,
              }}
            >
              Pride and Prejudice
            </div>
            <div style={{ fontSize: 11.5, color: "var(--fg-3)", marginTop: 2 }}>
              3 copies available
            </div>
          </div>
          <Icon
            name="chevron-right"
            size={18}
            style={{ color: "var(--fg-3)" }}
          />
        </div>

        <div
          style={{
            display: "flex",
            alignItems: "baseline",
            justifyContent: "space-between",
            marginBottom: 12,
          }}
        >
          <h2 style={{ fontSize: 15, fontWeight: 600, margin: 0 }}>Browse</h2>
          <span
            className="ll-mono"
            style={{ fontSize: 11, color: "var(--fg-3)" }}
          >
            3,247 titles
          </span>
        </div>

        <div
          style={{
            display: "grid",
            gridTemplateColumns: "1fr 1fr 1fr",
            gap: 14,
            rowGap: 20,
          }}
        >
          {BOOKS.slice(0, 12).map((b) => (
            <div key={b.id}>
              <BookCover
                book={b}
                width="100%"
                style={{ width: "100%", aspectRatio: "2/3", height: "auto" }}
              />
              <div
                style={{
                  fontSize: 11,
                  fontWeight: 600,
                  marginTop: 6,
                  lineHeight: 1.25,
                  overflow: "hidden",
                  display: "-webkit-box",
                  WebkitLineClamp: 2,
                  WebkitBoxOrient: "vertical",
                }}
              >
                {b.title}
              </div>
              <div
                style={{
                  fontSize: 10,
                  color: "var(--fg-3)",
                  marginTop: 1,
                  overflow: "hidden",
                  textOverflow: "ellipsis",
                  whiteSpace: "nowrap",
                }}
              >
                {b.author}
              </div>
            </div>
          ))}
        </div>
      </div>

      <MobileTabBar active="browse" />
    </div>
  );
}

const iconBtn = {
  width: 32,
  height: 32,
  borderRadius: 16,
  background: "var(--bg-card)",
  border: "1px solid var(--border-subtle)",
  color: "var(--fg-2)",
  display: "grid",
  placeItems: "center",
  cursor: "pointer",
};

// ── Mobile book detail ─────────────────────────────────────────────────────
function MobileBookDetail({ book = BOOKS[6] }) {
  return (
    <div
      className="ll-root"
      style={{ display: "flex", flexDirection: "column" }}
    >
      <MobileTopBar
        title=""
        leading={
          <button style={iconBtn}>
            <Icon name="chevron-left" size={17} />
          </button>
        }
        trailing={
          <div style={{ display: "flex", gap: 6 }}>
            <button style={iconBtn}>
              <Icon name="bookmark" size={16} />
            </button>
            <button style={iconBtn}>
              <Icon name="more" size={16} />
            </button>
          </div>
        }
      />
      <div
        className="ll-scroll"
        style={{ flex: 1, padding: "8px 22px 100px", textAlign: "center" }}
      >
        <BookCover
          book={book}
          width={160}
          style={{
            width: 160,
            margin: "12px auto 22px",
            boxShadow:
              "0 16px 36px rgba(74,48,24,0.22), 0 4px 8px rgba(74,48,24,0.12)",
          }}
        />

        <div className="ll-eyebrow">
          {book.genre} · {book.year}
        </div>
        <h1
          style={{
            fontFamily: "var(--font-serif)",
            fontSize: 26,
            fontWeight: 600,
            margin: "6px 0 4px",
            letterSpacing: "-0.02em",
            lineHeight: 1.1,
            textWrap: "balance",
          }}
        >
          {book.title}
        </h1>
        <div style={{ fontSize: 14, color: "var(--fg-2)" }}>{book.author}</div>

        <div
          style={{
            display: "flex",
            justifyContent: "center",
            alignItems: "center",
            gap: 14,
            marginTop: 14,
            paddingTop: 16,
            borderTop: "1px solid var(--border-subtle)",
          }}
        >
          <div style={{ textAlign: "center" }}>
            <Stars rating={book.rating} size={12} />
            <div
              className="ll-mono"
              style={{ fontSize: 10, color: "var(--fg-3)", marginTop: 2 }}
            >
              {book.rating}
            </div>
          </div>
          <div
            style={{ width: 1, height: 28, background: "var(--border-subtle)" }}
          />
          <div style={{ textAlign: "center" }}>
            <div className="ll-mono" style={{ fontSize: 14, fontWeight: 600 }}>
              {book.pages}
            </div>
            <div style={{ fontSize: 10, color: "var(--fg-3)" }}>pages</div>
          </div>
          <div
            style={{ width: 1, height: 28, background: "var(--border-subtle)" }}
          />
          <div style={{ textAlign: "center" }}>
            <div
              className="ll-mono"
              style={{
                fontSize: 14,
                fontWeight: 600,
                color: book.available > 0 ? "var(--ok-500)" : "var(--warn-500)",
              }}
            >
              {book.available}/{book.physical}
            </div>
            <div style={{ fontSize: 10, color: "var(--fg-3)" }}>available</div>
          </div>
        </div>

        <p
          style={{
            fontSize: 13,
            lineHeight: 1.6,
            color: "var(--fg-1)",
            textAlign: "left",
            marginTop: 22,
            textWrap: "pretty",
          }}
        >
          On a thinly-populated planet of forests, mountains, and the occasional
          steppe, a vast civilization is built around the harvesting of a single
          substance. A foundational work of the genre.
        </p>

        <div
          style={{
            display: "flex",
            flexWrap: "wrap",
            gap: 5,
            marginTop: 18,
            justifyContent: "center",
          }}
        >
          {["space-opera", "epic", "ecology", "politics"].map((t) => (
            <Pill key={t} tone="neutral" size="sm">
              {t}
            </Pill>
          ))}
        </div>
      </div>

      {/* sticky CTA */}
      <div
        style={{
          position: "absolute",
          left: 0,
          right: 0,
          bottom: 72,
          padding: "14px 18px",
          background: "var(--bg-canvas)",
          borderTop: "1px solid var(--border-subtle)",
          display: "flex",
          gap: 8,
        }}
      >
        <Button variant="primary" full size="lg" icon="book-open">
          Check out
        </Button>
        <Button
          variant="secondary"
          size="lg"
          icon="download"
          style={{ flex: "0 0 50px", padding: 0 }}
        />
      </div>
      <MobileTabBar active="browse" />
    </div>
  );
}

// ── Mobile checkout step ──────────────────────────────────────────────────
function MobileCheckoutConfirm({ book = BOOKS[6] }) {
  return (
    <div
      className="ll-root"
      style={{ display: "flex", flexDirection: "column" }}
    >
      <MobileTopBar
        title="Confirm checkout"
        leading={
          <button style={iconBtn}>
            <Icon name="chevron-left" size={17} />
          </button>
        }
      />
      <div className="ll-scroll" style={{ flex: 1, padding: 18 }}>
        <Card padding={18} style={{ marginBottom: 14 }}>
          <div style={{ display: "flex", gap: 14 }}>
            <BookCover book={book} width={72} />
            <div style={{ flex: 1 }}>
              <div style={{ fontSize: 15, fontWeight: 600, marginBottom: 2 }}>
                {book.title}
              </div>
              <div
                style={{ fontSize: 12, color: "var(--fg-2)", marginBottom: 8 }}
              >
                {book.author}
              </div>
              <Pill tone="ok" size="sm" dot>
                available
              </Pill>
            </div>
          </div>
        </Card>

        <Card padding={0}>
          <MobileRow icon="location" label="Pickup at" value="HQ · floor 3" />
          <MobileRow icon="calendar" label="Due" value="jun 22, 2026" mono />
          <MobileRow icon="clock" label="Loan length" value="28 days" />
          <MobileRow icon="book" label="Copy" value="copy 3 of 4" mono last />
        </Card>

        <label
          style={{
            display: "flex",
            gap: 10,
            padding: 14,
            background: "var(--bg-tint)",
            borderRadius: "var(--r-sm)",
            marginTop: 14,
            fontSize: 12.5,
            color: "var(--fg-2)",
            cursor: "pointer",
          }}
        >
          <input
            type="checkbox"
            defaultChecked
            style={{ marginTop: 2, accentColor: "var(--accent)" }}
          />
          <span>Remind me 3 days before it's due.</span>
        </label>
      </div>

      <div
        style={{
          padding: "12px 18px 22px",
          background: "var(--bg-canvas)",
          borderTop: "1px solid var(--border-subtle)",
        }}
      >
        <Button variant="primary" full size="lg" iconRight="check">
          Confirm checkout
        </Button>
      </div>
    </div>
  );
}

function MobileRow({ icon, label, value, mono, last }) {
  return (
    <div
      style={{
        display: "flex",
        alignItems: "center",
        gap: 12,
        padding: "12px 14px",
        borderBottom: last ? "none" : "1px solid var(--border-subtle)",
      }}
    >
      <div
        style={{
          width: 30,
          height: 30,
          borderRadius: 7,
          background: "var(--accent-soft)",
          color: "var(--accent)",
          display: "grid",
          placeItems: "center",
          flex: "0 0 30px",
        }}
      >
        <Icon name={icon} size={14} />
      </div>
      <div style={{ flex: 1, fontSize: 13, color: "var(--fg-2)" }}>{label}</div>
      <div
        className={mono ? "ll-mono" : ""}
        style={{ fontSize: 13, fontWeight: 600, color: "var(--fg-1)" }}
      >
        {value}
      </div>
    </div>
  );
}

// ── Mobile checkout success ────────────────────────────────────────────────
function MobileCheckoutSuccess({ book = BOOKS[6] }) {
  return (
    <div
      className="ll-root"
      style={{ display: "flex", flexDirection: "column" }}
    >
      <MobileTopBar title="" />
      <div
        className="ll-scroll"
        style={{
          flex: 1,
          padding: "8px 22px 24px",
          display: "flex",
          flexDirection: "column",
        }}
      >
        <div style={{ textAlign: "center", marginBottom: 24 }}>
          <div
            style={{
              display: "inline-flex",
              padding: 12,
              background: "var(--ok-bg)",
              color: "var(--ok-500)",
              borderRadius: 999,
              marginBottom: 14,
            }}
          >
            <Icon name="check" size={24} strokeWidth={2.5} />
          </div>
          <h1
            style={{
              fontFamily: "var(--font-serif)",
              fontSize: 26,
              fontWeight: 500,
              margin: "0 0 4px",
              letterSpacing: "-0.02em",
            }}
          >
            It's yours.
          </h1>
          <p style={{ fontSize: 13, color: "var(--fg-2)", margin: 0 }}>
            Pick up on floor 3, shelf labelled{" "}
            <strong style={{ color: "var(--fg-1)" }}>checked out</strong>.
          </p>
        </div>

        <Card padding={16} style={{ marginBottom: 14 }}>
          <div
            style={{
              display: "flex",
              gap: 12,
              alignItems: "center",
              marginBottom: 12,
            }}
          >
            <BookCover book={book} width={56} />
            <div style={{ flex: 1 }}>
              <div style={{ fontSize: 14, fontWeight: 600 }}>{book.title}</div>
              <div
                className="ll-mono"
                style={{ fontSize: 10.5, color: "var(--fg-3)", marginTop: 4 }}
              >
                ln_e8a4f
              </div>
            </div>
            <div
              style={{
                width: 56,
                height: 56,
                background: "var(--bg-tint)",
                borderRadius: 6,
                display: "grid",
                placeItems: "center",
                color: "var(--fg-2)",
              }}
            >
              <Icon name="qr" size={36} strokeWidth={1.2} />
            </div>
          </div>
          <div
            style={{
              display: "grid",
              gridTemplateColumns: "1fr 1fr",
              gap: 0,
              fontSize: 11,
              paddingTop: 12,
              borderTop: "1px solid var(--border-subtle)",
            }}
          >
            <div>
              <div className="ll-eyebrow">due back</div>
              <div
                className="ll-mono"
                style={{ fontSize: 14, fontWeight: 600, marginTop: 2 }}
              >
                jun 22
              </div>
            </div>
            <div>
              <div className="ll-eyebrow">pickup tag</div>
              <div
                className="ll-mono"
                style={{
                  fontSize: 14,
                  fontWeight: 600,
                  marginTop: 2,
                  color: "var(--accent)",
                }}
              >
                P-RAMAN
              </div>
            </div>
          </div>
        </Card>

        <Button
          variant="secondary"
          size="lg"
          icon="calendar"
          full
          style={{ marginBottom: 8 }}
        >
          Add to calendar
        </Button>
        <Button variant="ghost" size="lg" full>
          Back to library
        </Button>
      </div>
    </div>
  );
}

// ── Mobile shelf ───────────────────────────────────────────────────────────
function MobileShelf() {
  const reading = [BOOKS[3], BOOKS[18]];
  return (
    <div
      className="ll-root"
      style={{ display: "flex", flexDirection: "column" }}
    >
      <MobileTopBar
        large
        title="My Shelf"
        trailing={
          <button style={iconBtn}>
            <Icon name="more" size={16} />
          </button>
        }
      />
      <div className="ll-scroll" style={{ flex: 1, padding: "0 18px 18px" }}>
        <div
          style={{
            display: "flex",
            gap: 8,
            marginBottom: 16,
            borderBottom: "1px solid var(--border-subtle)",
          }}
        >
          {["Reading", "Want to read", "Finished"].map((t, i) => (
            <div
              key={t}
              style={{
                padding: "10px 4px",
                fontSize: 13,
                fontWeight: 600,
                color: i === 0 ? "var(--fg-1)" : "var(--fg-3)",
                borderBottom:
                  i === 0 ? "2px solid var(--accent)" : "2px solid transparent",
                marginBottom: -1,
              }}
            >
              {t}
            </div>
          ))}
        </div>

        {reading.map((b) => (
          <Card key={b.id} padding={14} style={{ marginBottom: 12 }}>
            <div style={{ display: "flex", gap: 14 }}>
              <BookCover book={b} width={64} />
              <div style={{ flex: 1, minWidth: 0 }}>
                <div
                  style={{ fontSize: 14, fontWeight: 600, lineHeight: 1.25 }}
                >
                  {b.title}
                </div>
                <div
                  style={{
                    fontSize: 11.5,
                    color: "var(--fg-3)",
                    marginBottom: 8,
                  }}
                >
                  {b.author}
                </div>
                <div
                  style={{
                    height: 4,
                    background: "var(--bg-tint)",
                    borderRadius: 2,
                    marginBottom: 6,
                    overflow: "hidden",
                  }}
                >
                  <div
                    style={{
                      width: "62%",
                      height: "100%",
                      background: "var(--accent)",
                    }}
                  />
                </div>
                <div
                  className="ll-mono"
                  style={{
                    fontSize: 10.5,
                    color: "var(--fg-3)",
                    display: "flex",
                    justifyContent: "space-between",
                  }}
                >
                  <span>page 382 / {b.pages}</span>
                  <span>due jun 9</span>
                </div>
              </div>
            </div>
          </Card>
        ))}

        <h3
          style={{
            fontSize: 13,
            fontWeight: 600,
            margin: "20px 0 10px",
            color: "var(--fg-2)",
          }}
          className="ll-eyebrow"
        >
          also on your shelf
        </h3>
        <div
          style={{
            display: "flex",
            gap: 12,
            overflowX: "auto",
            paddingBottom: 8,
          }}
        >
          {[BOOKS[7], BOOKS[14], BOOKS[19], BOOKS[2], BOOKS[5]].map((b) => (
            <div key={b.id} style={{ flex: "0 0 80px" }}>
              <BookCover book={b} width={80} />
              <div
                style={{
                  fontSize: 10.5,
                  fontWeight: 600,
                  marginTop: 6,
                  lineHeight: 1.2,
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
      </div>
      <MobileTabBar active="shelf" />
    </div>
  );
}

// ── Mobile loans ───────────────────────────────────────────────────────────
function MobileLoans() {
  const loanLimit = 4;
  const today = new Date("2026-06-01T00:00:00Z");
  const mine = LOANS.filter(
    (l) => l.userId === "u_03" && l.status !== "returned",
  );
  const dueSoon = mine.filter((l) => {
    const due = new Date(`${l.dueDate}T00:00:00Z`);
    const days = (due - today) / (1000 * 60 * 60 * 24);
    return days >= 0 && days <= 7;
  }).length;
  const overdue = mine.filter((l) => l.status === "overdue").length;
  return (
    <div
      className="ll-root"
      style={{ display: "flex", flexDirection: "column" }}
    >
      <MobileTopBar large title="Loans" />
      <div className="ll-scroll" style={{ flex: 1, padding: "0 18px 18px" }}>
        {/* summary */}
        <div
          style={{
            display: "grid",
            gridTemplateColumns: "1fr 1fr 1fr",
            gap: 8,
            marginBottom: 18,
          }}
        >
          {[
            { v: String(mine.length), l: `of ${loanLimit}`, warn: false },
            { v: String(dueSoon), l: "due soon", warn: dueSoon > 0 },
            { v: String(overdue), l: "overdue", warn: overdue > 0 },
          ].map((s, i) => (
            <div
              key={i}
              style={{
                padding: 12,
                background: "var(--bg-card)",
                border: "1px solid var(--border-subtle)",
                borderRadius: "var(--r-sm)",
              }}
            >
              <div
                className="ll-mono"
                style={{
                  fontSize: 22,
                  fontWeight: 600,
                  color: s.warn ? "var(--warn-500)" : "var(--fg-1)",
                  letterSpacing: "-0.02em",
                }}
              >
                {s.v}
              </div>
              <div style={{ fontSize: 10.5, color: "var(--fg-3)" }}>{s.l}</div>
            </div>
          ))}
        </div>

        <div className="ll-eyebrow" style={{ marginBottom: 10 }}>
          active · {mine.length}
        </div>
        {mine.map((l) => {
          const b = BOOKS.find((x) => x.id === l.bookId);
          return (
            <Card key={l.id} padding={14} style={{ marginBottom: 10 }}>
              <div style={{ display: "flex", gap: 12 }}>
                <BookCover book={b} width={52} />
                <div style={{ flex: 1 }}>
                  <div style={{ fontSize: 13.5, fontWeight: 600 }}>
                    {b.title}
                  </div>
                  <div
                    style={{
                      fontSize: 11.5,
                      color: "var(--fg-3)",
                      marginBottom: 8,
                    }}
                  >
                    {b.author}
                  </div>
                  <div
                    style={{ display: "flex", alignItems: "center", gap: 6 }}
                  >
                    <Pill
                      tone={l.kind === "digital" ? "info" : "neutral"}
                      size="sm"
                    >
                      {l.kind}
                    </Pill>
                    <span
                      className="ll-mono"
                      style={{ fontSize: 10.5, color: "var(--fg-3)" }}
                    >
                      due {l.dueDate.slice(5)}
                    </span>
                  </div>
                </div>
                <Icon
                  name="chevron-right"
                  size={16}
                  style={{ color: "var(--fg-3)", alignSelf: "center" }}
                />
              </div>
            </Card>
          );
        })}
      </div>
      <MobileTabBar active="loans" />
    </div>
  );
}

Object.assign(window, {
  MobileCatalog,
  MobileBookDetail,
  MobileCheckoutConfirm,
  MobileCheckoutSuccess,
  MobileShelf,
  MobileLoans,
});
