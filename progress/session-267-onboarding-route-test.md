# Session 267 · Onboarding route tests

The Ubuntu frontend coverage job for [PR #279](https://github.com/Ambiguous-Interactive/lit-ledger/pull/279)
found the Calibre destination stub and then read `/onboard` instead of
`/calibre/libraries`. The test read a module variable that a separate React
effect updated after rendering. [Hosted failure](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46298583603/job/141458069328) · [Issue #280](https://github.com/Ambiguous-Interactive/lit-ledger/issues/280)

The destination stub now renders the pathname from the router, so the
path and destination come from the same render. The four table cases
verify the `library_seeded=true` request and the route for manual entry,
Calibre, CSV or JSON import, and Skip. The error-and-retry and single-PUT
cases use the same rendered pathname.

```bash
npm run typecheck:test --workspace web
npm run test --workspace web -- src/pages/__tests__/LibrarySeedWizard.test.tsx
```

The typecheck and all seven focused tests passed on Node 26.13.1.
