import { describe, expect, it } from "vitest";

import { collectCandidateGroups, dedupKeyForCandidate } from "@/lib/candidates";
import { deriveEffectiveResult } from "@/lib/enrichment";
import cases from "../../../../testdata/metadata-candidate-identity.json";

describe("dedupKeyForCandidate parity with backend", () => {
  it.each(cases)("$name", ({ left, right, keys, groups }) => {
    const candidates = [left, right].map((metadata) => ({
      metadata,
      confidence: 0.95,
    }));
    expect(
      collectCandidateGroups({
        merged: {},
        sources: [{ source: "google", candidates }],
      }),
    ).toHaveLength(groups);
    expect(candidates.map(dedupKeyForCandidate)).toEqual(keys);
  });

  it("bounds identity text before and after decomposition", () => {
    const prefix = "\u{10428}".repeat(4094);
    const authors = ["Luna West"];
    const candidates = [
      { title: prefix + "é", authors },
      { title: prefix + "ế", authors },
      { title: prefix + "e\u0302\u0301", authors },
      { title: "Atlas", authors, publishers: [prefix + "ế"] },
      { title: prefix + "ế", authors, isbn13: "9780441172719" },
    ].map((metadata) => ({ metadata, confidence: 0.95 }));

    expect(candidates.map(dedupKeyForCandidate)).toEqual([
      `tk:${prefix}e\u0301|luna west`,
      "",
      "",
      "",
      "isbn13:9780441172719",
    ]);
    expect(
      collectCandidateGroups({
        merged: {},
        sources: [{ source: "google", candidates }],
      }),
    ).toHaveLength(5);
  });
});

describe("candidate group ordering", () => {
  it("uses lexical source order and then provider candidate order for ties", () => {
    const alphaFirst = {
      confidence: 0.9,
      metadata: { title: "Dune!", isbn13: "9780441172719" },
    };
    const alphaSecond = { confidence: 0.9, metadata: { title: "Second" } };
    const zuluFirst = {
      confidence: 0.9,
      metadata: { title: "Dune", isbn13: "9780441172719" },
    };
    const result = {
      merged: alphaFirst.metadata,
      sources: [
        { source: "zulu", candidates: [zuluFirst] },
        { source: "alpha", candidates: [alphaFirst, alphaSecond] },
      ],
    };
    const groups = collectCandidateGroups(result);
    expect(groups.map(({ candidate }) => candidate)).toEqual([
      alphaFirst,
      alphaSecond,
    ]);
    expect(deriveEffectiveResult(result, groups[0].dedupKey)?.merged).toEqual(
      alphaFirst.metadata,
    );
  });

  it("shows the verified ISBN hit before an unverified keyword hit", () => {
    const keyword = { confidence: 1, metadata: { title: "Other edition" } };
    const exact = {
      confidence: 1,
      reason: "isbn",
      metadata: { title: "Dune", isbn13: "9780441172719" },
    };
    const groups = collectCandidateGroups({
      merged: exact.metadata,
      sources: [
        { source: "loc", candidates: [keyword] },
        { source: "openlibrary", candidates: [exact] },
      ],
    });
    expect(groups.map(({ candidate }) => candidate)).toEqual([exact, keyword]);
  });
});
