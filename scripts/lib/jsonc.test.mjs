import assert from "node:assert/strict";
import test from "node:test";

import {
  parseJsonc,
  removeTrailingJsonCommas,
  stripJsoncComments,
} from "./jsonc.mjs";

test("parseJsonc strips block comments without leaving the closing slash", () => {
  const parsed = parseJsonc(`{
    "features": {
      /* comment before feature */
      "ghcr.io/devcontainers/features/node:2": { "version": "22" }
    },
    "mounts": [
      /* comment before mount */
      "source=node,target=/workspace/node_modules,type=volume"
    ]
  }`);

  assert.equal(
    parsed.features["ghcr.io/devcontainers/features/node:2"].version,
    "22",
  );
  assert.equal(parsed.mounts.length, 1);
});

test("parseJsonc ignores comment markers inside strings", () => {
  const parsed = parseJsonc(`{
    "url": "https://example.test/a/*not-comment*/b",
    "pattern": "literal // not a comment",
    "escaped": "quote: \\" // still string"
  }`);

  assert.equal(parsed.url, "https://example.test/a/*not-comment*/b");
  assert.equal(parsed.pattern, "literal // not a comment");
  assert.equal(parsed.escaped, 'quote: " // still string');
});

test("removeTrailingJsonCommas does not corrupt comma-like string content", () => {
  assert.equal(
    removeTrailingJsonCommas(`{ "text": "literal, }", "items": [1, 2,] }`),
    `{ "text": "literal, }", "items": [1, 2] }`,
  );
});

test("stripJsoncComments preserves line breaks for useful JSON diagnostics", () => {
  const stripped = stripJsoncComments(
    '{\n  /* one\n     two */\n  "ok": true\n}',
  );

  assert.deepEqual(stripped.split("\n"), [
    "{",
    "        ",
    "           ",
    '  "ok": true',
    "}",
  ]);
  assert.equal(stripped.includes("/*"), false);
  assert.equal(stripped.includes("*/"), false);
});

test("parseJsonc rejects unterminated block comments", () => {
  assert.throws(
    () => parseJsonc('{ "ok": true } /* missing close'),
    /Unterminated block comment/,
  );
});
