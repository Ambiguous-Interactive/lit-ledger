# Session 233 — Review a private EPUB in Book Detail

Main matched `e54fbdc` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45450640325/job/138649608083).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its head `91e57b3` still failed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).

For [reviewed EPUB intake #187](https://github.com/Ambiguous-Interactive/lit-ledger/issues/187),
a contributor can compare the staged title and creator with the catalog book
and choose an eligible digital EPUB edition after the scan passes. A book with
no eligible edition offers a distinct EPUB edition. The choice stays private.

```bash
npm run test:e2e --workspace web -- private-epub-review.spec.ts
go test -race -tags fts5 ./internal/api -run '^TestLocalUploadEditionReviewRecordsPrivateChoice$' -count=1
```

Chromium initially reached the clean status with no book comparison or
edition picker. The regression now runs as a scoped contributor. It sees
the staged and catalog metadata, retries a lost save response with the same
choice, and reads the saved choice after reloading. On a second book in
the same library it starts without a selection, warns that saving will
replace the previous choice, and records a distinct edition for the new
book. The browser sends no publication requests.

Review reproduced a stale **Save edition choice** action after a conflict.
The picker now waits for a successful upload status read. If the server
reports that a target is missing, the catalog also refreshes before
review can resume. The browser regression holds that refresh, verifies
the controls stay disabled, and confirms the deleted edition disappears.
A catalog error keeps the dialog open and the upload status readable.
Switching to another saved upload still requires a fresh catalog read
before the chooser is available.
The comparison marks catalog author information as incomplete when a
linked name is unavailable.

Browser publication remains in #187. A publication confirmation needs to
stay bound to the saved choice the contributor saw, including when a
second tab changes the review.
