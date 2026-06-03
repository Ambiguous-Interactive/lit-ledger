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

test("contract runner rejects non-kebab-case HTML entrypoint files", () => {
  const dir = mkdtempSync(join(tmpdir(), "design-system-contracts-"));
  try {
    writeFixture(dir, "litLedger.html", '<script src="main.jsx"></script>');
    writeFixture(
      dir,
      "main.jsx",
      `
      const TWEAK_DEFAULTS = /*EDITMODE-BEGIN*/({ density: "comfortable" })/*EDITMODE-END*/;
	      function App() {
        const t = TWEAK_DEFAULTS;
        return <><main>{t.density}</main><Input value="x" readOnly /></>;
      }
    `,
    );
    writeFixture(
      dir,
      "screens-admin-2.jsx",
      `
      const LOANS = [];
      const visibleLoans = LOANS.filter((loan) => loan);
	      function AdminLoans() {
        return <>{visibleLoans.map((loan) => <span>{loan.id}</span>)}</>;
      }
    `,
    );
    writeFixture(
      dir,
      "design-canvas.jsx",
      `
	      function DesignCanvas() {
        const settled = true;
        const latestSections = [];
        const dirtySections = { current: false };
        const flushPendingWrite = () => {};
        window.addEventListener("pagehide", flushPendingWrite);
        return settled && latestSections && !dirtySections.current ? null : null;
      }
    `,
    );

    const failures = collectDesignSystemContractFailures({
      targetDesignDir: dir,
    });

    assert.match(
      failures.join("\n"),
      /litLedger\.html: HTML entrypoint filenames must be lowercase kebab-case ending in \.html/,
    );
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

function writeFixture(root, fileName, body) {
  mkdirSync(root, { recursive: true });
  writeFileSync(join(root, fileName), `${body.trim()}\n`, "utf8");
}
