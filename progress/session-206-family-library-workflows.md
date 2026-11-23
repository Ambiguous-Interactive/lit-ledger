# Session 206 — Family library workflow backlog

The [comparison tracker](https://github.com/Ambiguous-Interactive/lit-ledger/issues/183)
records the Grimmory references, Lit-Ledger evidence, delivery order, and open
questions about metadata portability, personal shelves, and household visibility.

Before the roadmap edit, a reader looking for the next curation milestone
could find Calibre re-sync idempotency in Phase 8. The roadmap gave no
acceptance condition for a changed source title on an existing mapping.
The curation section now links that case to the observed two-book result
(zero updates and two skips), and links ambiguous ISBN-less matching to its
two-candidate reproduction. Phases 4 and 7–9 link the invite, intake, and
KOReader journeys to their delivery issues.

Verified all six issue destinations and checked the revised roadmap with
`make lint-plan-leanness test-plan-leanness lint-plan-checkboxes lint-plan-aws-lowcost`,
Prettier, and `git diff --check`.
