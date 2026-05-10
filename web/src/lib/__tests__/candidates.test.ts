import { describe, expect, it } from "vitest";

import {
  dedupKeyForCandidate,
  normalizeTitleAuthorKey,
} from "@/lib/candidates";
import type { Candidate } from "@/lib/types";

// dedupKeyForCandidate parity with backend: every input/output pair below
// MUST match the corresponding case in
// `internal/metadata/merge_best_test.go::TestDedupKey_MirrorsFrontend`.
// A regression on either side surfaces here as a literal-string mismatch.
describe("dedupKeyForCandidate parity with backend", () => {
  const cases: Array<{ name: string; cand: Candidate; expected: string }> = [
    {
      name: "isbn13 wins precision",
      cand: {
        confidence: 1,
        metadata: {
          title: "Foo",
          isbn13: "9781234567897",
          isbn10: "1234567890",
        },
      },
      expected: "isbn13:9781234567897",
    },
    {
      name: "isbn10 fallback",
      cand: {
        confidence: 1,
        metadata: { title: "Foo", isbn10: "1234567890" },
      },
      expected: "isbn10:1234567890",
    },
    {
      name: "title-author fallback",
      cand: {
        confidence: 1,
        metadata: { title: "The Hobbit", authors: ["J.R.R. Tolkien"] },
      },
      expected: "tk:the hobbit|j r r tolkien",
    },
    {
      name: "diacritics normalize",
      cand: {
        confidence: 1,
        metadata: { title: "Café", authors: ["Jürgen"] },
      },
      expected: "tk:cafe|jurgen",
    },
    {
      name: "no author",
      cand: { confidence: 1, metadata: { title: "Solo" } },
      expected: "tk:solo|",
    },
    {
      name: "empty",
      cand: { confidence: 1, metadata: {} },
      expected: "tk:|",
    },
    // Non-ASCII parity rows. The JS regex `/[^a-z0-9]+/g` strips every
    // non-ASCII letter, so Cyrillic / CJK / Greek titles collapse to
    // the empty string after normalization. The Go dedup-key
    // normalizer in `internal/metadata/merge_best.go` mirrors that
    // exact behaviour. The expected strings below are duplicated
    // VERBATIM in
    // `internal/metadata/merge_best_test.go::TestDedupKey_MirrorsFrontend`
    // — drift surfaces as a literal-string mismatch in either suite.
    {
      name: "ascii-only baseline",
      cand: {
        confidence: 1,
        metadata: { title: "Foo Bar", authors: ["Baz"] },
      },
      expected: "tk:foo bar|baz",
    },
    {
      name: "cyrillic drops to empty",
      cand: {
        confidence: 1,
        metadata: { title: "Привет", authors: ["Лев"] },
      },
      expected: "tk:|",
    },
    {
      name: "cjk drops to empty",
      cand: {
        confidence: 1,
        metadata: { title: "日本の本", authors: ["村上"] },
      },
      expected: "tk:|",
    },
    {
      name: "greek drops to empty",
      cand: {
        confidence: 1,
        metadata: { title: "αβγ", authors: ["Πλάτων"] },
      },
      expected: "tk:|",
    },
    {
      name: "emoji collapses to space, ascii survives",
      cand: {
        confidence: 1,
        metadata: { title: "Hello 🚀", authors: ["Bob"] },
      },
      expected: "tk:hello|bob",
    },
    {
      name: "mixed ascii + cjk keeps ascii",
      cand: {
        confidence: 1,
        metadata: { title: "Foo 日本", authors: ["Tom"] },
      },
      expected: "tk:foo|tom",
    },
  ];

  for (const tc of cases) {
    it(tc.name, () => {
      expect(dedupKeyForCandidate(tc.cand)).toBe(tc.expected);
    });
  }
});

describe("normalizeTitleAuthorKey", () => {
  it("collapses punctuation runs to a single space", () => {
    expect(normalizeTitleAuthorKey("Hello, world!", "")).toBe("hello world|");
  });
});
