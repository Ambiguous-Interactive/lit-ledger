#!/usr/bin/env node
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

import {
  collectDesignSystemContractFailures,
  isKebabCaseHtmlEntrypointName,
} from "./check-design-system-contracts.mjs";

test("HTML entrypoint names must be lowercase kebab-case", () => {
  const accepted = [
    "index.html",
    "lit-ledger.html",
    "lit-ledger-design.html",
    "screen-2.html",
  ];

  for (const fileName of accepted) {
    assert.equal(
      isKebabCaseHtmlEntrypointName(fileName),
      true,
      `${fileName} should be accepted`,
    );
  }

  const rejected = [
    "litLedger.html",
    "Lit-ledger.html",
    "lit_ledger.html",
    "lit ledger.html",
    "Lit Ledger.html",
    "lit--ledger.html",
    "-lit-ledger.html",
    "lit-ledger-.html",
    "lit-ledger.HTML",
    "lit.ledger.html",
  ];

  for (const fileName of rejected) {
    assert.equal(
      isKebabCaseHtmlEntrypointName(fileName),
      false,
      `${fileName} should be rejected`,
    );
  }
});

test("a valid reworked design-system fixture has no contract failures", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });
    assert.deepEqual(failures, [], failures.join("\n"));
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner rejects non-kebab-case HTML entrypoint files", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(dir, "Lit Ledger.html", '<script src="main.jsx"></script>');

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /Lit Ledger\.html: HTML entrypoint filenames must be lowercase kebab-case ending in \.html/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner detects tweaks that never reach the canvas", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    // density tweak is read only inside the TweaksPanel — no canvas effect.
    writeFixture(
      dir,
      "main.jsx",
      `
      const TWEAK_DEFAULTS = /*EDITMODE-BEGIN*/{ "theme": "warm", "density": "comfortable" }/*EDITMODE-END*/;
      function Harness() {
        const [tw, setTweak] = useTweaks(TWEAK_DEFAULTS);
        return (
          <>
            <main data-theme={tw.theme}>{tw.theme}</main>
            <TweaksPanel>
              <TweakRadio value={tw.density} onChange={(v) => setTweak("density", v)} />
            </TweaksPanel>
          </>
        );
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /tweak "density" is only read by the TweaksPanel and has no canvas effect/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner requires the loans screen to render filtered rows", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    // Renders the unfiltered store list directly — must be rejected.
    writeFixture(
      dir,
      "admin-loans.jsx",
      `
      function AdminLoans() {
        const st = useStore();
        return <>{st.loans.map((l) => <span>{l.id}</span>)}</>;
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans must derive loan subsets via store/,
    );
    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans must render a derived\/filtered collection, not the unfiltered loan list directly/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner rejects raw loan aliases rendered through derived names", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "admin-loans.jsx",
      `
      function AdminLoans() {
        const st = useStore();
        const overdue = st.loans.filter((l) => l.status === "overdue");
        const active = st.loans.filter((l) => l.status !== "overdue");
        const rawLoans = st.loans;
        const shown = active.length ? active : rawLoans;
        return (
          <>
            <OpHeader title="loans" subtitle={\`\${active.length} active · \${overdue.length} overdue\`} />
            {shown.map((l) => <span>{l.id}</span>)}
          </>
        );
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans must render a derived\/filtered collection, not the unfiltered loan list directly/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner rejects cloned raw loan collections", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "admin-loans.jsx",
      `
      function AdminLoans() {
        const st = useStore();
        const overdue = st.loans.filter((l) => l.status === "overdue");
        const active = st.loans.filter((l) => l.status !== "overdue");
        const shown = [...st.loans];
        return (
          <>
            <OpHeader title="loans" subtitle={\`\${active.length} active · \${overdue.length} overdue\`} />
            {shown.map((l) => <span>{l.id}</span>)}
          </>
        );
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans must render a derived\/filtered collection, not the unfiltered loan list directly/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner requires shown loans to derive from active and overdue subsets", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "admin-loans.jsx",
      `
      function AdminLoans() {
        const st = useStore();
        const overdue = st.loans.filter((l) => l.status === "overdue");
        const active = st.loans.filter((l) => l.status !== "overdue");
        const shown = st.loans.filter(() => true);
        return (
          <>
            <OpHeader title="loans" subtitle={\`\${active.length} active · \${overdue.length} overdue\`} />
            {shown.map((l) => <span>{l.id}</span>)}
          </>
        );
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans must render a derived\/filtered collection, not the unfiltered loan list directly/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner scopes loan filters and stats to the target components", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "admin-loans.jsx",
      `
      function DecoyLoans() {
        const st = useStore();
        const overdue = st.loans.filter((l) => l.status === "overdue");
        const active = st.loans.filter((l) => l.status !== "overdue");
        return <>{active.length + overdue.length}</>;
      }
      function AdminLoans() {
        const st = useStore();
        const overdue = st.loans.filter(() => false);
        const active = st.loans.filter(() => true);
        const shown = active;
        return (
          <>
            <OpHeader title="loans" subtitle={\`\${active.length} active · \${overdue.length} overdue\`} />
            {shown.map((l) => <span>{l.id}</span>)}
          </>
        );
      }
    `,
    );
    writeFixture(
      dir,
      "admin-core.jsx",
      `
      function formatOverdueLoanMessage(count) {
        return count === 0 ? "nothing overdue. the shelves are in good order." : \`\${count} loans are overdue.\`;
      }
      function DecoyDashboard() {
        const st = useStore();
        const overdue = st.loans.filter((loan) => loan.status === "overdue");
        const activeLoans = st.loans.filter((loan) => loan.status !== "overdue");
        return <StatRail stats={[{ label: "active loans", value: String(activeLoans.length) }]} />;
      }
      function AdminDashboard() {
        const st = useStore();
        const overdue = st.loans.filter(() => false);
        const activeLoans = st.loans.filter(() => true);
        return (
          <>
            <StatRail stats={[{ label: "active loans", value: String(st.loans.length) }]} />
            <div>{formatOverdueLoanMessage(overdue.length)}</div>
          </>
        );
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans overdue count must derive from/,
    );
    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans active count must derive from/,
    );
    assert.match(
      failures.join("\n"),
      /admin-core\.jsx: AdminDashboard activeLoans must derive from/,
    );
    assert.match(
      failures.join("\n"),
      /admin-core\.jsx: AdminDashboard active loans StatRail value must be String\(activeLoans\.length\)/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner requires active loan summaries to use derived counts", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "admin-loans.jsx",
      `
      function AdminLoans() {
        const st = useStore();
        const overdue = st.loans.filter((l) => l.status === "overdue");
        const active = st.loans.filter((l) => l.status !== "overdue");
        const shown = active;
        return (
          <>
            <OpHeader title="loans" subtitle={\`\${st.loans.length} active · \${overdue.length} overdue\`} />
            {shown.map((l) => <span>{l.id}</span>)}
          </>
        );
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans active summary must use the derived active count/,
    );
    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans active summary must render `\$\{active\.length\} active`/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner validates active and overdue loan filter predicates", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "admin-loans.jsx",
      `
      function AdminLoans() {
        const st = useStore();
        const overdue = st.loans.filter(() => false);
        const active = st.loans.filter(() => true);
        const shown = active;
        return (
          <>
            <OpHeader title="loans" subtitle={\`\${active.length} active · \${overdue.length} overdue\`} />
            {shown.map((l) => <span>{l.id}</span>)}
          </>
        );
      }
    `,
    );
    writeFixture(
      dir,
      "admin-core.jsx",
      `
      function formatOverdueLoanMessage(count) {
        return count === 0 ? "nothing overdue. the shelves are in good order." : \`\${count} loans are overdue.\`;
      }
      function AdminDashboard() {
        const st = useStore();
        const overdue = st.loans.filter(() => false);
        const activeLoans = st.loans.filter(() => true);
        return (
          <>
            <StatRail stats={[{ label: "active loans", value: String(activeLoans.length) }]} />
            <div>{formatOverdueLoanMessage(overdue.length)}</div>
          </>
        );
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans overdue count must derive from/,
    );
    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans active count must derive from/,
    );
    assert.match(
      failures.join("\n"),
      /admin-core\.jsx: AdminDashboard overdue count must derive from/,
    );
    assert.match(
      failures.join("\n"),
      /admin-core\.jsx: AdminDashboard activeLoans must derive from/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner rejects unreachable loan filter predicate returns", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "admin-loans.jsx",
      `
      function AdminLoans() {
        const st = useStore();
        const overdue = st.loans.filter((loan) => {
          return false;
          return loan.status === "overdue";
        });
        const active = st.loans.filter((loan) => {
          return true;
          return loan.status !== "overdue";
        });
        const shown = active;
        return (
          <>
            <OpHeader title="loans" subtitle={\`\${active.length} active · \${overdue.length} overdue\`} />
            {shown.map((l) => <span>{l.id}</span>)}
          </>
        );
      }
    `,
    );
    writeFixture(
      dir,
      "admin-core.jsx",
      `
      function formatOverdueLoanMessage(count) {
        return count === 0 ? "nothing overdue. the shelves are in good order." : \`\${count} loans are overdue.\`;
      }
      function AdminDashboard() {
        const st = useStore();
        const overdue = st.loans.filter((loan) => {
          return false;
          return loan.status === "overdue";
        });
        const activeLoans = st.loans.filter((loan) => {
          return true;
          return loan.status !== "overdue";
        });
        return (
          <>
            <StatRail stats={[{ label: "active loans", value: String(activeLoans.length) }]} />
            <div>{formatOverdueLoanMessage(overdue.length)}</div>
          </>
        );
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans overdue count must derive from/,
    );
    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans active count must derive from/,
    );
    assert.match(
      failures.join("\n"),
      /admin-core\.jsx: AdminDashboard overdue count must derive from/,
    );
    assert.match(
      failures.join("\n"),
      /admin-core\.jsx: AdminDashboard activeLoans must derive from/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner requires the loans header to include an active loan summary", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "admin-loans.jsx",
      `
      function AdminLoans() {
        const st = useStore();
        const overdue = st.loans.filter((l) => l.status === "overdue");
        const active = st.loans.filter((l) => l.status !== "overdue");
        const shown = active;
        return (
          <>
            <OpHeader title="loans" subtitle={\`\${overdue.length} overdue\`} />
            {shown.map((l) => <span>{l.id}</span>)}
          </>
        );
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /admin-loans\.jsx: AdminLoans active summary must render `\$\{active\.length\} active`/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner requires dashboard active and overdue counts to stay data-derived", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "admin-core.jsx",
      `
      function AdminDashboard() {
        const st = useStore();
        const overdue = st.loans.filter((l) => l.status === "overdue");
        const activeLoans = st.loans.filter((l) => l.status !== "overdue");
        return (
          <>
            <StatRail stats={[{ label: "active loans", value: String(st.loans.length) }]} />
            <div>{overdue.length ? "two books are over a week late. time for a friendly nudge." : "nothing overdue."}</div>
          </>
        );
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /admin-core\.jsx: AdminDashboard active loans stat must render activeLoans\.length/,
    );
    assert.match(
      failures.join("\n"),
      /admin-core\.jsx: AdminDashboard overdue action copy must use the live overdue count/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner validates the actual dashboard active-loans StatRail object", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "admin-core.jsx",
      `
      function formatOverdueLoanMessage(count) {
        return count === 0 ? "nothing overdue. the shelves are in good order." : \`\${count} loans are overdue.\`;
      }
      function AdminDashboard() {
        const st = useStore();
        const overdue = st.loans.filter((loan) => loan.status === "overdue");
        const activeLoans = st.loans.filter((loan) => loan.status !== "overdue");
        const rawLoanCount = st.loans.length;
        const decoy = { label: "not rendered", value: String(activeLoans.length) };
        return (
          <>
            <StatRail stats={[{ label: "active loans", value: String(activeLoans.length), ...{ value: String(rawLoanCount) } }, decoy]} />
            <div>{formatOverdueLoanMessage(overdue.length)}</div>
          </>
        );
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /admin-core\.jsx: AdminDashboard active loans StatRail object must not use spread properties/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner keeps design-system color docs aligned with the web token bridge", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    const designDocPath = join(dir, "design-system.md");
    const webIndexCssPath = join(dir, "index.css");
    writeFixture(
      dir,
      "design-system.md",
      validDesignSystemColorDoc({
        warmMutedForeground: "#8e6a47",
      }),
    );
    writeFixture(dir, "index.css", validWebIndexCssTokenBridge());

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetDesignDocPath: designDocPath,
      targetWebIndexCssPath: webIndexCssPath,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /--color-muted-foreground Warm value #8e6a47 must match .*:root --ll-fg-3: #805936/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner requires reader-facing screen patterns in the design docs", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    const designDocPath = join(dir, "design-system.md");
    const webIndexCssPath = join(dir, "index.css");
    writeFixture(
      dir,
      "design-system.md",
      validDesignSystemColorDoc().replace(
        "## Reader-Facing Screen Patterns",
        "## Deferred Reader Notes",
      ),
    );
    writeFixture(dir, "index.css", validWebIndexCssTokenBridge());

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetDesignDocPath: designDocPath,
      targetWebIndexCssPath: webIndexCssPath,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /design-system\.md: Design system docs must include "## Reader-Facing Screen Patterns"/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner requires every reader-facing flow inside the reader section", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    const designDocPath = join(dir, "design-system.md");
    const webIndexCssPath = join(dir, "index.css");
    writeFixture(
      dir,
      "design-system.md",
      `${validDesignSystemColorDoc().replace("- Settings/profile", "- Account notes")}\n## Appendix\n\nSettings/profile`,
    );
    writeFixture(dir, "index.css", validWebIndexCssTokenBridge());

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetDesignDocPath: designDocPath,
      targetWebIndexCssPath: webIndexCssPath,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /design-system\.md: Reader-Facing Screen Patterns section must include a "Settings\/profile:" bullet/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner requires substantive reader-facing flow guidance", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    const designDocPath = join(dir, "design-system.md");
    const webIndexCssPath = join(dir, "index.css");
    writeFixture(
      dir,
      "design-system.md",
      validDesignSystemColorDoc().replace(
        "- Book detail: lead with cover, title, progress, authorization, and clean-asset state.",
        "- Book detail: title.",
      ),
    );
    writeFixture(dir, "index.css", validWebIndexCssTokenBridge());

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetDesignDocPath: designDocPath,
      targetWebIndexCssPath: webIndexCssPath,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /design-system\.md: Reader-Facing Screen Patterns "Book detail" bullet must include substantive guidance/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner rejects duplicate guarded CSS token blocks", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    const designDocPath = join(dir, "design-system.md");
    const webIndexCssPath = join(dir, "index.css");
    writeFixture(dir, "design-system.md", validDesignSystemColorDoc());
    writeFixture(
      dir,
      "index.css",
      `
      ${validWebIndexCssTokenBridge()}
      :root /* duplicate override */, body {
        --ll-fg-3: #000000;
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetDesignDocPath: designDocPath,
      targetWebIndexCssPath: webIndexCssPath,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /index\.css: duplicate CSS block for guarded selector :root/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner rejects side effects inside functional state updaters", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "store.jsx",
      `
      function StoreProvider() {
        const [state, setState] = React.useState({ loans: [] });
        const [toasts, setToasts] = React.useState([]);
        const pushActivity = () => {};
        const toast = () => {};
        const api = {
          returnLoan: (loanId) => {
            setState((s) => {
              const eventId = uid("ev");
              const stamped = nowStamp();
              const palette = Math.random();
              const dateStamp = Date.now();
              const date = new Date();
              const uuid = crypto.randomUUID();
              crypto.getRandomValues(new Uint8Array(8));
              const loanAlias = s.loans;
              const { loans: destructuredLoans } = s;
              s.loans.push({ id: loanId });
              loanAlias.splice(0, 1);
              destructuredLoans.pop();
              Object.assign(s, { lastLoanId: loanId });
              Object.assign(loanAlias, []);
              pushActivity("patron", "returned", loanId, "loan");
              toast("returned");
              setToasts((items) => items);
              return { ...s, eventId, stamped, palette, dateStamp, date, uuid };
            });
          },
        };
        return <StoreContext.Provider value={{ ...state, ...api, toasts }} />;
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; move pushActivity\(\) after the updater completes/,
    );
    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; move toast\(\) after the updater completes/,
    );
    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; move setToasts\(\) after the updater completes/,
    );
    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; move uid\(\) after the updater completes/,
    );
    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; move nowStamp\(\) after the updater completes/,
    );
    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; move Math\.random\(\) after the updater completes/,
    );
    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; move Date\.now\(\) after the updater completes/,
    );
    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; move new Date\(\) after the updater completes/,
    );
    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; move crypto\.randomUUID\(\) after the updater completes/,
    );
    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; move crypto\.getRandomValues\(\) after the updater completes/,
    );
    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; do not mutate updater argument "s"/,
    );
    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; do not mutate updater-derived binding "loanAlias"/,
    );
    assert.match(
      failures.join("\n"),
      /store\.jsx: functional state updater for setState must be pure; do not mutate updater-derived binding "destructuredLoans"/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner rejects outer binding mutation inside functional state updaters", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "store.jsx",
      `
      function StoreProvider() {
        const [state, setState] = React.useState({ loans: [] });
        const api = {
          returnLoan: (loanId) => {
            let returnedLoan = null;
            let committed = false;
            let attempts = 0;
            setState((s) => {
              let localLoans = s.loans;
              const loan = s.loans.find((l) => l.id === loanId);
              if (!loan) return s;
              returnedLoan = loan;
              committed = true;
              attempts++;
              s.loans = [];
              localLoans = localLoans.filter((l) => l.id !== loanId);
              return { ...s, loans: localLoans };
            });
            if (committed && returnedLoan) return attempts;
          },
        };
        return <StoreContext.Provider value={{ ...state, ...api }} />;
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });
    const joined = failures.join("\n");

    assert.match(
      joined,
      /store\.jsx: functional state updater for setState must be pure; move assignment to outer binding "returnedLoan" outside the updater/,
    );
    assert.match(
      joined,
      /store\.jsx: functional state updater for setState must be pure; move assignment to outer binding "committed" outside the updater/,
    );
    assert.match(
      joined,
      /store\.jsx: functional state updater for setState must be pure; move update to outer binding "attempts" outside the updater/,
    );
    assert.match(
      joined,
      /store\.jsx: functional state updater for setState must be pure; do not mutate updater argument "s"/,
    );
    assert.doesNotMatch(joined, /localLoans/);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner rejects stale render-state reads in mutating store actions", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "store.jsx",
      `
      function StoreProvider() {
        const [state, setState] = React.useState({
          books: [{ id: "book", available: 1 }],
          loans: [],
        });
        const api = {
          checkoutPhysical: (bookId) => {
            const { books } = state;
            const book = books.find((b) => b.id === bookId);
            if (!book || book.available <= 0) return false;
            setState((s) => ({
              ...s,
              books: s.books.map((b) => b.id === bookId ? { ...b, available: b.available - 1 } : b),
              loans: [{ id: "loan", bookId }, ...s.loans],
            }));
            return true;
          },
          bookById: (bookId) => state.books.find((b) => b.id === bookId),
        };
        return <StoreContext.Provider value={{ ...state, ...api }} />;
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });
    const joined = failures.join("\n");

    assert.match(
      joined,
      /store\.jsx: store api action "checkoutPhysical" must not read render state while mutating state; use stateRef\/applyStateTransition so commit decisions use the latest state/,
    );
    assert.doesNotMatch(joined, /bookById/);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner rejects unused local variables in the store", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeValidDesignFixture(dir);
    writeFixture(
      dir,
      "store.jsx",
      `
      function StoreProvider() {
        const [state, setState] = React.useState({ syncJobs: [] });
        const api = {
          retryJob: (jobId) => {
            setState((s) => s);
            const job = state.syncJobs.find((j) => j.id === jobId);
          },
        };
        return <StoreContext.Provider value={{ ...state, ...api }} />;
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
      targetProductionRoots: [],
    });

    assert.match(
      failures.join("\n"),
      /store\.jsx: local variable "job" is unused; remove stale state snapshots instead of leaving dead reads/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner rejects production imports from the prototype export", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    const designDir = join(dir, "design-system");
    const appSrc = join(dir, "web", "src");
    writeValidDesignFixture(designDir);
    writeFixture(
      appSrc,
      "BadImport.tsx",
      `
      import PrototypeShell from "../../design-system/shells.jsx";

      export function BadImport() {
        return <PrototypeShell />;
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: designDir,
      targetProductionRoots: [appSrc],
    });

    assert.match(
      failures.join("\n"),
      /web\/src\/BadImport\.tsx: production code must not import from design-system\/; promote tokens\/components through production primitives instead/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("contract runner rejects production TypeScript import-equals from the prototype export", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    const designDir = join(dir, "design-system");
    const appSrc = join(dir, "web", "src");
    writeValidDesignFixture(designDir);
    writeFixture(
      appSrc,
      "BadImportEquals.ts",
      `
      import PrototypeShell = require("../../design-system/shells.jsx");

      export const shell = PrototypeShell;
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: designDir,
      targetProductionRoots: [appSrc],
    });

    assert.match(
      failures.join("\n"),
      /web\/src\/BadImportEquals\.ts: production code must not import from design-system\/; promote tokens\/components through production primitives instead/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

function writeFixture(root, fileName, body) {
  mkdirSync(root, { recursive: true });
  writeFileSync(join(root, fileName), `${body.trim()}\n`, "utf8");
}

function validDesignSystemColorDoc({ warmMutedForeground = "#805936" } = {}) {
  return `
    # Design System: Lit Ledger

    ## Color Palette

    | Token                      | Warm      | Paper     | Dusk      | Dispatch                 | Usage               |
    | -------------------------- | --------- | --------- | --------- | ------------------------ | ------------------- |
    | \`--color-background\`       | \`#faf1dd\` | \`#f9f5ed\` | \`#1f1812\` | \`#131312\`                | App canvas          |
    | \`--color-sidebar\`          | \`#f4e6c8\` | \`#f1eadb\` | \`#1a130d\` | \`#0a0a09\`                | Global nav          |
    | \`--color-card\`             | \`#fbf6e8\` | \`#ffffff\` | \`#261d15\` | \`#1c1c1b\`                | Cards, panels       |
    | \`--color-elev\`             | \`#ffffff\` | \`#ffffff\` | \`#2e231a\` | \`#1c1c1b\`                | Inputs, popovers    |
    | \`--color-foreground\`       | \`#3b2618\` | \`#2b1f14\` | \`#f3e6cf\` | \`#ffffff\`                | Primary text        |
    | \`--color-muted-foreground\` | \`${warmMutedForeground}\` | \`#7a614b\` | \`#a89173\` | \`#8a8a85\`                | Secondary text      |
    | \`--color-border\`           | \`#e6d4b2\` | \`#e7dcc7\` | \`#3a2c1f\` | \`#3a3a37\`                | Borders             |
    | \`--color-primary\`          | \`#9a5224\` | \`#9a5224\` | \`#c4742f\` | \`#ff4023\`                | Primary actions     |
    | \`--color-accent\`           | \`#e9d4be\` | \`#ecdcc7\` | \`#3a2515\` | \`rgba(255, 64, 35, 0.12)\` | Soft selected state |

    ## Reader-Facing Screen Patterns

    - Catalog browse/search: use search, filters, book-card grids, badges, and contextual empty states.
    - Book detail: lead with cover, title, progress, authorization, and clean-asset state.
    - Checkout/request/hold flows: show one primary action with availability, policy, and status feedback.
    - Shelf/progress: group reading shelves with private progress editing and clear state copy.
    - Loans: show reader-owned active, overdue, and history rows before admin tooling.
    - Notifications: group chronological unread/read items with direct links and source icons.
    - Settings/profile: separate identity, preferences, export, deactivate, and delete risk levels.
  `;
}

function validWebIndexCssTokenBridge() {
  return `
    :root {
      --ll-bg-canvas: #faf1dd;
      --ll-bg-sidebar: #f4e6c8;
      --ll-bg-card: #fbf6e8;
      --ll-bg-elev: #ffffff;
      --ll-fg-1: #3b2618;
      --ll-fg-3: #805936;
      --ll-border: #e6d4b2;
      --ll-accent: #9a5224;
      --ll-accent-soft: #e9d4be;
    }
    [data-theme="paper"] {
      --ll-bg-canvas: #f9f5ed;
      --ll-bg-sidebar: #f1eadb;
      --ll-bg-card: #ffffff;
      --ll-bg-elev: #ffffff;
      --ll-fg-1: #2b1f14;
      --ll-fg-3: #7a614b;
      --ll-border: #e7dcc7;
      --ll-accent: #9a5224;
      --ll-accent-soft: #ecdcc7;
    }
    [data-theme="dusk"] {
      --ll-bg-canvas: #1f1812;
      --ll-bg-sidebar: #1a130d;
      --ll-bg-card: #261d15;
      --ll-bg-elev: #2e231a;
      --ll-fg-1: #f3e6cf;
      --ll-fg-3: #a89173;
      --ll-border: #3a2c1f;
      --ll-accent: #c4742f;
      --ll-accent-soft: #3a2515;
    }
    [data-theme="dispatch"] {
      --ll-bg-canvas: #131312;
      --ll-bg-sidebar: #0a0a09;
      --ll-bg-card: #1c1c1b;
      --ll-bg-elev: #1c1c1b;
      --ll-fg-1: #ffffff;
      --ll-fg-3: #8a8a85;
      --ll-border: #3a3a37;
      --ll-accent: #ff4023;
      --ll-accent-soft: rgba(255, 64, 35, 0.12);
    }
  `;
}

// Mirrors the reworked design-system/ structure: a kebab-case HTML entrypoint,
// a store-driven harness whose tweaks reach the canvas, and a loans screen that
// renders filtered subsets of the store loan list.
function writeValidDesignFixture(root) {
  writeFixture(root, "lit-ledger.html", '<script src="main.jsx"></script>');
  writeFixture(
    root,
    "main.jsx",
    `
    const TWEAK_DEFAULTS = /*EDITMODE-BEGIN*/{ "theme": "warm", "density": "comfortable" }/*EDITMODE-END*/;
    function Harness() {
      const [tw, setTweak] = useTweaks(TWEAK_DEFAULTS);
      return (
        <>
          <main data-theme={tw.theme} data-density={tw.density}>{tw.theme}</main>
          <Input value="x" readOnly />
          <TweaksPanel>
            <TweakRadio value={tw.theme} onChange={(v) => setTweak("theme", v)} />
            <TweakRadio value={tw.density} onChange={(v) => setTweak("density", v)} />
          </TweaksPanel>
        </>
      );
    }
  `,
  );
  writeFixture(
    root,
    "admin-core.jsx",
    `
    function formatOverdueLoanMessage(count) {
      if (count === 0) return "nothing overdue. the shelves are in good order.";
      return count === 1
        ? "1 loan is overdue. time for a friendly nudge."
        : \`\${count} loans are overdue. time for a friendly nudge.\`;
    }
    function AdminDashboard() {
      const st = useStore();
      const overdue = st.loans.filter((l) => l.status === "overdue");
      const activeLoans = st.loans.filter((l) => l.status !== "overdue");
      return (
        <>
          <StatRail stats={[{ label: "active loans", value: String(activeLoans.length) }]} />
          <div>{formatOverdueLoanMessage(overdue.length)}</div>
        </>
      );
    }
  `,
  );
  writeFixture(
    root,
    "admin-loans.jsx",
    `
    function AdminLoans() {
      const st = useStore();
      const overdue = st.loans.filter((l) => l.status === "overdue");
      const active = st.loans.filter((l) => l.status !== "overdue");
      const shown = active.concat(overdue);
      return (
        <>
          <OpHeader title="loans" subtitle={\`\${active.length} active · \${overdue.length} overdue\`} />
          {shown.map((l) => <span>{l.id}</span>)}
        </>
      );
    }
  `,
  );
  writeFixture(
    root,
    "store.jsx",
    `
    function StoreProvider() {
      const [state, setState] = React.useState({ loans: [], activity: [] });
      const stateRef = React.useRef(state);
      const applyStateTransition = (transition) => {
        const current = stateRef.current;
        const result = transition(current);
        if (!result.nextState || result.nextState === current) return { ...result, committed: false };
        stateRef.current = result.nextState;
        setState(result.nextState);
        return { ...result, committed: true };
      };
      const pushActivity = (actor, action, target, kind) =>
        setState((s) => ({ ...s, activity: [{ actor, action, target, kind }, ...s.activity] }));
      const api = {
        returnLoan: (loanId) => {
          const result = applyStateTransition((s) => {
            const loan = s.loans.find((l) => l.id === loanId);
            if (!loan) return { nextState: s };
            return { nextState: { ...s, loans: s.loans.filter((l) => l.id !== loanId) }, loan };
          });
          if (result.committed && result.loan) {
            pushActivity(result.loan.userId, "returned", result.loan.bookId, "loan");
          }
        },
      };
      return <StoreContext.Provider value={{ ...state, ...api }} />;
    }
  `,
  );
}
