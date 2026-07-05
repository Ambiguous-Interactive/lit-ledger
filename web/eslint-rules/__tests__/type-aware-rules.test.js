// @vitest-environment node

/**
 * @fileoverview Project-backed coverage for type-aware custom rule paths.
 */

import path from "node:path";
import { fileURLToPath } from "node:url";
import { ESLint } from "eslint";
import { expect, test } from "vitest";
import tseslint from "typescript-eslint";
import litLedgerPlugin from "../index.js";

const fixtureDir = path.join(
  path.dirname(fileURLToPath(import.meta.url)),
  "fixtures/type-aware",
);

const typeAwareLintTimeoutMs = 45_000;

const eslint = new ESLint({
  cwd: fixtureDir,
  overrideConfigFile: true,
  overrideConfig: [
    {
      files: ["**/*.{ts,tsx}"],
      plugins: {
        "lit-ledger": litLedgerPlugin,
      },
      languageOptions: {
        ecmaVersion: 2023,
        sourceType: "module",
        parser: tseslint.parser,
        parserOptions: {
          ecmaFeatures: { jsx: true },
          project: "./tsconfig.json",
          tsconfigRootDir: fixtureDir,
        },
      },
      rules: {
        "lit-ledger/no-raw-tab-roles": "error",
        "lit-ledger/no-reactnode-in-paragraph": "error",
        "lit-ledger/no-reactnode-truthiness": "error",
      },
    },
  ],
});

function summarizeMessages(result) {
  return result.messages.map((message) => ({
    ruleId: message.ruleId,
    messageId: message.messageId,
    line: message.line,
  }));
}

const typeAwareRuleCases = [
  {
    name: "no-raw-tab-roles rejects imported literal tab role constants",
    fixture: "imported-tab-role.tsx",
    messages: [
      {
        ruleId: "lit-ledger/no-raw-tab-roles",
        messageId: "rawTabRole",
        line: 5,
      },
    ],
  },
  {
    name: "no-reactnode-in-paragraph rejects named interface ReactNode props",
    fixture: "named-react-node.tsx",
    messages: [
      {
        ruleId: "lit-ledger/no-reactnode-in-paragraph",
        messageId: "reactNodeInParagraph",
        line: 8,
      },
    ],
  },
  {
    name: "no-reactnode-in-paragraph rejects imported ReactNode aliases",
    fixture: "imported-react-node-alias.tsx",
    messages: [
      {
        ruleId: "lit-ledger/no-reactnode-in-paragraph",
        messageId: "reactNodeInParagraph",
        line: 10,
      },
    ],
  },
  {
    name: "no-reactnode-in-paragraph rejects forwardRef-style destructuring",
    fixture: "forward-ref-react-node.tsx",
    messages: [
      {
        ruleId: "lit-ledger/no-reactnode-in-paragraph",
        messageId: "reactNodeInParagraph",
        line: 11,
      },
    ],
  },
  {
    name: "no-reactnode-truthiness rejects ReactNode member expressions",
    fixture: "react-node-member-truthiness.tsx",
    messages: [
      {
        ruleId: "lit-ledger/no-reactnode-truthiness",
        messageId: "reactNodeTruthiness",
        line: 8,
      },
    ],
  },
  {
    name: "no-reactnode-truthiness rejects nullish-only ReactNode wrapper guards",
    fixture: "react-node-nullish-wrapper.tsx",
    messages: [
      {
        ruleId: "lit-ledger/no-reactnode-truthiness",
        messageId: "reactNodeNullishWrapper",
        line: 10,
      },
    ],
  },
  {
    name: "no-reactnode-truthiness rejects shadowed renderable-slot normalizers",
    fixture: "react-node-normalizer-shadow.tsx",
    messages: [
      {
        ruleId: "lit-ledger/no-reactnode-truthiness",
        messageId: "reactNodeNullishWrapper",
        line: 9,
      },
    ],
  },
];

test(
  "type-aware custom rules reject project-backed fixtures",
  async () => {
    const results = await eslint.lintFiles(
      typeAwareRuleCases.map(({ fixture }) => fixture),
    );
    const messagesByFixture = new Map(
      results.map((result) => [
        path.basename(result.filePath),
        summarizeMessages(result),
      ]),
    );

    for (const { name, fixture, messages } of typeAwareRuleCases) {
      expect(messagesByFixture.get(fixture), name).toEqual(messages);
    }
  },
  typeAwareLintTimeoutMs,
);
