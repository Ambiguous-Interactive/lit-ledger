// Auth & onboarding screens.

function AuthLogin() {
  return (
    <div className="ll-root" style={{ display: "grid", gridTemplateColumns: "1.1fr 1fr" }}>
      {/* left — brand panel */}
      <div style={{
        background: "var(--bg-tint)", padding: "56px 64px", display: "flex", flexDirection: "column",
        borderRight: "1px solid var(--border-subtle)",
      }}>
        <div style={{ display: "flex", alignItems: "center", gap: 12 }}>
          <div style={{
            width: 36, height: 36, borderRadius: 9, background: "var(--accent)",
            color: "var(--fg-onaccent)", display: "grid", placeItems: "center",
          }}>
            <Icon name="book-open" size={20} strokeWidth={1.8} />
          </div>
          <div style={{ fontFamily: "var(--font-serif)", fontSize: 24, fontWeight: 600 }}>Lit Ledger</div>
        </div>
        <div style={{ flex: 1, display: "flex", flexDirection: "column", justifyContent: "center" }}>
          <div className="ll-eyebrow" style={{ marginBottom: 14 }}>Internal library · The Ambiguous Co</div>
          <h1 style={{
            fontFamily: "var(--font-serif)", fontSize: 56, fontWeight: 500, lineHeight: 1.02,
            letterSpacing: "-0.025em", color: "var(--fg-1)", margin: 0, textWrap: "balance",
          }}>
            The shelves are open.<br />
            <span style={{ color: "var(--accent)" }}>Sign in to borrow.</span>
          </h1>
          <p style={{ fontSize: 15, color: "var(--fg-2)", lineHeight: 1.6, marginTop: 22, maxWidth: 440 }}>
            Browse the team's catalogue, check out a physical book from the shelf, or request a digital copy. We'll get it to you.
          </p>

          {/* book sample row */}
          <div style={{ display: "flex", gap: 12, marginTop: 56 }}>
            {BOOKS.slice(0, 5).map(b => (
              <BookCover key={b.id} book={b} width={64} />
            ))}
          </div>
          <div style={{ fontSize: 11.5, color: "var(--fg-3)", marginTop: 14 }} className="ll-mono">
            3,247 titles · 5 just added this week
          </div>
        </div>
        <div style={{ fontSize: 11.5, color: "var(--fg-3)" }} className="ll-mono">
          v 0.4.1 · status.litledger.dev
        </div>
      </div>

      {/* right — login form */}
      <div style={{ display: "flex", alignItems: "center", justifyContent: "center", padding: "48px" }}>
        <div style={{ width: "100%", maxWidth: 360 }}>
          <h2 style={{ fontSize: 22, fontWeight: 600, margin: 0, color: "var(--fg-1)" }}>
            Sign in
          </h2>
          <p style={{ fontSize: 13.5, color: "var(--fg-2)", margin: "6px 0 28px" }}>
            Use your @theambiguous.co Google account.
          </p>

          <Button variant="secondary" icon="google" full size="lg" style={{ marginBottom: 10 }}>
            Continue with Google
          </Button>
          <div style={{ display: "flex", alignItems: "center", gap: 12, margin: "20px 0", color: "var(--fg-3)", fontSize: 11 }}>
            <div style={{ flex: 1, height: 1, background: "var(--border-subtle)" }} />
            <span>or use an email link</span>
            <div style={{ flex: 1, height: 1, background: "var(--border-subtle)" }} />
          </div>
          <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
            <Input placeholder="you@theambiguous.co" icon="search" full />
            <Button variant="primary" full size="lg" iconRight="arrow-right">Send sign-in link</Button>
          </div>

          <div style={{ marginTop: 36, padding: 14, background: "var(--bg-tint)", borderRadius: "var(--r-sm)", fontSize: 12, color: "var(--fg-2)", lineHeight: 1.55 }}>
            <strong style={{ color: "var(--fg-1)" }}>Workspace only.</strong> Lit Ledger is restricted to the Ambiguous Google Workspace. If your email isn't recognized, ask Maya to add you.
          </div>
        </div>
      </div>
    </div>
  );
}

// ── Onboarding (admin first-run) ───────────────────────────────────────────
function AuthOnboarding() {
  return (
    <div className="ll-root" style={{ display: "flex", alignItems: "center", justifyContent: "center", padding: 48 }}>
      <div style={{ width: "100%", maxWidth: 580 }}>
        {/* step bar */}
        <div style={{ display: "flex", gap: 10, marginBottom: 36 }}>
          {["Workspace", "Shelves", "Members", "Done"].map((s, i) => (
            <div key={s} style={{ flex: 1 }}>
              <div style={{ height: 3, borderRadius: 2, background: i < 2 ? "var(--accent)" : "var(--border)" }} />
              <div style={{ fontSize: 11, marginTop: 6, color: i < 2 ? "var(--fg-1)" : "var(--fg-3)", fontWeight: i === 1 ? 600 : 500 }}>
                {i + 1}. {s}
              </div>
            </div>
          ))}
        </div>

        <div className="ll-eyebrow">step 2 of 4</div>
        <h1 style={{ fontFamily: "var(--font-serif)", fontSize: 36, fontWeight: 500, margin: "8px 0 8px", letterSpacing: "-0.02em" }}>
          Tell us about your shelves.
        </h1>
        <p style={{ fontSize: 14.5, color: "var(--fg-2)", margin: "0 0 28px", maxWidth: 480 }}>
          Where are physical books located? You can edit these later in Settings.
        </p>

        <div style={{ display: "flex", flexDirection: "column", gap: 14 }}>
          {[
            { name: "HQ · Floor 3 lounge", count: "~210 books", note: "primary collection" },
            { name: "HQ · Maya's office", count: "~40 books", note: "reference" },
            { name: "Remote · NYC studio", count: "~12 books", note: "" },
          ].map((sh, i) => (
            <Card key={i} padding={16} style={{ display: "flex", alignItems: "center", gap: 14 }}>
              <div style={{ width: 38, height: 38, borderRadius: 8, background: "var(--accent-soft)", color: "var(--accent)", display: "grid", placeItems: "center" }}>
                <Icon name="location" size={18} />
              </div>
              <div style={{ flex: 1 }}>
                <div style={{ fontSize: 14, fontWeight: 600 }}>{sh.name}</div>
                <div style={{ fontSize: 12, color: "var(--fg-3)" }} className="ll-mono">{sh.count} {sh.note && `· ${sh.note}`}</div>
              </div>
              <Button variant="ghost" size="sm" icon="edit" />
              <Button variant="ghost" size="sm" icon="trash" />
            </Card>
          ))}
          <button style={{
            display: "flex", alignItems: "center", gap: 8, padding: 14,
            background: "transparent", border: "1.5px dashed var(--border-strong)",
            borderRadius: "var(--r-md)", color: "var(--fg-2)", fontSize: 13.5, fontWeight: 500,
            cursor: "pointer", justifyContent: "center", fontFamily: "var(--font-sans)",
          }}>
            <Icon name="plus" size={16} /> Add a shelf
          </button>
        </div>

        <div style={{ display: "flex", justifyContent: "space-between", marginTop: 36 }}>
          <Button variant="ghost" icon="chevron-left">Back</Button>
          <div style={{ display: "flex", gap: 10 }}>
            <Button variant="secondary">Skip for now</Button>
            <Button variant="primary" iconRight="arrow-right">Continue</Button>
          </div>
        </div>
      </div>
    </div>
  );
}

// ── Role selector (post-login for members) ─────────────────────────────────
function AuthWelcome() {
  return (
    <div className="ll-root" style={{ display: "flex", alignItems: "center", justifyContent: "center", padding: 48 }}>
      <div style={{ width: "100%", maxWidth: 540, textAlign: "center" }}>
        <div style={{ display: "inline-flex", padding: 14, background: "var(--accent-soft)", borderRadius: 16, color: "var(--accent)", marginBottom: 20 }}>
          <Icon name="book-open" size={28} strokeWidth={1.6} />
        </div>
        <h1 style={{ fontFamily: "var(--font-serif)", fontSize: 38, fontWeight: 500, margin: "0 0 12px", letterSpacing: "-0.02em" }}>
          Welcome, Priya.
        </h1>
        <p style={{ fontSize: 15, color: "var(--fg-2)", margin: "0 auto 32px", maxWidth: 380 }}>
          Three things to know before you start borrowing.
        </p>

        <div style={{ display: "flex", flexDirection: "column", gap: 12, textAlign: "left" }}>
          {[
            { icon: "book", title: "Up to 4 books at a time", body: "Physical and digital combined." },
            { icon: "calendar", title: "28 days for physical", body: "14 days for digital. Renew once if no one's waiting." },
            { icon: "location", title: "Pick up on floor 3", body: "There's a shelf labelled \"checked out\" by the kitchen — books are waiting there." },
          ].map((it, i) => (
            <div key={i} style={{ display: "flex", gap: 14, padding: 16, background: "var(--bg-card)", border: "1px solid var(--border-subtle)", borderRadius: "var(--r-md)" }}>
              <div style={{ width: 36, height: 36, borderRadius: 8, background: "var(--accent-soft)", color: "var(--accent)", display: "grid", placeItems: "center", flex: "0 0 36px" }}>
                <Icon name={it.icon} size={17} />
              </div>
              <div>
                <div style={{ fontSize: 14, fontWeight: 600 }}>{it.title}</div>
                <div style={{ fontSize: 13, color: "var(--fg-2)", marginTop: 2 }}>{it.body}</div>
              </div>
            </div>
          ))}
        </div>

        <Button variant="primary" size="lg" full iconRight="arrow-right" style={{ marginTop: 28 }}>
          Browse the library
        </Button>
      </div>
    </div>
  );
}

Object.assign(window, { AuthLogin, AuthOnboarding, AuthWelcome });
