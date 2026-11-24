# Session 221 — Atomic ebook sync completion

Main was at `dfa39df` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45352789049/job/138305186501).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its head `91e57b3` still failed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).
The current manifests use TypeScript 6.0.3, with React and React DOM 19.3.1 on
web and 19.3.0 on mobile.

Reliable retry is part of [reviewed EPUB intake](https://github.com/Ambiguous-Interactive/lit-ledger/issues/187).
Run the regression on the existing ebook sync path with

```bash
go test -tags fts5 ./internal/services -run '^TestIngestService_RetryAfterCompletionFailureCreatesOneBook$' -count=1
```

A disposable database rejects the completion write after book insertion.
Before the fix the failed attempt left one catalog book behind. After the
fix the book insertion rolls back, no catalog event is sent, and history
records a failed attempt without a linked book. Resubmitting the same file
after removing the failure produces one catalog book, linked to its sync
event and the submitted author.

The service reuses the existing transactional book insert and links only
a processing event in the same library. A separate, bounded failure write
can finish the history entry after request cancellation. The cancellation
test checks the failed history row, and the library-scope service contract
exercises successful folder and webhook imports through each database dialect.
If the database reports a transaction error but the event already shows the
same completed book, the service accepts that committed result. The
reconciliation test checks a matching and a different book and verifies the
original error class is preserved when the stored book differs.
The repository contract also verifies that completion cannot attach a
book from another library and that a late failure cannot replace completion.
