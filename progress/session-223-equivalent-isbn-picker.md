# Session 223 — Equivalent ISBN grouping in the picker

Main was at `b644c03` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45362442895/job/138338382164).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its head `91e57b3` still failed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).
The current manifests use TypeScript 6.0.3, with React and React DOM 19.3.1 on
web and 19.3.0 on mobile.

[Issue #214](https://github.com/Ambiguous-Interactive/lit-ledger/issues/214)
reported that records with equivalent ISBN-10 and ISBN-13 identifiers
appeared as competing editions. Run the regression with

```bash
npm test --workspace web -- src/lib/__tests__/candidates.test.ts src/components/__tests__/EnrichmentPanel.candidate-picker.test.tsx -t 'equivalent ISBN'
go test ./internal/metadata -run '^TestDedupKey_MirrorsFrontend$' -count=1
```

Before the change, the shared fixture produced distinct keys and the
enrichment picker displayed two cards for Google Books and Open Library.
Afterward, Go and TypeScript use the valid 978 ISBN-13 as the key for an
equivalent ISBN-10. The single card displays both provider names. The
shared fixture also checks an X check digit and distinguishes 979 ISBNs,
invalid checksums, contradictory ISBNs, and Open Library work summaries.

Clicking the shared card exposed a field picker regression. Choosing Open
Library still displayed Google Books’ `2015` publication year. The picker
now uses each provider’s highest-ranked record in the selected group, so
choosing Open Library displays its `2015-10-04` publication date.

Run `node scripts/evaluate-metadata-matching.mjs` for the
[holdout evaluation](../docs/metadata-matching-evaluation.md). The same 30
holdout cases changed from 7/13 to 5/13 missed picker edition matches and
from 22/30 to 20/30 alternative displays. False edition merges stayed
at 2/17. Only `isbn-equivalent-formats` and `cyrillic-duplicate` changed
picker decisions, and bulk decisions matched the baseline for every case.

The final picker implementation reproduced the same holdout output.
The metadata package coverage stayed at 78.6%, and the three Go functions
changed for ISBN grouping each had 100% statement coverage. The web suite
passed 1,537 tests, and Chromium passed 32 tests with the weekly persistence
case skipped on the regular cadence.

Two independent rechecks found no remaining actionable issues after the
provider field fix and the enrichment guidance update.
