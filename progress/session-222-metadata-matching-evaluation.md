# Session 222 — Metadata matching evaluation

Main was at `da47976` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45357830515/job/138322542857).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its head `91e57b3` still failed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).
The current manifests use TypeScript 6.0.3, with React and React DOM 19.3.1 on
web and 19.3.0 on mobile.

[Issue #194](https://github.com/Ambiguous-Interactive/lit-ledger/issues/194)
requested a labeled comparison before adjusting automatic confidence thresholds.
The [evaluation report](../docs/metadata-matching-evaluation.md) gives the
reproduction command, denominators, per-script and ISBN strata, and findings.
Two consecutive runs produced identical JSON with Go 1.27.4 and Chromium
159.0.8154.6. The holdout uses 30 synthetic pairs, kept apart from the four
calibration pairs. Review prompted aligning the fixture with adapter outputs,
including explicit ISBN requests in the two equivalent-ISBN probes.

The current picker missed 7/13 same-edition pairs and showed alternatives
for 22/30 cases. The canonical ISBN comparison missed 5/13 and showed
alternatives for 20/30. False edition merges stayed at 2/17. The 0.92 bulk
comparison skipped 23/30 cases versus 12/30 at 0.85. Two eligible wrong
edition targets remained at the higher floor. The comparison leaves the
deployed policy at 0.85.

Three follow-ups track the next changes and validation:
[canonical ISBN grouping #214](https://github.com/Ambiguous-Interactive/lit-ledger/issues/214),
[long combining-sequence parity #213](https://github.com/Ambiguous-Interactive/lit-ledger/issues/213),
and [bulk edition conflicts #215](https://github.com/Ambiguous-Interactive/lit-ledger/issues/215).
