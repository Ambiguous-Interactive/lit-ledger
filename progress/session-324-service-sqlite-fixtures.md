# Session 324 · Reuse the migrated SQLite schema in services tests

The checkout started at `6502b9ecfad27e765e33a2108e77c672267f460d` with no
open pull requests. All 35 main CI jobs passed. The Windows services shard
finished last and spent 280 seconds in its test step.
[Windows test job](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47284583501/job/144878075291) ·
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47284583501/job/144880424685)

The common service test helpers previously migrated a fresh SQLite database
for every fixture. Those migrations share a process-wide lock. The fixtures
now migrate once per test process and copy the closed SQLite file into a
private temporary directory for each test. The helper refuses to copy a
database with a nonempty WAL. PostgreSQL contracts, upgrade tests, and the
restore drill retain their own migration paths.
[SQLite WAL](https://sqlite.org/wal.html) ·
[Five-minute gate issue #179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)

```sh
CGO_ENABLED=0 go test -json -tags fts5 -count=3 -shuffle=31415 -timeout=15m ./internal/services
```

The Linux ARM64 package result went from 112.759 seconds to 34.320 seconds
for three runs. Comparing all named pass and skip events showed identical
results for the existing tests. The additional regression verifies migration
state and makes a schema write in one copy that stays invisible to another.
The Windows comparison uses separate checkouts on one runner and reports
package timings independently of checkout and compilation.

The npm registry still listed Expo 58.1.1, npm 12.2.3, and
`electron-to-chromium` 1.5.501 as current. The Go proxy reported no updates
to any of the 74 explicit module requirements. Expo continues to constrain
the mobile React pair and JavaScript TypeScript API.
