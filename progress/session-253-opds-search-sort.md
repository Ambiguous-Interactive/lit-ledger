# Session 253 · Keep the OPDS search sort

[CI Success passed on main at `f1649200`](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46084744715/job/140792964554).
The GitHub connector showed no open draft PRs. Dependabot
[#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203) and
[#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236) still failed
CI Success on their current heads. The repository already uses TypeScript 7.0.2
for web and mobile builds and keeps TypeScript 6.0.3 for tools that still depend
on it. Web uses React and React DOM 19.3.1, and mobile uses 19.3.0. Neither
dependency PR was incorporated.

A reader can choose **Recently added**, open **Search**, and see the newest
matching published EPUB first. The same sequence works inside a collection.
[KOReader v2026.07.1's OPDS client](https://github.com/koreader/koreader/blob/v2026.07.1/plugins/opds.koplugin/opdsbrowser.lua)
reads the search descriptor each time it opens a feed and substitutes the search
text into that descriptor's URL. Carrying the sort in the descriptor link and
template lets the server retain that choice and start at the first page.

```bash
go test -tags fts5 ./internal/api -run '^TestOPDSScopedEPUBAcquisition$' -count=1
go test -race -tags fts5 ./internal/api ./internal/db -run 'TestOPDS' -count=1
```

The integration test failed on main because the search link dropped
`sort=recent` in both views. After the fix, it follows the advertised search
link and verifies the result order with relative URLs, a configured public
origin, and a TLS proxy. The results keep collection scope and start at page
one even when the search starts from a later page.

In KOReader v2026.07.1 on Linux ARM64, the same two-copy collection and title
search returned the oldest copy first on main. After the fix, the newest copy
appeared first. Both captures use the same 600 by 800 viewport and theme.
[Before and after captures](https://github.com/Ambiguous-Interactive/lit-ledger/tree/71c0d67b1d17e899cf5b2441a435a07934a33b5e/opds-search-sort)

Two-client resume and offline replay are tracked in
[#188](https://github.com/Ambiguous-Interactive/lit-ledger/issues/188).
