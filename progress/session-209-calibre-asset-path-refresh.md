# Session 209 — Calibre asset path refresh

The [Calibre asset issue](https://github.com/Ambiguous-Interactive/lit-ledger/issues/190)
was the first open library workflow that broke an existing cover and download.
Local main matched GitHub. The dependency refresh passed
[CI Success on its PR](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45128178687/job/137539094066).
The corresponding main commit had a successful
[nightly run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45138625722).
GitHub did not record a push CI run on that commit. The preceding
[main push run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45122931527)
also succeeded. There were no open PRs to resume.

## Before and after

Run `go test ./internal/services -run '^TestCalibreSyncRefreshesMovedAssets$' -count=1`.
Import two books, move the directory for one book, rename its EPUB and run
sync again with the same source UUID. Before the fix, the file record still
pointed to `Original (1)/Original.epub`. After the fix, it points to
`Moved (1)/Renamed.epub` with the original digest, file ID, edition ID and
catalog book ID. The authorized reader opens the cover and downloads the EPUB.
The reader's status and the curator's title persist, and a user outside the
library receives 404s. The unchanged scan reports zero updates.

The fixture also checks that an interrupted write rolls back the source title,
cover and format together. A retry publishes the moved media. A replacement
source with a reused integer ID cannot update the saved asset. The separately
verified copy still serves its own cover and bytes. When a source moves to a
new root and its format is missing, the resolver refuses the stale path even
when a different file exists there. For an attributable legacy copy, the
download route checks the saved digest against the opened file. Repointing
that copy to unrelated bytes now yields a 404. SQLite and PostgreSQL 19 repository
contracts cover source withdrawal, overlapping format lists, stable records
and verified legacy adoption. PostgreSQL 19 migration-up passed.

Calibre stores covers alongside book formats, while its database supplies the
book path and format filename. Source matching uses the saved book UUID.
Legacy mappings without a UUID require bytes previously recorded for that
mapping. The [Calibre storage FAQ](https://manual.calibre-ebook.com/faq.html#where-are-the-book-files-stored)
and [Calibre database source](https://github.com/kovidgoyal/calibre/blob/master/src/calibre/db/cache.py)
informed the separation between book identity and file location.
[Issue 192](https://github.com/Ambiguous-Interactive/lit-ledger/issues/192)
tracks recovery of older cover-only mappings with insufficient provenance.
