# Session 232 — Stage a private EPUB from Book Detail

Main matched `f76c064`. Supervisor Compose Integration failed on a
[Go module proxy stream error](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45442792243/job/138618236733).
Rerunning the failed jobs on that commit restored
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45442792243/job/138626383445).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its head `91e57b3` failed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).
The manifests use TypeScript 6.0.3 and React and React DOM 19.3.1 on web.

Contributors can stage a private EPUB from Book Detail as part of
[#187](https://github.com/Ambiguous-Interactive/lit-ledger/issues/187).
The browser calculates the reservation checksum with Web Crypto. HTTPS
or localhost supplies the secure context required by the browser.
[Web Cryptography specification](https://www.w3.org/TR/webcrypto/#crypto-interface)

```bash
npm run test:e2e --workspace web -- book-to-contact-one-click.spec.ts --grep 'retries a private'
npm run test --workspace web -- src/pages/__tests__/BookDetail.test.tsx
go test -tags fts5 ./internal/api -run '^TestLocalUploadSessionStagesAndRetriesWithoutPublishing$' -count=1
```

Chromium initially timed out at the missing **Upload EPUB** action. The
passing path sends the original filename, byte count, digest, and raw
file body to the chosen library. It retries after a lost reservation
response and a stopped transfer under the same upload ID. The file stays
private. The contributor can check the scan result and discard the upload.

Review found that ordinary navigation could strand a charged reservation
and that keyboard focus moved outside the dialog during transfer. The
browser now remembers each upload ID before reserving, under the validated
user and library. Request actions move focus within the dialog and return
it to the trigger on close. An inconclusive discard preserves the ID so
the contributor can check the reservation again. A definitive server
refusal of a new reservation clears its ID and keeps the selected file.
An initial reservation and a retry use separate browser records. The
Chromium regression holds an initial refusal until another tab records
the retry, then reloads and recovers the same ID.

During a held status request, Chromium previously let Shift+Tab escape
to a link behind the dialog. The shared focus trap now skips disabled
and hidden controls, including the directory picker's mobile-hidden
root list. Navigation stays inside when focus starts on the dialog
container or a status message.

Edition selection and publication still use the API. In-browser edition
review, multi-library copy assertions, and reader journeys remain in
[#187](https://github.com/Ambiguous-Interactive/lit-ledger/issues/187) and
the [plan](../PLAN.md).

[GOAL.md](../GOAL.md#choose-the-sessions-work) and the
[repository agent guidelines](../.llm/context.md#agent-specific-rules)
record the hard three-hour session limit, including CI and review waits.
