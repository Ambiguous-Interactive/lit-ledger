# Session 216 — Legacy Calibre cover recovery

GitHub reported main at `994a8b1`, matching the checkout.
[CI Success passed on main](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45319896073/job/138197805344).
[The sole open PR](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
would switch root and web tooling from TypeScript 6.0.3 to 7.0.2 and update
the mobile React pins. Web already used React 19.3.1. The dependency guard,
mobile export check and frontend test typecheck failed.
[CI Success failed on that PR revision](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).

[Issue #192](https://github.com/Ambiguous-Interactive/lit-ledger/issues/192)
covers a missing image after a Calibre move when the catalog lacks enough
provenance to recover it during normal sync. Run the focused regression with:

```bash
go test -tags fts5 ./internal/services -run '^TestRecoverLegacyCalibreCover$' -count=1
```

Two registered copies have the same integer ID and the same new relative
cover path. Normal sync reports an identity conflict for the legacy copy and
the authorized route returns 404. Before recovery was implemented, the test
could not restore the cover. The operator command now matches an independently
verified UUID to the registered entry and selects that mapping. The reader
gets the chosen image even though the overlapping copy sorts first. A user
outside the library still gets 404. Repeat scans preserve the selection and
a later curator cover takes precedence. A same-title replacement cannot
inherit the UUID binding.

A separate upgrade fixture created the catalog with the revision before
Calibre asset tracking (`5147f59^`) and moved the cover before applying the
current migrations. The built `lit-ledger recover-calibre-cover` command
rejected the other copy's UUID. The authorized route returned 404 before
recovery, 200 with the verified image afterward, and 200 with the same image
after syncing both sources.

Review found that recovery could report success for a withdrawn selection
and that reactivating a root could expose tracked formats before verification.
The retry test restores the original cover from a withdrawn mapping. The
Calibre repository contract on SQLite and PostgreSQL 19 confirms formats stay
withdrawn after cover recovery and become available only after a normal sync.
A separate stale-write test confirmed that a metadata-only edit could
overwrite a moved cover path. The metadata write now preserves the path and
selected source while applying the requested edit. The browser regression
initially captured the old path in a title-only request. Book editing and
enrichment now omit untouched cover fields, and automatic metadata merges
preserve the stored cover when the merge leaves it unchanged. A LibraryThing
blank-fill regression also confirmed that an incoming URL could take
precedence over a selected local cover. Source merges now preserve the
selection while filling other fields. Two final rechecks found no further
actionable issues before the PR opened.

The PR review found that deleting the selected source let the overlapping
copy serve its cover. The focused test reproduced a 200 with the other
image after deletion. The SQLite and PostgreSQL migrations now clear and
invalidate the selected cover during deletion. The route returns 404
until a curator chooses a new image. Deletion preserves a newer curator
path even if an older server wrote it without clearing the selection.

The recovery instructions use Calibre's documented UUID and cover listing.
[Calibre CLI manual](https://manual.calibre-ebook.com/generated/en/calibredb.html#list)
[ADR 0007](../docs/adr/0007-legacy-calibre-cover-selection.md) records the
offline boundary and the selected-source decision.
