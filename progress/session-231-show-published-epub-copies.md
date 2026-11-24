# Session 231 — Show published EPUB copies on Book Detail

Main was at `b30b123` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45432655702/job/138585424887).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR and its revision matched the previous session.

This step of [reviewed EPUB intake #187](https://github.com/Ambiguous-Interactive/lit-ledger/issues/187)
makes published copies downloadable under their matching editions in
**Available as**. The EPUB appears alongside the paperback and active
loan. The attachment list refreshes on the existing catalog event.
The browser uses the existing authenticated download and honors the
server filename.

```bash
npm run test --workspace web -- src/pages/__tests__/BookDetail.test.tsx
npm run test:e2e --workspace web -- book-to-contact-one-click.spec.ts
```

The first component tests found no attachment request, download, or
retry. The passing scenario starts without a published copy, adds one
on a books event, and downloads the asset ID from its matching row.
An unsuccessful refresh removes stale download controls. At phone
width Chromium followed the keyboard action and saved the expected
bytes and filename while leaving the paperback and loan visible.

Review reproduced a previous reader's copy controls surviving a
cross-tab session change. Returning to a prior account could also
reuse its fresh cache after membership was removed. The attachment
query now uses a new scope for each validated login. The old scope
is canceled before credential adoption or a change to library grants.
An ordinary bearer refresh with the same grants keeps the download
active. The download combines the login and control cancellation
signals before handing bytes to the browser. Copies with the same
size and date get distinct labels. [DOM cancellation standard](https://dom.spec.whatwg.org/#dom-abortsignal-any)

The regressions exercise both membership removal and loss of
instance-admin access. They verify a fresh lookup under the successor
bearer and no stale save. Two independent rechecks found no remaining
actionable issues.

The full browser run exposed a missing attachment response in the
visual fixture. The updated fixture exercises the download control
across four themes at mobile and desktop widths. All 33 default
Chromium scenarios passed. The separately scheduled SQLite scenario
was skipped by the default browser command.

PR review identified a mounted download control that stayed pending
after cancellation. The focused reproduction failed before the
change. The control now clears pending only for the request it still
owns, including a canceled request.
