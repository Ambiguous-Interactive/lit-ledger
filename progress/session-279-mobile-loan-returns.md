# Session 279 · Return loans on phones

The working branch started at `a57216412d8b29653e9088b6f07cb7e90ed36393`,
which the GitHub connector confirmed was the tip of main. A separate worktree
preserved the existing devcontainer edits. The SSH remote failed host
verification. The workspace GitHub CLI launcher confirmed that
[CI Success passed on main](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46514180114/job/142189478286).
GitHub reported no open draft PRs. The two open dependency PRs,
[#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236),
both failed CI Success on their current heads. #203 raises both the mobile
React pair and TypeScript outside their tooling compatibility constraints.
#236 changes the web TypeScript manifest without a matching lockfile.

## Loan returns

At 390 × 844, the production build on main clipped a 606-pixel loan table
inside a 358-pixel region. On the second page, **Mark Returned** started
at x=503, beyond the region's right edge at x=374. The new Playwright
regression also failed because the due date was clipped.

The compact layout shows the copy and contact, the checkout and due dates,
and the status and return button together. When there is room, the same rows
appear as ordinary table columns. The table keeps its accessible roles when
the compact layout changes its CSS display, since WebKit has historically
lost table navigation with grid rows.
[WebKit accessibility report](https://bugs.webkit.org/show_bug.cgi?id=257458)

In the updated build the same 358-pixel region had no horizontal overflow
and the return button started at x=255. Chromium exercised a production
frontend embedded in the Go server on disposable SQLite databases with 21
loans. At 390 × 844, both a tap and Tab followed by Enter could return the
only loan on page two. Each return restored page one and the contact's
history showed Returned. The desktop comparison used 1440 × 900 and the
same loan, theme, and page. The responsive regression and 17 focused Vitest
tests passed. [Issue #297](https://github.com/Ambiguous-Interactive/lit-ledger/issues/297)

```bash
npm run test:e2e --workspace web -- e2e/loans-responsive.spec.ts
npm run test --workspace web -- src/pages/__tests__/Loans.pagination.test.tsx \
  src/pages/__tests__/Loans.body.test.tsx src/pages/__tests__/Loans.shell.test.tsx \
  src/pages/__tests__/Loans.test.tsx
```

## Dependency refresh

Compared the five npm workspace manifests and their installed versions with
npm's stable distribution tags. The frontend builds use TypeScript 7.0.2.
The current type-aware ESLint stack requires TypeScript below 6.1, so its
compiler API stays on TypeScript 6.0.3. The mobile app keeps React and
React DOM 19.3.0, the exact versions specified by Expo 58.1.0. The web app
uses 19.3.1. [TypeScript migration #124](https://github.com/Ambiguous-Interactive/lit-ledger/issues/124) ·
[Expo upgrade instructions](https://docs.expo.dev/workflow/upgrading-expo-sdk-walkthrough/)

Using npm 10 to regenerate the lockfile placed an older, affected
`minimatch` under a nested Expo install. Regenerating with npm 12.2.3
kept Expo at one version and resolved the fingerprint override to
`minimatch` 11.0.10. A clean install with Node 26.13.1 and its bundled npm
11.20.0 reported zero vulnerabilities. An unrestricted
transitive `npm update` still fails to resolve the JSX accessibility
plugin's ESLint 9 peer alongside web ESLint 10. The committed lockfile
keeps both ESLint versions in their existing scopes. Targeted updates refreshed
compatible transitive packages and consolidated Vite at 8.4.0 and Node type
definitions at 26.6.11. A final `npm outdated --all` comparison found one
installed version below its compatible target, a WASM runtime bundled
inside the current Tailwind package. Updating it requires a new upstream
bundle.

Go module versions were compared against the Go module proxy. The JWT
dependency moved to 5.4.0 and indirect dependencies used by the build rose
to current versions within their module paths. Go's tidy step pruned explicit
requirements for dependencies used only farther down the graph. The
`golang.org/x/tools` pseudo-version retained by tidy is newer than its
stable tag and is required by the updated graph.

GitHub Actions refs already resolved to current releases. The Node 26,
Go 1.27, Postgres 19, and Alpine 3.24 tags already track the current releases
on those lines. Both locked devcontainer Feature digests matched their
registry tags. Docker Hub confirmed the Ollama 0.40.19 and Grafana
OTel LGTM 0.41.2 tags for Linux ARM64 and AMD64. The supervisor tag
consistency and OTel Compose tests passed, and `make check-dep-images`
confirmed every dependency image is reachable.

The Expo SDK compatibility check passed, and Metro exported iOS and Android
Hermes bundles. Expo Doctor improved from 17 of 20 checks on main to 18 of 20.
Both versions report the monorepo's intentional Metro resolver setting and
the native and web React copies. The native React versions match the SDK.

## Windows Calibre check

The first draft CI run failed in the SQLite repoint case of
`TestCalibreRegistrationInvalidationReleasesFileMatchingServiceDBContract`.
The failure said the old sync had not reached the reader. The 15-second
deadline started before the Calibre reader fixtures were written.
[Windows failure](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46526501011/job/142228821413)

In disposable copies of the test, inserting the same 16-second delay after
the peer fixture reproduced the original failure in 16.74 seconds. The
updated test passed in 16.60 seconds. The registration, concurrent import,
and representative upgrade tests now start the synchronization deadline
after seeding their fixtures. They keep the existing assertion timeouts
and report early sync errors where the sync result is available.

```bash
go test -tags fts5 -count=1 ./internal/services \
  -run '^TestCalibreRegistrationInvalidationReleasesFileMatchingServiceDBContract$/^repoint$/^sqlite$'
```

## Browser review

The hosted review showed that the E2E fixture's January 1 deadline renders
as December 31 of the previous year in Los Angeles. Running the spec with
that host timezone reproduced the failing due-date assertion. Pinning this
test's browser timezone to UTC made the same command pass.
[Review finding](https://github.com/Ambiguous-Interactive/lit-ledger/pull/298#discussion_r4746634743)

```bash
TZ=America/Los_Angeles npm run test:e2e --workspace web -- e2e/loans-responsive.spec.ts
```
