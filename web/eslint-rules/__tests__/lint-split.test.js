// @vitest-environment node

/**
 * @fileoverview Contract for the oxlint + ESLint split (see the "Lint split"
 * note in eslint.config.js).
 *
 * oxlint owns every rule it implements; ESLint turns those off through
 * eslint-plugin-oxlint and keeps the rest. These checks keep that split
 * honest without running either linter:
 *  - every rule the ESLint config enables (before the oxlint entries turn
 *    some off) runs in exactly one tool, for each kind of file;
 *  - ESLint never runs a react-hooks rule, because any of them brings back
 *    the React Compiler pass that the split moved to oxlint (about 9 s);
 *  - ESLint keeps type information, which three lit-ledger rules read and
 *    without which they silently do nothing.
 */

import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { ESLint } from "eslint";
import { describe, expect, it } from "vitest";

import eslintConfig from "../../eslint.config.js";

const webDir = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../..",
);
const oxlintConfig = JSON.parse(
  readFileSync(path.join(webDir, ".oxlintrc.json"), "utf8"),
);

// One path per kind of file the configs treat differently.
const SAMPLE_PATHS = [
  "src/components/Sample.tsx",
  "src/lib/sample.ts",
  "src/components/Sample.test.tsx",
  "src/lib/sample.test.ts",
  "src/components/__tests__/Sample.tsx",
  "src/test/sample-utils.tsx",
  "e2e/sample.spec.ts",
  "vite.config.ts",
];

// Rules ESLint keeps on purpose because oxlint has no stable equivalent.
const ESLINT_ONLY_CORE_RULES = new Set(["no-octal", "no-useless-assignment"]);

const PLUGIN_PREFIXES = {
  "typescript/": "typescript",
  "react/": "react",
  "jsx-a11y/": "jsx-a11y",
};

// typescript-eslint extension rules map onto oxlint's TS-aware core rule.
const CORE_EXTENSION_RULES = new Set([
  "no-unused-vars",
  "no-unused-expressions",
  "no-array-constructor",
]);

function toOxlintName(eslintRule) {
  if (eslintRule.startsWith("@typescript-eslint/")) {
    const name = eslintRule.slice("@typescript-eslint/".length);
    return CORE_EXTENSION_RULES.has(name) ? name : `typescript/${name}`;
  }
  if (eslintRule.startsWith("react-hooks/")) {
    return `react/${eslintRule.slice("react-hooks/".length)}`;
  }
  if (eslintRule === "react-refresh/only-export-components") {
    return "react/only-export-components";
  }
  return eslintRule;
}

function severity(setting) {
  return Array.isArray(setting) ? setting[0] : setting;
}

function isOn(setting) {
  const level = severity(setting);
  return level !== 0 && level !== "off";
}

async function enabledEslintRules(eslint, samplePath) {
  const config = await eslint.calculateConfigForFile(
    path.join(webDir, samplePath),
  );
  const rules = Object.entries(config.rules ?? {})
    .filter(([, setting]) => isOn(setting))
    .map(([rule]) => rule);
  return {
    rules: new Set(rules),
    parserOptions: config.languageOptions?.parserOptions ?? {},
  };
}

// oxlint applies matching overrides in order; a later "off" wins.
function enabledOxlintRules(samplePath) {
  const rules = new Map(Object.entries(oxlintConfig.rules ?? {}));
  for (const override of oxlintConfig.overrides ?? []) {
    if (
      override.files.some((glob) => path.posix.matchesGlob(samplePath, glob))
    ) {
      for (const [rule, setting] of Object.entries(override.rules ?? {})) {
        rules.set(rule, setting);
      }
    }
  }
  return new Set(
    [...rules].filter(([, setting]) => isOn(setting)).map(([rule]) => rule),
  );
}

const withSplit = new ESLint({ cwd: webDir });
const withoutSplit = new ESLint({
  cwd: webDir,
  overrideConfigFile: true,
  overrideConfig: eslintConfig.filter(
    (entry) => !entry.name?.startsWith("oxlint/"),
  ),
});

describe(".oxlintrc.json", () => {
  it("lints with types, fails on warnings and audits only oxlint directives", () => {
    expect(oxlintConfig.options).toMatchObject({
      typeAware: true,
      denyWarnings: true,
      reportUnusedDisableDirectives: "warn",
      respectEslintDisableDirectives: false,
    });
  });

  it("lists the plugin of every plugin rule in that rule's override", () => {
    // oxlint silently ignores a typescript/, react/ or jsx-a11y/ rule in an
    // override whose own `plugins` list does not name that plugin.
    for (const override of oxlintConfig.overrides) {
      for (const rule of Object.keys(override.rules ?? {})) {
        const prefix = Object.keys(PLUGIN_PREFIXES).find((p) =>
          rule.startsWith(p),
        );
        if (prefix) {
          expect(
            override.plugins ?? [],
            `${rule} in ${override.files}`,
          ).toContain(PLUGIN_PREFIXES[prefix]);
        }
      }
    }
  });

  it("checks the same event handlers as eslint-plugin-jsx-a11y's defaults", () => {
    // oxlint's defaults are narrower (no drag or image handlers), so the
    // handler lists are spelled out to match what ESLint enforced.
    const requireFromJsxA11y = createRequire(
      createRequire(import.meta.url).resolve(
        "eslint-plugin-jsx-a11y/package.json",
      ),
    );
    const { eventHandlersByType: byType } = requireFromJsxA11y("jsx-ast-utils");
    const expected = {
      "jsx-a11y/no-static-element-interactions": [
        ...byType.focus,
        ...byType.keyboard,
        ...byType.mouse,
      ],
      "jsx-a11y/no-noninteractive-element-interactions": [
        ...byType.focus,
        ...byType.image,
        ...byType.keyboard,
        ...byType.mouse,
      ],
    };
    for (const [rule, handlers] of Object.entries(expected)) {
      const settings = oxlintConfig.overrides
        .map((override) => override.rules?.[rule])
        .filter(Boolean);
      expect(settings, rule).not.toHaveLength(0);
      for (const setting of settings) {
        expect([...setting[1].handlers].sort(), rule).toEqual(
          [...handlers].sort(),
        );
      }
    }
  });
});

describe.each(SAMPLE_PATHS)("lint split for %s", (samplePath) => {
  it("runs every configured rule in exactly one tool", async () => {
    const intended = await enabledEslintRules(withoutSplit, samplePath);
    const eslintRuns = await enabledEslintRules(withSplit, samplePath);
    const oxlintRuns = enabledOxlintRules(samplePath);

    for (const rule of intended.rules) {
      const inEslint = eslintRuns.rules.has(rule);
      const inOxlint = oxlintRuns.has(toOxlintName(rule));
      expect(
        Number(inEslint) + Number(inOxlint),
        `${rule} must run in exactly one tool`,
      ).toBe(1);
    }
    for (const rule of oxlintRuns) {
      const intendedNames = new Set([...intended.rules].map(toOxlintName));
      expect(
        intendedNames.has(rule),
        `oxlint runs ${rule}, which the ESLint config never enabled`,
      ).toBe(true);
    }
  });

  it("leaves ESLint only the rules oxlint cannot run, with type information", async () => {
    const eslintRuns = await enabledEslintRules(withSplit, samplePath);
    for (const rule of eslintRuns.rules) {
      const kept =
        rule.startsWith("lit-ledger/") ||
        rule.startsWith("security/") ||
        ESLINT_ONLY_CORE_RULES.has(rule);
      expect(kept, `${rule} should move to .oxlintrc.json`).toBe(true);
    }
    expect(eslintRuns.parserOptions.project).toBeTruthy();
  });
});
