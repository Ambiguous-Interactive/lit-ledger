# Session 265 · Calibre legacy file provenance

[Issue #276](https://github.com/Ambiguous-Interactive/lit-ledger/issues/276)
described a replacement EPUB attaching to the old catalog book after a
completed sync reused the numeric ID and title of a UUID-less Calibre row.

## Reproduction and verification

```bash
go test -tags fts5 ./internal/services \
  -run '^TestCalibreCompletedLegacyFileMatchingServiceDBContract$' -count=1
go test -tags fts5 ./internal/db ./internal/services \
  -run 'Calibre.*(RepositoryContract|CompletedLegacyFileMatching|ISBN|RetainsVerified)' -count=1
```

Before the change, the focused test reported that the peer and original
catalog IDs were both 1 on SQLite and PostgreSQL. After the change, the peer
received a separate book and a download in its own root. The original mapping
still resolved to the original book, and version history retained both byte
observations. An unchanged UUID-less source still grouped with the peer.
Changing a file and path on a source with the same UUID retained the source
mapping and both verified download locations.

On same-root re-registration, a retry restored its catalog mapping and
verified moved EPUB and PDF downloads. A changed PDF stayed out of the
recovered assets while the unchanged EPUB remained available. A pending-only
retry recovered its download after a simulated interruption between the
catalog reservation and the asset writes. Reused bytes alone also failed to
authorize an ISBN fill on both databases. An older catalog path that moved
while its digital-file row retained the old path remains usable with the
original digest check. If older file rows share a format, the recovered
location is pinned to its registration. Normal retries still leave one
digital-file record per format. The final repository contract verifies a
failed asset write rolls back both the mapping and the ISBN.

The repository contract covers older unmarked observations, explicit
matching hashes, two distinct catalog candidates, failed runs, and pending
work-key publication. A pre-existing unscoped file corroborates the original
digest when its source mapping is unique. An unmarked replacement remains
in history and cannot promote a pending work key. Scoped legacy evidence is
eligible only when the corroborating asset belongs to the latest run and
that run completed. Migration 058 for SQLite and 062 for PostgreSQL already
apply the same availability rule when backfilling format hashes.
Use a disposable `LIT_LEDGER_TEST_POSTGRES_DSN` to exercise both dialects.
The combined Go profiles cover 166 of 196 statements in blocks that overlap
changed production lines.

## Repository state at start

Main was at `1a82bd5b78f398de68c91b6aa2796d55f096d821` after PR #277.
The GitHub connector confirmed its [CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46237806362/job/141268913312).
GitHub's patch and blob IDs verified the isolated local snapshot. The SSH
transport reported a host key verification failure.

The current native TypeScript compiler alias already selects 7.0.2 in web and
mobile. The standalone compiler stays on 6.0.3 in all three manifests.
The web-only update changes its manifest without a lockfile update. The
root update also proposes React and React DOM 19.3.1 for mobile, which is
pinned at 19.3.0. Both proposals failed the required gate.
[Root dependency CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500) ·
[Web dependency CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206/job/138926110876)

Previously coalesced records still need a librarian to choose which catalog
record retains its edits and reading history.
[Catalog repair issue #260](https://github.com/Ambiguous-Interactive/lit-ledger/issues/260)

Older UUID-scoped representative digests can temporarily lose corroboration
during the first newer sync. Capturing eligible evidence before that window
requires a targeted upgrade path. [Upgrade follow-up #278](https://github.com/Ambiguous-Interactive/lit-ledger/issues/278)
