# Session 238 — Acquire published EPUBs over OPDS

Main matched `97024d4` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45474722138/job/138734837474).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its head `91e57b3` still failed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).

For [#188](https://github.com/Ambiguous-Interactive/lit-ledger/issues/188),
an invited reader can open **Reading devices**, issue a credential for
one library, and enter the catalog URL and password in KOReader. Each
credential grants access to that library's clean published EPUBs while
the reader holds the library grant. The password is shown at creation.
The reader can revoke the credential from the same page.

```bash
go test -race -tags fts5 ./internal/api ./internal/db -run '^(TestOPDSScopedEPUBAcquisition|TestOPDSRepositoryContract)$' -count=1
npm run test:e2e --workspace web -- reading-devices.spec.ts --workers=1
```

Before implementation the API returned 404 for the catalog and Chromium
could not find Reading devices. The API now challenges for a reader
credential and rejects another library's copy even if the same account
can read both libraries. It hides unpublished copies, streams the
expected EPUB bytes, and rejects the credential after revocation. The
browser creates and revokes a credential and verifies that reloading
clears the one-time password.

The official [KOReader v2026.07.1 Linux ARM64 build](https://github.com/koreader/koreader/releases/tag/v2026.07.1)
ran its OPDS browser module with SDL's dummy video driver and a loopback
Lit Ledger test server. `genItemTableFromURL` parsed the actual Atom
feed with two editions of one work, a title that normalizes to the same
filename, and a long Unicode title. KOReader preserved the copy IDs in
both naming modes after its filename normalization. `getServerFileName`
sent HEAD and `downloadFile` saved the exact bytes of all four EPUBs.
A later catalog HEAD received a Basic challenge
after revocation. The release archive matched the published SHA-256 digest.
The credential used Basic authentication and the generic
[OPDS acquisition relation](https://specs.opds.io/opds-1.2.html#52-catalog-entry-relations).

Review added the Vite development proxy for both OPDS paths, exact audit
attribution for GET downloads, and a credential fixture for account
erasure. The browser covers distinguishing two equal credential labels
and finding the newest credential after a lost response from page two.

The [hosted review](https://github.com/Ambiguous-Interactive/lit-ledger/pull/231#discussion_r4686337619)
identified a gap between catalog and download visibility. The focused
regression used a previously resolved credential after revoking the library
grant or credential and observed four published entries in both cases.
The catalog query now checks the exact credential and the same library
visibility rule as EPUB download in the page's database snapshot. Those
two cases now return no entries and fail authorization. An authorized
page beyond the end of the catalog still succeeds with no entries. The
repository contracts passed on SQLite and PostgreSQL 19, and two
independent rechecks found no actionable issues in the fix.

Reading positions on a second client, offline replay, backward movement,
and matching across editions remain open in #188.
