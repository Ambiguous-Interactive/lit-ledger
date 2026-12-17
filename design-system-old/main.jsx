// Main App — composes the design canvas with all artboards, tweaks panel.

// prettier-ignore
const TWEAK_DEFAULTS = /*EDITMODE-BEGIN*/{
  "theme": "warm",
  "density": "comfortable",
  "catalogLayout": "grid",
  "accent": "#9a5224"
}/*EDITMODE-END*/;

// Wrap each artboard's content so it inherits theme & density tokens.
function Themed({ children, theme, density, accent }) {
  return (
    <div
      data-theme={theme}
      data-density={density}
      style={{ width: "100%", height: "100%", "--accent": accent }}
    >
      {children}
    </div>
  );
}

function App() {
  const [t, setTweak] = useTweaks(TWEAK_DEFAULTS);
  const wrap = (el) => (
    <Themed theme={t.theme} density={t.density} accent={t.accent}>
      {el}
    </Themed>
  );

  return (
    <>
      <TweaksPanel title="Tweaks">
        <TweakSection label="Theme">
          <TweakRadio
            label="Palette"
            value={t.theme}
            options={[
              { value: "warm", label: "Warm" },
              { value: "paper", label: "Paper" },
              { value: "dusk", label: "Dusk" },
            ]}
            onChange={(v) => setTweak("theme", v)}
          />
          <TweakColor
            label="Accent"
            value={t.accent}
            options={["#9a5224", "#1f5d8e", "#3a5d3a", "#7a3a8a", "#864618"]}
            onChange={(v) => setTweak("accent", v)}
          />
        </TweakSection>

        <TweakSection label="Density">
          <TweakRadio
            label="Rows"
            value={t.density}
            options={[
              { value: "compact", label: "Compact" },
              { value: "comfortable", label: "Comfy" },
              { value: "spacious", label: "Roomy" },
            ]}
            onChange={(v) => setTweak("density", v)}
          />
        </TweakSection>

        <TweakSection label="Catalog">
          <TweakRadio
            label="Layout"
            value={t.catalogLayout}
            options={[
              { value: "grid", label: "Grid" },
              { value: "list", label: "List" },
            ]}
            onChange={(v) => setTweak("catalogLayout", v)}
          />
        </TweakSection>
      </TweaksPanel>

      <DesignCanvas
        title="Lit Ledger"
        subtitle="Library management — admin web, user web, mobile. Toggle Tweaks for theme & density."
      >
        {/* ───────────────── ADMIN WEB ───────────────── */}
        <DCSection
          id="admin-web"
          title="Admin · web"
          subtitle="The librarian's surface — catalog, loans, members, observability"
        >
          <DCArtboard
            id="a-dash"
            label="01 · Dashboard"
            width={1280}
            height={820}
          >
            {wrap(<AdminDashboard />)}
          </DCArtboard>
          <DCArtboard
            id="a-library"
            label="02 · Library"
            width={1280}
            height={820}
          >
            {wrap(<AdminLibrary />)}
          </DCArtboard>
          <DCArtboard
            id="a-book-edit"
            label="03 · Book edit"
            width={1280}
            height={920}
          >
            {wrap(<AdminBookEdit />)}
          </DCArtboard>
          <DCArtboard
            id="a-contacts"
            label="04 · Contacts"
            width={1280}
            height={820}
          >
            {wrap(<AdminContacts />)}
          </DCArtboard>
          <DCArtboard id="a-loans" label="05 · Loans" width={1280} height={820}>
            {wrap(<AdminLoans />)}
          </DCArtboard>
          <DCArtboard
            id="a-activity"
            label="06 · Activity"
            width={1280}
            height={820}
          >
            {wrap(<AdminActivity />)}
          </DCArtboard>
          <DCArtboard
            id="a-obs"
            label="07 · Observability"
            width={1280}
            height={920}
          >
            {wrap(<AdminObservability />)}
          </DCArtboard>
        </DCSection>

        {/* ───────────────── USER WEB ───────────────── */}
        <DCSection
          id="user-web"
          title="User · web"
          subtitle="Borrower-facing — browse, detail, shelf, recommendations"
        >
          <DCArtboard
            id="u-cat"
            label={`01 · Catalog · ${t.catalogLayout}`}
            width={1280}
            height={900}
          >
            {wrap(<UserCatalog layout={t.catalogLayout} density={t.density} />)}
          </DCArtboard>
          <DCArtboard
            id="u-cat-alt"
            label={`02 · Catalog · ${t.catalogLayout === "grid" ? "list" : "grid"}`}
            width={1280}
            height={900}
          >
            {wrap(
              <UserCatalog
                layout={t.catalogLayout === "grid" ? "list" : "grid"}
                density={t.density}
              />,
            )}
          </DCArtboard>
          <DCArtboard
            id="u-detail"
            label="03 · Book detail"
            width={1280}
            height={900}
          >
            {wrap(<UserBookDetail />)}
          </DCArtboard>
          <DCArtboard
            id="u-shelf"
            label="04 · My shelf"
            width={1280}
            height={900}
          >
            {wrap(<UserShelf />)}
          </DCArtboard>
          <DCArtboard
            id="u-recs"
            label="05 · For you"
            width={1280}
            height={900}
          >
            {wrap(<UserRecommendations />)}
          </DCArtboard>
        </DCSection>

        {/* ───────────────── FLOWS ───────────────── */}
        <DCSection
          id="flows"
          title="Flows · physical & digital"
          subtitle="Multi-step checkouts and digital requests"
        >
          <DCArtboard
            id="f-co-confirm"
            label="P1 · Confirm"
            width={1080}
            height={780}
          >
            {wrap(<CheckoutConfirm />)}
          </DCArtboard>
          <DCArtboard
            id="f-co-success"
            label="P2 · Picked up"
            width={1080}
            height={780}
          >
            {wrap(<CheckoutSuccess />)}
          </DCArtboard>
          <DCArtboard id="f-req" label="D1 · Format" width={1080} height={820}>
            {wrap(<DigitalRequest />)}
          </DCArtboard>
          <DCArtboard
            id="f-req-success"
            label="D2 · In queue"
            width={1080}
            height={780}
          >
            {wrap(<DigitalRequestSuccess />)}
          </DCArtboard>
        </DCSection>

        {/* ───────────────── AUTH ───────────────── */}
        <DCSection
          id="auth"
          title="Auth & onboarding"
          subtitle="First impressions"
        >
          <DCArtboard
            id="x-login"
            label="01 · Sign in"
            width={1100}
            height={720}
          >
            {wrap(<AuthLogin />)}
          </DCArtboard>
          <DCArtboard
            id="x-onboard"
            label="02 · Onboarding (admin)"
            width={900}
            height={780}
          >
            {wrap(<AuthOnboarding />)}
          </DCArtboard>
          <DCArtboard
            id="x-welcome"
            label="03 · Welcome (member)"
            width={900}
            height={780}
          >
            {wrap(<AuthWelcome />)}
          </DCArtboard>
        </DCSection>

        {/* ───────────────── MOBILE ───────────────── */}
        <DCSection
          id="mobile"
          title="User · mobile"
          subtitle="Native-feeling iOS surfaces inside the same warm system"
        >
          <DCArtboard id="m-cat" label="01 · Catalog" width={402} height={874}>
            <IOSDevice width={402} height={874} dark={t.theme === "dusk"}>
              {wrap(<MobileCatalog />)}
            </IOSDevice>
          </DCArtboard>
          <DCArtboard
            id="m-detail"
            label="02 · Book detail"
            width={402}
            height={874}
          >
            <IOSDevice width={402} height={874} dark={t.theme === "dusk"}>
              {wrap(<MobileBookDetail />)}
            </IOSDevice>
          </DCArtboard>
          <DCArtboard
            id="m-confirm"
            label="03 · Confirm"
            width={402}
            height={874}
          >
            <IOSDevice width={402} height={874} dark={t.theme === "dusk"}>
              {wrap(<MobileCheckoutConfirm />)}
            </IOSDevice>
          </DCArtboard>
          <DCArtboard
            id="m-success"
            label="04 · Picked up"
            width={402}
            height={874}
          >
            <IOSDevice width={402} height={874} dark={t.theme === "dusk"}>
              {wrap(<MobileCheckoutSuccess />)}
            </IOSDevice>
          </DCArtboard>
          <DCArtboard
            id="m-shelf"
            label="05 · My shelf"
            width={402}
            height={874}
          >
            <IOSDevice width={402} height={874} dark={t.theme === "dusk"}>
              {wrap(<MobileShelf />)}
            </IOSDevice>
          </DCArtboard>
          <DCArtboard id="m-loans" label="06 · Loans" width={402} height={874}>
            <IOSDevice width={402} height={874} dark={t.theme === "dusk"}>
              {wrap(<MobileLoans />)}
            </IOSDevice>
          </DCArtboard>
        </DCSection>
      </DesignCanvas>
    </>
  );
}

ReactDOM.createRoot(document.getElementById("root")).render(<App />);
