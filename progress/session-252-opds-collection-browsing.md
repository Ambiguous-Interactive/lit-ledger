# Session 252 · OPDS collection browsing

The GitHub connector confirmed that `origin/main` matched GitHub at
`2ef9a9ca09dd429859120cb875e3bf6f5ddfc8d5` and
[CI Success passed](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46080470238/job/140779579510).
No draft PRs were open. The current heads of
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206/job/138926110876)
failed CI Success. The web and mobile builds already use the TypeScript 7.0.2
native compiler alias. Root, web lint, and mobile retain TypeScript 6.0.3.
Web uses React and React DOM 19.3.1, and mobile uses 19.3.0.
Neither dependency proposal was incorporated.

Reading Devices offers a collections URL alongside the acquisition catalog URL.
The same credential opens either URL. The collection browser shows the
credential's library collections and links to a separate acquisition feed for
each. Title search, sort changes, and pagination retain the collection.
Collection navigation and acquisition recheck the credential and library grant
in the query snapshot.

[OPDS 1.2](https://specs.opds.io/opds-1.2.html#22-navigation-feeds)
defines subsection links from navigation entries to acquisition feeds.
[Atom](https://www.rfc-editor.org/rfc/rfc4287.html#section-4.1.2)
requires entry content or an alternate link.
[KOReader v2026.07.1](https://github.com/koreader/koreader/blob/v2026.07.1/plugins/opds.koplugin/opdsbrowser.lua)
opens the subsection links from the navigation list. It follows its own history
when returning and its bulk-sync path expects an acquisition list or links with
an `.opds` suffix. Keeping the acquisition catalog URL supports existing
catalogs and bulk sync.

```bash
go test -tags fts5 ./internal/api ./internal/db \
  -run '^Test(OPDSScopedEPUBAcquisition|OPDSRepositoryContract|SQLLimitOrderByIncludesUniqueTieBreaker)$' -count=1
npm run test --workspace web -- src/pages/__tests__/ReadingDevices.test.tsx
```

The new API test failed on main when the browse route returned 404 instead
of an authentication challenge. With the route in place, the test follows
the collection links, pages collections and copies, and verifies that another
library's collection and unpublished copies stay out of scope. Both library
grant revocation and credential revocation also deny access to the new view.
The repository contract passed on SQLite and a disposable PostgreSQL 19
database. Full API verification also identified the missing route
classification entries for GET and HEAD. Both routes now carry the
`opds-scoped` classification. Full package coverage rose from 79.31% to
79.47% in API and from 78.97% to 78.99% in DB. Changed OPDS functions
had 83.3–100% statement coverage.

KOReader showed only the flat acquisition list on main. On the candidate, it
opened the navigation feed, selected the seeded collection, downloaded the
expected EPUB bytes, and retained the collection when searching. The captures
use the same library and a 600×800 viewport. Chromium exercised credential
issuance with a stubbed API at 1440×1000 using the same library and theme.
[Commit-pinned captures](https://github.com/Ambiguous-Interactive/lit-ledger/tree/13eada96631fd0c3e1548ce9a536a3678f892a8a/opds-collections)

The original Collections URL implementation reparsed the configured origin.
Vitest reproduced a rendering error for a server-accepted ASCII domain
and an origin spelling change for an IPv4-mapped IPv6 address. Deriving the
collections path from the issued catalog string preserves its spelling and
keeps the one-time password visible.

Two-client resume, precise progress, and offline replay remain in
[#188](https://github.com/Ambiguous-Interactive/lit-ledger/issues/188).
