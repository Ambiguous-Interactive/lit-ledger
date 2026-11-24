# Session 224 — Unicode metadata key parity

Main was at `97765b6` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45368849447/job/138360310617).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its head `91e57b3` still failed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).
The manifests use TypeScript 6.0.3, React and React DOM 19.3.1 on web, and
19.3.0 on mobile.

[Issue #213](https://github.com/Ambiguous-Interactive/lit-ledger/issues/213)
reported different Go and Chromium keys for long combining sequences. Run
the shared fixture and the offline matching evaluation from the repo root.

```bash
go test -tags fts5 ./internal/metadata -run '^TestDedupKey_' -count=1
npm test --workspace web -- src/lib/__tests__/candidates.test.ts
node scripts/evaluate-metadata-matching.mjs > /tmp/metadata-matching-evaluation.json
```

Before the change the holdout had two exact-key mismatches on 30 pairs.
The new fixture also reproduced unequal Go keys when the same dot-below
mark appeared on opposite sides of a stream-safe boundary. After the change
Go and Chromium agreed on all 30 pairs, including the two existing long
cases. No holdout picker or bulk decision changed. The shared fixture
groups equivalent long sequences and separates a sequence with a different
mark.

Unicode's stream-safe process inserts a combining grapheme joiner to bound
normalization buffers. Reordering cannot cross that joiner during stream-safe
normalization. Candidate identity treats the joiner as transparent, so Go
restores canonical ordering across inserted boundaries and both runtimes
emit decomposed keys. This preserves distinct marks and avoids adding
Unicode tables to the web bundle.
[Unicode normalization standard](https://www.unicode.org/reports/tr15/#Stream_Safe_Text_Format) ·
[Go normalization API](https://pkg.go.dev/golang.org/x/text@v0.44.0/unicode/norm)

Identity fields have a 4,096 code-point budget after decomposition. A
candidate over that budget stays individually selectable. A validated ISBN
still identifies the candidate regardless of its descriptive text budget.

The metadata package rose from 78.6% to 79.6% statement coverage. The web
suite passed 1,541 tests, and Chromium passed 32 tests with the weekly
persistence case skipped on the regular cadence. Two independent
rechecks found no actionable issues.
