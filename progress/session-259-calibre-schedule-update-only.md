# Session 259 — Calibre schedule edits

[Issue #269](https://github.com/Ambiguous-Interactive/lit-ledger/issues/269)
reproduced a schedule PUT that could undo a concurrent DELETE. The request
read the schedule by library and kind, then used an upsert. If an operator
recreated the schedule between those operations, the old request could also
change the replacement's cadence.

```sh
go test -tags fts5 ./internal/api -run '^TestCalibreScheduleUpdate(AfterDelete|ExistingRow)$' -count=1
go test -tags fts5 ./internal/db -run '^TestCalibreRepositoryContract$' -count=1 -v
```

The HTTP regression pauses PUT after lookup and completes DELETE. In the
replacement case, it also completes POST, reuses the same SQLite ID, and
records a tick on the replacement. The original implementation returned 200
in both cases. It recreated the deleted schedule and registered a timer, or
overwrote the replacement's interval. The conditional update returns 404 in
both cases. The deleted schedule stays gone, and the replacement keeps its
settings, run history, and timer. Neither rejected edit publishes an update
event. A normal edit returns the existing schedule with its original
creation time and run history. The repository contract passed on SQLite and
PostgreSQL 19.

## GitHub workflow

IshoBoy groups issue and PR triage and uses one CI completion watch.
DoxReloaded scans all review surfaces after a push batch and defers retrying a
rate-limited write. Lit Ledger now records a complete review sweep per head,
uses consolidated reads where available, and gives polling a one-minute
floor.
[IshoBoy GitHub guidance](https://github.com/Ambiguous-Interactive/IshoBoy/blob/main/.llm/skills/use-github-mcp/SKILL.md)
· [DoxReloaded review guidance](https://github.com/Ambiguous-Interactive/DoxReloaded/blob/main/.llm/skills/address-review-feedback/SKILL.md)
· [GitHub API best practices](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api)

The GitHub connector handled issue, PR, and CI reads. The local working
tree started from the tree verified against main `59f39a4`, whose
`CI Success` passed.
[Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46190777735/job/141122254977)

Both open dependency PRs still had a failed required check. The manifests
still use TypeScript 6 for root tooling and lint and TypeScript 7 via the
native compiler alias for web and mobile builds.
[PR #236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236)
· [PR #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
