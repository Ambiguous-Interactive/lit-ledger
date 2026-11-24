# Session 239 — Find published EPUBs by title in KOReader

The GitHub connector confirmed that the checkout matched main at
`70ff6c4` and that [CI Success passed](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45489187684/job/138785686529).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. The mobile manifest still pins React and React DOM
19.3.0, web already uses 19.3.1, and both web and the root use TypeScript
6.0.3. The proposed grouped update remains open with
[CI Success failing](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).

An invited reader can choose **Search** in the KOReader catalog menu,
enter part of a title, and acquire the matching published EPUB. The
active library credential scopes both search and acquisition.

```bash
go test -race -tags fts5 ./internal/api ./internal/db -run 'Test(OPDS|.*RouteClassification)' -count=1
```

Before implementation, the catalog did not advertise search and the
description request returned 404. The API now advertises OpenSearch,
matches titles with punctuation and Unicode, retains the filter on the
next page, and excludes copies that are unpublished or in another
library. The repository contract ran on SQLite and PostgreSQL 19.
Review also reproduced an invalid percent escape returning the full
catalog. The same request now returns 400.

The official KOReader v2026.07.1 Linux ARM64 build used its OPDS browser
against a loopback Lit Ledger test server. It discovered the template,
found a title using `%2F! 界`, followed a query with 50 results on the
first page and one on the next, and downloaded the matching EPUB byte
for byte.

OPDS 1.2 uses a `search` link with the OpenSearch description media type.
KOReader resolves a relative template against its catalog URL. This
preserves the public address when a reverse proxy terminates TLS.
Strict clients can require an absolute template. [OPDS 1.2 Search](https://specs.opds.io/opds-1.2.html#3-search) ·
[KOReader client](https://github.com/koreader/koreader/blob/v2026.07.1/plugins/opds.koplugin/opdsbrowser.lua) ·
[Strict-client follow-up #232](https://github.com/Ambiguous-Interactive/lit-ledger/issues/232)

Cross-device progress and the edition and replay acceptance cases remain
open in [#188](https://github.com/Ambiguous-Interactive/lit-ledger/issues/188).
