# Session 276 · Covers for previously published EPUBs

The GitHub connector confirmed that [CI Success passed on main at `afcbdc0`](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46374427623/job/141700836986). The SSH remote could not verify its host, so the connector's signed commit payload was used to materialize the exact main commit and confirm the local tree. The two open dependency updates had failing required gates. [#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203) failed the mobile unused-exports check, and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236) failed the workspace install. Both proposals change the TypeScript package used by legacy tooling and lint even though web and mobile already build with the native TypeScript 7 alias. The mobile React update in #203 would change mobile's explicit React pin, and #236 changes the web manifest without touching the lockfile.

## Reader outcome

In [#292](https://github.com/Ambiguous-Interactive/lit-ledger/issues/292), a reader opening KOReader's OPDS catalog after an upgrade can now view a supported embedded cover for an EPUB they published earlier. Startup repair uses the same bounded EPUB parser as publication. EPUB 3 declares its primary cover through the package manifest's `cover-image` property, so both paths use the existing manifest lookup and raster limits. [EPUB 3.3](https://www.w3.org/TR/epub-33/#sec-cover-image)

The first run of the regression returned a healthy catalog with no cover link. After the change, the same request included the link, and the existing cover route returned a JPEG with the original image dimensions. A reader with access to both libraries could request the image only through the credential issued for the EPUB's library.

```bash
go test -race -tags fts5 ./internal/api ./internal/services ./internal/db \
  -run 'Test(OPDS|KOReaderIndex|UploadSessionRepositoryContract|PublishedEPUBCover|VerifiedKOReaderDocument|PostgresMigrationUpWithDSN)' -count=1
```

The startup test also exercised a coverless copy, an unavailable object, and a valid EPUB with the same size and a different SHA-256. Both failures appeared before the successful copies in the queue. The successful pass stored results for the covered and coverless copies. After restoring the missing and changed objects, a new worker indexed both, left no completed rows in the queue, and served byte-for-byte original downloads. The repository contract checked the corresponding result writes in SQLite and PostgreSQL, including stale digests and attempts to replay a completed result. Removing the checksum check in a temporary test overlay failed the altered-EPUB regression as expected. SQLite also confirmed that the queue uses its partial index and looks up the edition and book by ID for each pending copy.

## Upgrade and visual verification

The SQLite upgrade fixture started on main with three earlier attachments. Running the updated application against the same database recorded the covered path, marked the coverless copy complete, and left the unavailable copy eligible for retry. All attachment identifiers, edition associations, and stored file digests matched the baseline. SQLite integrity and foreign-key checks passed before and after.

KOReader v2026.07.1 displayed **Book cover** disabled before the upgrade and enabled afterward in the same 600 × 800 viewport with the same EPUB. Opening the action displayed the fixture's embedded image. [Before](https://github.com/Ambiguous-Interactive/lit-ledger/blob/10016f673be8571babb2f382f08f338f9c5235f2/pr-visual-evidence/legacy-published-epub-covers/before-menu.png) · [After](https://github.com/Ambiguous-Interactive/lit-ledger/blob/10016f673be8571babb2f382f08f338f9c5235f2/pr-visual-evidence/legacy-published-epub-covers/after-menu.png) · [Opened cover](https://github.com/Ambiguous-Interactive/lit-ledger/blob/10016f673be8571babb2f382f08f338f9c5235f2/pr-visual-evidence/legacy-published-epub-covers/after-cover.png)
