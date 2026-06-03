// Multi-step user flows — physical checkout (3 steps), digital request (3 steps).

function StepBar({ steps, active }) {
  return (
    <div style={{ display: "flex", gap: 8, marginBottom: 28 }}>
      {steps.map((s, i) => {
        const done = i < active;
        const cur = i === active;
        return (
          <div key={s} style={{ flex: 1 }}>
            <div
              style={{
                height: 3,
                borderRadius: 2,
                background: done || cur ? "var(--accent)" : "var(--border)",
              }}
            />
            <div
              style={{
                fontSize: 11,
                marginTop: 6,
                fontWeight: cur ? 600 : 500,
                color: done || cur ? "var(--fg-1)" : "var(--fg-3)",
              }}
              className="ll-mono"
            >
              {String(i + 1).padStart(2, "0")} · {s}
            </div>
          </div>
        );
      })}
    </div>
  );
}

// ── Physical checkout · step 2 (confirm) ───────────────────────────────────
function CheckoutConfirm({ book = BOOKS[6] }) {
  return (
    <UserShell active="browse" currentUser={USERS[2]}>
      <div
        style={{ padding: "32px 36px 48px", maxWidth: 720, margin: "0 auto" }}
      >
        <StepBar steps={["pick book", "confirm", "pickup"]} active={1} />
        <div className="ll-eyebrow">check out a physical book</div>
        <h1
          style={{
            fontFamily: "var(--font-serif)",
            fontSize: 32,
            fontWeight: 500,
            margin: "6px 0 24px",
            letterSpacing: "-0.02em",
          }}
        >
          One more look before you go.
        </h1>

        <Card padding={24}>
          <div style={{ display: "flex", gap: 20, marginBottom: 22 }}>
            <BookCover book={book} width={96} />
            <div style={{ flex: 1 }}>
              <div style={{ fontSize: 17, fontWeight: 600, marginBottom: 2 }}>
                {book.title}
              </div>
              <div
                style={{ fontSize: 13, color: "var(--fg-2)", marginBottom: 12 }}
              >
                {book.author} · {book.year}
              </div>
              <Pill tone="ok" dot>
                {book.available} copies available
              </Pill>
            </div>
          </div>

          <div
            style={{
              display: "grid",
              gridTemplateColumns: "1fr 1fr",
              gap: 12,
              marginBottom: 18,
            }}
          >
            <DetailRow
              icon="location"
              label="Pickup at"
              value="HQ · Floor 3 lounge"
            />
            <DetailRow
              icon="calendar"
              label="Due back"
              value="June 22, 2026"
              mono
            />
            <DetailRow icon="clock" label="Loan length" value="28 days" />
            <DetailRow icon="book" label="Copy" value="copy 3 of 4" mono />
          </div>

          <label
            style={{
              display: "flex",
              alignItems: "flex-start",
              gap: 10,
              fontSize: 13,
              color: "var(--fg-2)",
              padding: 12,
              background: "var(--bg-tint)",
              borderRadius: "var(--r-sm)",
              cursor: "pointer",
            }}
          >
            <input
              type="checkbox"
              defaultChecked
              style={{ marginTop: 2, accentColor: "var(--accent)" }}
            />
            <span>
              Remind me 3 days before the due date. We'll send a friendly nudge
              by email.
            </span>
          </label>
        </Card>

        <div
          style={{
            display: "flex",
            gap: 10,
            marginTop: 24,
            justifyContent: "space-between",
          }}
        >
          <Button variant="ghost" icon="chevron-left">
            Back to book
          </Button>
          <div style={{ display: "flex", gap: 10 }}>
            <Button variant="secondary">Cancel</Button>
            <Button variant="primary" iconRight="check" size="lg">
              Confirm checkout
            </Button>
          </div>
        </div>

        <div
          style={{
            marginTop: 28,
            fontSize: 12,
            color: "var(--fg-3)",
            textAlign: "center",
          }}
        >
          You currently have{" "}
          <span className="ll-mono" style={{ color: "var(--fg-2)" }}>
            3 of 4
          </span>{" "}
          loans active.
        </div>
      </div>
    </UserShell>
  );
}

function DetailRow({ icon, label, value, mono }) {
  return (
    <div
      style={{
        display: "flex",
        alignItems: "center",
        gap: 12,
        padding: "12px 0",
        borderTop: "1px solid var(--border-subtle)",
      }}
    >
      <div
        style={{
          width: 32,
          height: 32,
          borderRadius: 7,
          background: "var(--accent-soft)",
          color: "var(--accent)",
          display: "grid",
          placeItems: "center",
          flex: "0 0 32px",
        }}
      >
        <Icon name={icon} size={15} />
      </div>
      <div style={{ flex: 1 }}>
        <div
          style={{ fontSize: 11.5, color: "var(--fg-3)" }}
          className="ll-eyebrow"
        >
          {label}
        </div>
        <div
          className={mono ? "ll-mono" : ""}
          style={{
            fontSize: 13.5,
            color: "var(--fg-1)",
            fontWeight: 600,
            marginTop: 1,
          }}
        >
          {value}
        </div>
      </div>
    </div>
  );
}

// ── Physical checkout · step 3 (success) ───────────────────────────────────
function CheckoutSuccess({ book = BOOKS[6] }) {
  return (
    <UserShell active="browse" currentUser={USERS[2]}>
      <div
        style={{ padding: "32px 36px 48px", maxWidth: 720, margin: "0 auto" }}
      >
        <StepBar steps={["pick book", "confirm", "pickup"]} active={2} />

        <Card padding={36} style={{ textAlign: "center", marginBottom: 20 }}>
          <div
            style={{
              display: "inline-flex",
              padding: 14,
              background: "var(--ok-bg)",
              color: "var(--ok-500)",
              borderRadius: 14,
              marginBottom: 18,
            }}
          >
            <Icon name="check" size={28} strokeWidth={2.4} />
          </div>
          <h1
            style={{
              fontFamily: "var(--font-serif)",
              fontSize: 32,
              fontWeight: 500,
              margin: "0 0 6px",
              letterSpacing: "-0.02em",
            }}
          >
            It's yours, Priya.
          </h1>
          <p
            style={{
              fontSize: 14.5,
              color: "var(--fg-2)",
              margin: "0 0 26px",
              maxWidth: 360,
              marginLeft: "auto",
              marginRight: "auto",
            }}
          >
            Pick up the book from the shelf labelled{" "}
            <strong style={{ color: "var(--fg-1)" }}>checked out</strong> on
            floor 3.
          </p>

          <div
            style={{
              display: "flex",
              gap: 24,
              justifyContent: "center",
              alignItems: "center",
              padding: "20px 0",
              background: "var(--bg-tint)",
              borderRadius: "var(--r-md)",
              marginBottom: 20,
            }}
          >
            <BookCover book={book} width={70} />
            <div style={{ textAlign: "left" }}>
              <div style={{ fontSize: 16, fontWeight: 600 }}>{book.title}</div>
              <div
                style={{
                  fontSize: 12.5,
                  color: "var(--fg-3)",
                  marginBottom: 10,
                }}
              >
                {book.author}
              </div>
              <div
                className="ll-mono"
                style={{ fontSize: 11.5, color: "var(--fg-2)" }}
              >
                loan id · ln_e8a4f
                <br />
                pickup tag ·{" "}
                <span style={{ color: "var(--accent)" }}>P-RAMAN</span>
              </div>
            </div>
            <div
              style={{
                width: 70,
                height: 70,
                background: "var(--bg-card)",
                border: "1px solid var(--border)",
                borderRadius: 7,
                display: "grid",
                placeItems: "center",
                color: "var(--fg-2)",
              }}
            >
              <Icon name="qr" size={42} strokeWidth={1.2} />
            </div>
          </div>

          <div
            style={{
              display: "grid",
              gridTemplateColumns: "1fr 1fr 1fr",
              gap: 0,
              fontSize: 12,
              color: "var(--fg-2)",
            }}
          >
            <div
              style={{
                padding: "12px 14px",
                borderRight: "1px solid var(--border-subtle)",
              }}
            >
              <div className="ll-eyebrow" style={{ marginBottom: 4 }}>
                pickup
              </div>
              <div style={{ color: "var(--fg-1)", fontWeight: 600 }}>
                HQ floor 3
              </div>
            </div>
            <div
              style={{
                padding: "12px 14px",
                borderRight: "1px solid var(--border-subtle)",
              }}
            >
              <div className="ll-eyebrow" style={{ marginBottom: 4 }}>
                due back
              </div>
              <div
                className="ll-mono"
                style={{ color: "var(--fg-1)", fontWeight: 600 }}
              >
                jun 22, 2026
              </div>
            </div>
            <div style={{ padding: "12px 14px" }}>
              <div className="ll-eyebrow" style={{ marginBottom: 4 }}>
                length
              </div>
              <div
                className="ll-mono"
                style={{ color: "var(--fg-1)", fontWeight: 600 }}
              >
                28 days
              </div>
            </div>
          </div>
        </Card>

        <div style={{ display: "flex", gap: 10, justifyContent: "center" }}>
          <Button variant="secondary" icon="calendar">
            Add to calendar
          </Button>
          <Button variant="primary" iconRight="arrow-right">
            Back to library
          </Button>
        </div>
      </div>
    </UserShell>
  );
}

// ── Digital request · step 2 (format & options) ────────────────────────────
function DigitalRequest({ book = BOOKS[1] }) {
  const [fmt, setFmt] = React.useState("epub");
  const [deliveryEmail, setDeliveryEmail] = React.useState(
    "priya@theambiguous.co",
  );
  return (
    <UserShell active="browse" currentUser={USERS[2]}>
      <div
        style={{ padding: "32px 36px 48px", maxWidth: 720, margin: "0 auto" }}
      >
        <StepBar steps={["pick book", "request", "delivery"]} active={1} />
        <div className="ll-eyebrow">request a digital copy</div>
        <h1
          style={{
            fontFamily: "var(--font-serif)",
            fontSize: 32,
            fontWeight: 500,
            margin: "6px 0 24px",
            letterSpacing: "-0.02em",
          }}
        >
          How would you like to read it?
        </h1>

        <Card padding={24}>
          <div style={{ display: "flex", gap: 20, marginBottom: 22 }}>
            <BookCover book={book} width={84} />
            <div style={{ flex: 1 }}>
              <div style={{ fontSize: 16, fontWeight: 600, marginBottom: 2 }}>
                {book.title}
              </div>
              <div
                style={{
                  fontSize: 12.5,
                  color: "var(--fg-2)",
                  marginBottom: 12,
                }}
              >
                {book.author}
              </div>
              <Pill tone="warn" dot>
                all licenses checked out
              </Pill>
            </div>
          </div>

          {/* format picker */}
          <div className="ll-eyebrow" style={{ marginBottom: 8 }}>
            format
          </div>
          <div
            style={{
              display: "grid",
              gridTemplateColumns: "1fr 1fr 1fr",
              gap: 8,
              marginBottom: 22,
            }}
          >
            {[
              { id: "epub", label: "EPUB", note: "kindle, kobo, books" },
              { id: "pdf", label: "PDF", note: "any device" },
              { id: "audio", label: "Audio", note: "if available" },
            ].map((f) => (
              <button
                key={f.id}
                onClick={() => setFmt(f.id)}
                style={{
                  padding: 14,
                  background:
                    fmt === f.id ? "var(--accent-soft)" : "var(--bg-elev)",
                  border: `1.5px solid ${fmt === f.id ? "var(--accent)" : "var(--border)"}`,
                  borderRadius: "var(--r-sm)",
                  textAlign: "left",
                  cursor: "pointer",
                  fontFamily: "var(--font-sans)",
                }}
              >
                <div
                  style={{
                    fontSize: 14,
                    fontWeight: 600,
                    color: fmt === f.id ? "var(--accent)" : "var(--fg-1)",
                    marginBottom: 4,
                  }}
                >
                  {f.label}
                </div>
                <div style={{ fontSize: 11.5, color: "var(--fg-3)" }}>
                  {f.note}
                </div>
              </button>
            ))}
          </div>

          <div className="ll-eyebrow" style={{ marginBottom: 8 }}>
            delivery
          </div>
          <Input
            value={deliveryEmail}
            onChange={setDeliveryEmail}
            icon="search"
            full
            style={{ marginBottom: 14 }}
          />

          <div className="ll-eyebrow" style={{ marginBottom: 8 }}>
            queue
          </div>
          <div
            style={{
              padding: "10px 14px",
              background: "var(--bg-tint)",
              borderRadius: "var(--r-sm)",
              fontSize: 13,
              color: "var(--fg-2)",
              display: "flex",
              alignItems: "center",
              gap: 10,
            }}
          >
            <Icon name="clock" size={15} style={{ color: "var(--warn-500)" }} />
            <span>
              <strong style={{ color: "var(--fg-1)" }}>2 ahead</strong> of you.
              estimated wait <span className="ll-mono">~4 days</span>.
            </span>
          </div>

          <label
            style={{
              display: "flex",
              alignItems: "flex-start",
              gap: 10,
              fontSize: 13,
              color: "var(--fg-2)",
              marginTop: 18,
              cursor: "pointer",
            }}
          >
            <input
              type="checkbox"
              defaultChecked
              style={{ marginTop: 3, accentColor: "var(--accent)" }}
            />
            <span>
              Notify me as soon as a license frees up. I'll get an email and a
              Slack DM.
            </span>
          </label>
        </Card>

        <div
          style={{
            display: "flex",
            gap: 10,
            marginTop: 24,
            justifyContent: "space-between",
          }}
        >
          <Button variant="ghost" icon="chevron-left">
            Back to book
          </Button>
          <Button variant="primary" iconRight="check" size="lg">
            Join the queue
          </Button>
        </div>
      </div>
    </UserShell>
  );
}

// ── Digital request · step 3 (success) ─────────────────────────────────────
function DigitalRequestSuccess({ book = BOOKS[1] }) {
  return (
    <UserShell active="browse" currentUser={USERS[2]}>
      <div
        style={{ padding: "32px 36px 48px", maxWidth: 720, margin: "0 auto" }}
      >
        <StepBar steps={["pick book", "request", "delivery"]} active={2} />

        <Card padding={36} style={{ textAlign: "center" }}>
          <div
            style={{
              display: "inline-flex",
              padding: 14,
              background: "var(--info-bg)",
              color: "var(--info-500)",
              borderRadius: 14,
              marginBottom: 18,
            }}
          >
            <Icon name="bookmark" size={26} strokeWidth={1.8} />
          </div>
          <h1
            style={{
              fontFamily: "var(--font-serif)",
              fontSize: 32,
              fontWeight: 500,
              margin: "0 0 6px",
              letterSpacing: "-0.02em",
            }}
          >
            You're in line.
          </h1>
          <p
            style={{
              fontSize: 14.5,
              color: "var(--fg-2)",
              margin: "0 0 26px",
              maxWidth: 380,
              marginLeft: "auto",
              marginRight: "auto",
            }}
          >
            We'll email you a download link when a license is free. No further
            action needed.
          </p>

          <div
            style={{
              display: "flex",
              gap: 20,
              alignItems: "center",
              padding: "20px 24px",
              background: "var(--bg-tint)",
              borderRadius: "var(--r-md)",
              justifyContent: "center",
              marginBottom: 20,
            }}
          >
            <BookCover book={book} width={64} />
            <div style={{ textAlign: "left" }}>
              <div style={{ fontSize: 15, fontWeight: 600 }}>{book.title}</div>
              <div
                className="ll-mono"
                style={{ fontSize: 11.5, color: "var(--fg-3)", marginTop: 4 }}
              >
                request rq_8c14f · epub · queue position 3
              </div>
            </div>
          </div>

          {/* queue viz */}
          <div
            className="ll-eyebrow"
            style={{ textAlign: "left", marginBottom: 8 }}
          >
            your place in line
          </div>
          <div style={{ display: "flex", gap: 6, alignItems: "stretch" }}>
            {[1, 2, 3].map((p, i) => (
              <div
                key={p}
                style={{
                  flex: 1,
                  padding: "10px 12px",
                  borderRadius: "var(--r-sm)",
                  background: i === 2 ? "var(--accent-soft)" : "var(--bg-elev)",
                  border: `1px solid ${i === 2 ? "var(--accent)" : "var(--border-subtle)"}`,
                  textAlign: "left",
                }}
              >
                <div
                  className="ll-mono"
                  style={{
                    fontSize: 11,
                    color: i === 2 ? "var(--accent)" : "var(--fg-3)",
                  }}
                >
                  position {p}
                </div>
                <div
                  style={{
                    fontSize: 13,
                    fontWeight: i === 2 ? 600 : 500,
                    color: "var(--fg-1)",
                    marginTop: 2,
                  }}
                >
                  {["Ines · jun 03", "Drew · jun 06", "You · ~jun 10"][i]}
                </div>
              </div>
            ))}
          </div>
        </Card>

        <div
          style={{
            display: "flex",
            gap: 10,
            marginTop: 24,
            justifyContent: "center",
          }}
        >
          <Button variant="secondary">View my requests</Button>
          <Button variant="primary" iconRight="arrow-right">
            Keep browsing
          </Button>
        </div>
      </div>
    </UserShell>
  );
}

Object.assign(window, {
  CheckoutConfirm,
  CheckoutSuccess,
  DigitalRequest,
  DigitalRequestSuccess,
  StepBar,
});
