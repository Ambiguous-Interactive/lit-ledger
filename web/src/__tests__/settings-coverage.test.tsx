import { describe, it, expect } from "vitest";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { REGISTRY, type Setting } from "@/lib/settings-registry";

// -----------------------------------------------------------------------------
// Settings coverage invariant.
//
// Every Surfaced setting in the auto-generated registry mirror MUST be
// rendered in the Settings UI somewhere. The test reads the relevant page
// source as a string and asserts the key appears as a literal — either
// via an explicit `<SettingField setting={REGISTRY_BY_KEY[<key>]} />`
// reference or as a string literal used to drive a legacy custom control
// (the gradual migration path documented in Phase 7 §9 and
// .llm/skills/settings-registry/SKILL.md).
//
// Two surfaces are checked:
//
//   1. `Settings.tsx` — every `surfaced=true && wizardStep === ""` key.
//   2. `SetupWizard.tsx` — every `surfaced=true && wizardStep !== ""` key.
//
// The legacy-render allowlist below names settings that appear in
// `Settings.tsx` via legacy custom controls (not the new <SettingField>).
// Each entry needs a one-line rationale comment so the next agent
// touching the file knows why the migration hasn't happened yet.
//
// Adding a Surfaced setting to the registry without wiring it to the UI
// is a regression — the test fires a clear failure with the missing key
// names so the author can either (a) render the setting in the right
// page, (b) add it to the allowlist with a rationale, or (c) flip
// `surfaced=false` on the registry entry.
// -----------------------------------------------------------------------------

// Settings.tsx legacy-render allowlist. Keys here are rendered via the
// page's pre-Phase 7 controls (manual <Input> + setConfig call sites);
// the migration to <SettingField> is gradual and tracked in Phase 9 of
// the settings-registry skill. The string match still has to hit the
// source — these entries are checked the same way (literal search), the
// allowlist exists purely to document the WHY for each unmigrated key.
const SETTINGS_LEGACY_ALLOWLIST: ReadonlyArray<{
  key: string;
  rationale: string;
}> = [
  {
    key: "data_directory_override",
    rationale:
      "Rendered manually via PathInputWithBrowser + getConfig/setConfig call sites; covered by `useFSStat` validation. Migrate when SettingField gains optional purposeHint pass-through.",
  },
  {
    key: "mega_library_backup",
    rationale:
      "Rendered as a structured form (CalibreBackupConfig) — the JSON value would need a custom editor before it can land on SettingField (KindJSON is a Textarea fallback today).",
  },
];

// SetupWizard.tsx allowlist. Each surfaced wizard-step setting is
// expected to appear in the wizard source by literal key match. Currently
// nothing is allowlisted, but the slot exists so the next agent can
// document a rationale rather than silently dropping coverage.
const WIZARD_LEGACY_ALLOWLIST: ReadonlyArray<{
  key: string;
  rationale: string;
}> = [];

function loadSource(relPath: string): string {
  const abs = resolve(process.cwd(), relPath);
  return readFileSync(abs, "utf8");
}

function surfacedSettingsTopLevel(): Setting[] {
  return REGISTRY.filter((s) => s.surfaced && s.wizardStep === "");
}

function surfacedSettingsWizard(): Setting[] {
  return REGISTRY.filter((s) => s.surfaced && s.wizardStep !== "");
}

function findMissing(
  source: string,
  required: ReadonlyArray<Setting>,
  allowlistKeys: ReadonlySet<string>,
): string[] {
  const missing: string[] = [];
  for (const setting of required) {
    if (allowlistKeys.has(setting.key)) {
      // Allowlisted entries still must appear in the source by literal
      // match — the allowlist is a rationale registry, not a coverage
      // exception. (If an entry is genuinely absent, drop it from the
      // allowlist OR flip `surfaced=false` on the registry side.)
    }
    if (!source.includes(setting.key)) {
      missing.push(setting.key);
    }
  }
  return missing;
}

describe("settings coverage contract", () => {
  it("every surfaced top-level setting is referenced in Settings.tsx", () => {
    const src = loadSource("src/pages/Settings.tsx");
    const required = surfacedSettingsTopLevel();
    expect(required.length).toBeGreaterThan(0);

    const allowlistKeys = new Set(
      SETTINGS_LEGACY_ALLOWLIST.map((entry) => entry.key),
    );
    const missing = findMissing(src, required, allowlistKeys);
    expect(
      missing,
      `Settings.tsx is missing references for surfaced settings — ` +
        `add a <SettingField setting={REGISTRY_BY_KEY['<key>']} /> ` +
        `usage, render the key manually, or extend ` +
        `SETTINGS_LEGACY_ALLOWLIST with a rationale: ${JSON.stringify(missing)}`,
    ).toEqual([]);
  });

  it("every surfaced wizard-step setting is referenced in SetupWizard.tsx", () => {
    const src = loadSource("src/pages/SetupWizard.tsx");
    const required = surfacedSettingsWizard();
    expect(required.length).toBeGreaterThan(0);

    const allowlistKeys = new Set(
      WIZARD_LEGACY_ALLOWLIST.map((entry) => entry.key),
    );
    const missing = findMissing(src, required, allowlistKeys);
    expect(
      missing,
      `SetupWizard.tsx is missing references for surfaced settings — ` +
        `wire each missing key to the matching wizard step OR move ` +
        `it out of the wizard by clearing wizardStep on the Go side: ${JSON.stringify(missing)}`,
    ).toEqual([]);
  });

  it("legacy-render allowlist entries are not stale", () => {
    // Keep the allowlists honest: every entry must still match a
    // surfaced registry setting. If the registry ever drops a key,
    // this test forces a cleanup of the rationale list.
    const surfacedKeys = new Set(
      REGISTRY.filter((s) => s.surfaced).map((s) => s.key),
    );
    const stale = [
      ...SETTINGS_LEGACY_ALLOWLIST.map((e) => e.key),
      ...WIZARD_LEGACY_ALLOWLIST.map((e) => e.key),
    ].filter((k) => !surfacedKeys.has(k));
    expect(
      stale,
      `Stale entries in the legacy allowlist — remove them: ${JSON.stringify(stale)}`,
    ).toEqual([]);
  });
});
