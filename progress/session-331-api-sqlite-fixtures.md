# Session 331 · Reuse migrated SQLite fixtures across API tests

Main at `acefd2170fe16f5ea18ad10fed350abc52984471` passed all 35 CI jobs.
The GitHub connector found no open pull requests. Windows backend shard 2
reported 137.86s for `internal/api` and 83.92s for `internal/db`.
[Starting CI gate](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47403653231/job/145291695840) · [Windows shard](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47403653231/job/145288426692)

The common API server and scheduler fixtures copy a private, fully migrated
database. The test process creates the template once and checks that the WAL
has been checkpointed before reading the database. Setup reopens and runs
migrations for existing catalogs, non-native paths, and paths with leftover
SQLite sidecars. The sidecar guard prevents a leftover WAL from being replayed
into a copied fixture. [SQLite WAL documentation](https://www.sqlite.org/wal.html#the_wal_file)

## Verification

On Linux ARM64, build each revision with Go 1.27.4 using
`CGO_ENABLED=0 go test -c -tags fts5 -o /tmp/api.test ./internal/api`.
Run the binary from `internal/api` through `go tool test2json` with shuffle
seed 31415. In baseline, candidate, candidate, baseline order, the four
Linux runs took 25.33s, 9.95s, 10.09s, and 25.34s. All 1,805 existing
named pass and skip outcomes matched. The additional fixture tests cover
independent copies, reopen, SQLite sidecars, and native-path eligibility.
The fixture copies share the template's migration and seeded-library
timestamps. Tests that exercise migration timing should open and migrate a
fresh database. Follow the hosted result in [#179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179).

The strict npm refresh found `flatted` 3.6.1. The compact lockfile agrees
with the full refresh on resolved versions. Strict clean installation and the
audit, workspace peer guard, web lint, and all 1,650 web tests passed.
The Docker Hub pins matched the current image tags. SQLite 1.64.0 remains
the latest driver and requires its exact libc 1.80.1 pairing.
