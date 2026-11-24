# Session 235 — Remove a published EPUB copy from Book Detail

Main matched `409adf3` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45462982678/job/138693395875).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its head `91e57b3` still failed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).

For [reviewed EPUB intake #187](https://github.com/Ambiguous-Interactive/lit-ledger/issues/187),
a library administrator or instance administrator can confirm removal of
one published copy in **Available as**. The scoped API records the removal
and detaches the copy in a durable transaction. Downloads stop when the
transaction commits and the existing cleanup worker reclaims the bytes.

```bash
go test -tags fts5 ./internal/api ./internal/db -run '^(TestLocalReviewedEPUBPublication|TestUploadSessionRepositoryContract)$' -count=1
npm run build --workspace web
npm run test:e2e --workspace web -- book-to-contact-one-click.spec.ts -g 'downloads and removes one' --workers=1
```

The removal request originally returned 405 and the browser journey
stopped at the missing Remove button. The API now denies attempts from
readers, contributors, and another library's administrators. A published
copy of the same EPUB remains downloadable in the other library and the
physical print loan remains active. The browser journey cancels removal
with focus restored, confirms the selected copy, then downloads the
retained copy and finds the active borrower's link.

Review reproduced three browser regressions. A list refresh returning
404 kept stale controls visible, navigating away and back reopened a
confirmation, and a slow removal could lose keyboard focus. The fixes
restore the list's success gate, clear confirmation on book changes,
and focus the pending status inside the dialog. The browser verifies
Tab and Shift+Tab during the request. Copies are numbered across the
book so readers can distinguish copies attached to separate EPUB
editions. A removal that returns 404 refreshes the list, shows feedback
in the dialog, and hands keyboard focus back to Cancel when appropriate.
Close, Escape, and **Stop waiting** dismiss a stalled request. The
browser aborts its request, refreshes the list, and focuses a message
that reports the outcome as unconfirmed. A server-side commit may
already have happened. Two consecutive independent rechecks found no
remaining actionable findings.

The backend coverage gate passed with 74.7% statement coverage. The
focused API and repository tests exercised 83.3–100% of the statements
in each changed removal function. Chromium passed 43 browser tests, with
the weekly SQLite persistence journey skipped on the regular cadence.

The remaining end-to-end evidence for #187 is an operator run from
interrupted staging through scanning and publication with a genuinely
different EPUB edition and identical bytes in a second library.
