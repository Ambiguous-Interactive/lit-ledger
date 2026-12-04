# Session 330 · Generate fallback covers for published EPUBs

Main at `e62f2e84b9239b5b6e0bd37dd7cc4631e62b3700` passed all 35 CI jobs.
The GitHub connector found no open dependency PRs.
[Starting CI gate](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47396384869/job/145266180809)

The EPUB cover worker generates a JPEG after confirming a clean, published
copy has no usable embedded cover. OPDS uses the existing protected image
link once generation completes. The JPEG is a separate local storage object,
and its catalog record records which bytes are ready to serve. An older server
can remove the parent copy without losing the upgraded worker's cleanup
record. [OPDS Catalog 1.2](https://specs.opds.io/opds-1.2.html)

## Before and after

Run `CGO_ENABLED=0 go test -tags fts5 ./internal/api -run
'^TestOPDSCoverFollowsPublishedCopyAccess$' -count=1`. With the assertion
in place, the baseline returned 404 after the worker started. The candidate
served JPEGs for the absent and damaged embedded covers and kept both
EPUB downloads byte-for-byte intact. An unrelated library received 404.
Truncated and missing generated files were requeued and recreated. Detaching
the source hid its cover immediately and the worker removed the derived
object. The existing embedded image cases also passed.

The startup test checks that an upgraded server generates covers for older
catalog entries. It leaves missing or same-size modified source EPUBs pending
until their original bytes are restored.

`TestPostgresMigrationUpWithDSN` and `TestOPDSRepositoryContract` passed
using local PostgreSQL 15, and the same repository contract passed on
SQLite. The PostgreSQL contract checks reservation, completion, an outdated
digest, and a cleanup record surviving deletion by an older service.
Cross-package coverage of the new repository, renderer, and storage files
was 83.9% across the focused suites.

The visual evidence renders the actual responses in the same local OPDS
preview harness at 620 × 440. It uses the same book and preview layout
before and after. The baseline returned 404, and the candidate returned 200
with generated art. Titles the bundled font cannot draw remain present in
the OPDS metadata, with titleless artwork for those books.

A clean strict npm refresh found no new package versions to include.
