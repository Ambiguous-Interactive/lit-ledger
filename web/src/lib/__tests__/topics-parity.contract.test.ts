/**
 * Contract test: the TypeScript `KNOWN_TOPICS` constant must enumerate the
 * exact same strings as the Go `Topic*` constants in
 * `internal/services/eventbus/topics.go`.
 *
 * If the Go side adds a topic without a corresponding TS update, clients
 * silently miss every event for that topic. If the TS side adds a phantom
 * topic, components subscribe to a stream the server never produces and end
 * up wondering why their queries don't refresh. Either failure mode is
 * sneaky in production — much better to fail at CI time.
 *
 * The test reads `topics.go` from disk and grep-extracts the string literals
 * from `Topic<Name> = "..."` declarations rather than depending on a
 * generated artefact. There is no build step between Go and TS for this
 * file, so a snapshot would just hide drift.
 */
import * as fs from "node:fs";
import * as path from "node:path";

import { describe, expect, it } from "vitest";

import { KNOWN_TOPICS } from "@/lib/realtime";

const GO_TOPICS_PATH = path.resolve(
  import.meta.dirname,
  "../../../../internal/services/eventbus/topics.go",
);

/** Extract every `Topic<Name> = "<value>"` literal from the Go source. */
function extractGoTopics(source: string): string[] {
  // The Go declarations look like:
  //   TopicBooks = "books"
  // or
  //   TopicCalibreLibraries = "calibre_libraries"
  // We capture the string literal regardless of indentation or whether the
  // declaration sits inside a `const ( ... )` block.
  const pattern = /\bTopic[A-Z]\w*\s*=\s*"([^"]+)"/g;
  const out: string[] = [];
  for (const match of source.matchAll(pattern)) {
    out.push(match[1]);
  }
  return out;
}

function sortedDiff(
  a: string[],
  b: string[],
): { onlyA: string[]; onlyB: string[] } {
  const setA = new Set(a);
  const setB = new Set(b);
  return {
    onlyA: [...setA].filter((x) => !setB.has(x)).sort(),
    onlyB: [...setB].filter((x) => !setA.has(x)).sort(),
  };
}

describe("topics parity (Go ↔ TypeScript)", () => {
  it("KNOWN_TOPICS matches the canonical Go topic constants", () => {
    const goSource = fs.readFileSync(GO_TOPICS_PATH, "utf8");
    const goTopics = extractGoTopics(goSource);
    expect(goTopics.length).toBeGreaterThan(0);

    const goSet = [...new Set(goTopics)].sort();
    const tsSet = [...KNOWN_TOPICS].sort();

    const { onlyA: onlyGo, onlyB: onlyTs } = sortedDiff(goSet, tsSet);

    if (onlyGo.length > 0 || onlyTs.length > 0) {
      // Build a rich failure message before invoking expect so the diff is
      // visible in the test output.
      const lines = [
        `Go topics:        ${JSON.stringify(goSet)}`,
        `KNOWN_TOPICS:     ${JSON.stringify(tsSet)}`,
        `Only in Go:       ${JSON.stringify(onlyGo)}`,
        `Only in TS:       ${JSON.stringify(onlyTs)}`,
        `Fix: update web/src/lib/realtime.ts (RealtimeTopic + KNOWN_TOPICS)`,
        `     and/or internal/services/eventbus/topics.go to match.`,
      ].join("\n");
      throw new Error(`KNOWN_TOPICS drift detected\n${lines}`);
    }

    expect(tsSet).toEqual(goSet);
  });
});
