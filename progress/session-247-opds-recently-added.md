# Session 247 · Recently added EPUBs in OPDS

GitHub reported main at `502f1f5` with
[CI Success passing](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45947259055/job/140336051780).
The verified commit and its tree already matched the local PR #244 tree,
so the new branch started at the exact GitHub revision. No draft PRs were open.
The TypeScript 7 proposals [#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236)
still failed CI. The web and mobile builds use TypeScript 7.0.2 through
the native compiler alias. Root tools and web lint use TypeScript 6.0.3.
Web uses React and React DOM 19.3.1 and mobile uses React 19.3.0.
Neither dependency proposal was incorporated.

The [OPDS 1.2 facet specification](https://specs.opds.io/opds-1.2.html#4-facets)
allows an acquisition feed to offer different sort orders. KOReader
v2026.07.1 groups facet links using the literal `opds:facetGroup` attribute.
An optional sort preserves the original title order and lets the same
catalog or search results display newly published copies first.

```bash
go test -tags fts5 ./internal/api -run '^TestOPDSScopedEPUBAcquisition$' -count=1
go test -tags fts5 ./internal/db -run '^Test(OPDSRepositoryContract|SQLLimitOrderByIncludesUniqueTieBreaker)$' -count=1
```

The API test failed on the baseline because the acquisition feed omitted
the sort facets. It passed after the change. Both sort orders page 50+1 matching
copies without overlap in a fixed catalog and retain the search text. Recent
order excludes unpublished and other-library copies and rejects a revoked
credential. The repository contract passed on SQLite and disposable
PostgreSQL 19. Review caught a dynamically built ordering that obscured the
unique tie-breaker from the SQL contract. The query now uses a bound option
and a literal asset ID tie-breaker. Both adversarial rechecks were clean.

In the official KOReader v2026.07.1 Linux ARM64 build, the baseline catalog
menu offered Add catalog and Search. With the change, Sort opened Title and
Recently added. Selecting Recently added put the latest published copy first
and downloaded its expected EPUB bytes. The same facet kept the title-search
query. The before and after PNGs use the same fixture and 600×800 viewport.
[Commit-pinned captures](https://github.com/Ambiguous-Interactive/lit-ledger/tree/9c169054fe985c73c5d685e555e347a62c68f286/opds-recently-added)

Two-client resume, precise progress, and offline replay remain in
[#188](https://github.com/Ambiguous-Interactive/lit-ledger/issues/188).
