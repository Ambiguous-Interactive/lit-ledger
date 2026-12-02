import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { createRequire, stripTypeScriptTypes } from "node:module";
import { fileURLToPath } from "node:url";

// npm can install Playwright under web/node_modules instead of hoisting it.
const requireFromWeb = createRequire(
  new URL("../web/package.json", import.meta.url),
);
const { chromium } = requireFromWeb("@playwright/test");

const root = fileURLToPath(new URL("../", import.meta.url));
const fixture = JSON.parse(
  readFileSync(
    new URL("../testdata/metadata-matching-evaluation.json", import.meta.url),
    "utf8",
  ),
);
const proposedBulkFloor = 0.92;
const marker = "matching-evaluation: ";
const events = execFileSync(
  "go",
  [
    "test",
    "-json",
    "./internal/metadata",
    "-run",
    "^TestMetadataMatchingEvaluation$",
    "-count=1",
  ],
  { cwd: root, encoding: "utf8", maxBuffer: 2 ** 20 },
);
const output = events
  .trim()
  .split("\n")
  .map(JSON.parse)
  .map((event) => event.Output ?? "")
  .join("");
const observationLine = output
  .split("\n")
  .find((line) => line.includes(marker));
if (!observationLine)
  throw new Error("Go evaluation did not emit observations");
const server = JSON.parse(
  observationLine.slice(observationLine.indexOf(marker) + marker.length),
);

const pickerSource = readFileSync(
  new URL("../web/src/lib/candidates.ts", import.meta.url),
  "utf8",
);
const pickerModule = stripTypeScriptTypes(pickerSource);

const browser = await chromium.launch();
let evaluated;
let chromiumVersion;
try {
  chromiumVersion = browser.version();
  const page = await browser.newPage();
  evaluated = await page.evaluate(
    async ({ moduleText, observations }) => {
      const url = URL.createObjectURL(
        new Blob([moduleText], { type: "text/javascript" }),
      );
      const picker = await import(url);
      URL.revokeObjectURL(url);

      function withCanonicalISBN(candidate) {
        const key = picker.dedupKeyForCandidate(candidate);
        if (!key.startsWith("isbn10:")) return candidate;
        const body = "978" + key.slice("isbn10:".length, -1);
        const sum = [...body].reduce(
          (total, digit, index) => total + Number(digit) * (index % 2 ? 3 : 1),
          0,
        );
        const isbn13 = body + String((10 - (sum % 10)) % 10);
        return { ...candidate, metadata: { ...candidate.metadata, isbn13 } };
      }

      function observePicker(result) {
        const groups = picker.collectCandidateGroups(result);
        return {
          combined: groups.length === 1,
          // CandidatePicker shows the alternatives only when there is another group.
          review: groups.length > 1 && picker.shouldAutoExpand(result),
        };
      }

      return {
        pickerFloor: picker.CANDIDATE_CONFIDENCE_THRESHOLD,
        records: observations.map(({ id, result, keys }) => {
          const browserKeys = result.sources.map(({ candidates }) =>
            picker.dedupKeyForCandidate(candidates[0]),
          );
          const canonicalResult = {
            ...result,
            sources: result.sources.map((source) => ({
              ...source,
              candidates: source.candidates.map(withCanonicalISBN),
            })),
          };
          return {
            id,
            serverKeys: keys,
            browserKeys,
            currentPicker: observePicker(result),
            canonicalPicker: observePicker(canonicalResult),
          };
        }),
      };
    },
    { moduleText: pickerModule, observations: server.observations },
  );
} finally {
  await browser.close();
}

function bulkDecision(observation, floor) {
  const { result, isbnReview, bulkCombined, bulkEditionFill } = observation;
  const review = isbnReview || (result.topConfidence ?? 0) < floor;
  return {
    review,
    workMatch: !review && bulkCombined,
    editionMatch: !review && bulkEditionFill,
    winner: review ? null : (result.contributingSources?.[0] ?? null),
  };
}

function pickerDecision({ combined, review }) {
  return { review, workMatch: combined, editionMatch: combined };
}

function labelObservations(cases) {
  return cases.map(({ id, script, sameWork, sameEdition, records }) => {
    const serverRecord = server.observations.find((entry) => entry.id === id);
    const browserRecord = evaluated.records.find((entry) => entry.id === id);
    if (!serverRecord || !browserRecord)
      throw new Error(`Missing observation for ${id}`);
    const isbnClaims = records.filter(
      ({ metadata }) => metadata.isbn10 || metadata.isbn13,
    ).length;
    return {
      id,
      script,
      isbnClaims,
      sameWork,
      sameEdition,
      target: records[0].source,
      confidence: serverRecord.result.topConfidence ?? 0,
      isbnReview: serverRecord.isbnReview,
      serverKeys: browserRecord.serverKeys,
      browserKeys: browserRecord.browserKeys,
      policies: {
        currentPicker: pickerDecision(browserRecord.currentPicker),
        canonicalPicker: pickerDecision(browserRecord.canonicalPicker),
        currentBulk: bulkDecision(serverRecord, server.bulkFloor),
        conservativeBulk: bulkDecision(serverRecord, proposedBulkFloor),
      },
    };
  });
}

function summarize(items) {
  const count = (predicate) => items.filter(predicate).length;
  const total = items.length;
  const differentWork = count((item) => !item.sameWork);
  const differentEdition = count((item) => !item.sameEdition);
  const policies = [
    "currentPicker",
    "canonicalPicker",
    "currentBulk",
    "conservativeBulk",
  ];
  return Object.fromEntries(
    policies.map((policy) => {
      const decision = (item) => item.policies[policy];
      const wrongWinner = (item) =>
        decision(item).winner && decision(item).winner !== item.target;
      const summary = {
        falseWorkMerges: [
          count((item) => !item.sameWork && decision(item).workMatch),
          differentWork,
        ],
        missedWorkMatches: [
          count((item) => item.sameWork && !decision(item).workMatch),
          total - differentWork,
        ],
        falseEditionMerges: [
          count((item) => !item.sameEdition && decision(item).editionMatch),
          differentEdition,
        ],
        missedEditionMatches: [
          count((item) => item.sameEdition && !decision(item).editionMatch),
          total - differentEdition,
        ],
        review: [count((item) => decision(item).review), total],
      };
      if (policy.endsWith("Bulk")) {
        const applied = total - summary.review[0];
        summary.wrongWorkEligible = [
          count(
            (item) =>
              !item.sameWork && (wrongWinner(item) || decision(item).workMatch),
          ),
          applied,
        ];
        summary.wrongEditionEligible = [
          count(
            (item) =>
              !item.sameEdition &&
              (wrongWinner(item) || decision(item).editionMatch),
          ),
          applied,
        ];
      }
      return [policy, summary];
    }),
  );
}

function groupSummaries(items, key) {
  const groups = Map.groupBy(items, (item) => item[key]);
  return Object.fromEntries(
    [...groups].map(([group, cases]) => [group, summarize(cases)]),
  );
}

const holdout = labelObservations(fixture.holdout);
const result = {
  runtime: {
    go: server.go,
    unicode: server.unicode,
    normalization: server.normalization,
    chromium: chromiumVersion,
  },
  floors: {
    picker: evaluated.pickerFloor,
    bulk: server.bulkFloor,
    proposedBulk: proposedBulkFloor,
  },
  calibration: summarize(labelObservations(fixture.calibration)),
  holdout: {
    overall: summarize(holdout),
    byScript: groupSummaries(holdout, "script"),
    byISBNClaims: groupSummaries(holdout, "isbnClaims"),
    cases: holdout,
  },
};
console.log(JSON.stringify(result, null, 2));
