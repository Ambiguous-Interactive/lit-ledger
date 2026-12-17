# Session 327 · Measure the remaining Windows backend CI bottleneck

Main at `61376d87e26c090173c0da6e706d000402653081` passed all 35 CI jobs.
The workflow reached `CI Success` 5m23s after creation. Windows backend
shard 2 was the last prerequisite. Its test step took 247 seconds, and
Go setup took 53 seconds, including about 46 seconds to restore the
primary-key cache. Package timings are elapsed time within each test
binary. They overlap and exclude compilation.
[Main gate](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47298211292/job/144925453183)
· [Windows shard 2](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47298211292/job/144922901832)

| Hosted Windows shard 2 | `internal/db` | `internal/api` | Wildcard SELECT contract |
| ---------------------- | ------------: | -------------: | -----------------------: |
| Previous main          |       218.13s |        161.89s |                   19.34s |
| PR #353                |       166.11s |        142.67s |                   20.48s |
| Merged main            |       130.81s |        129.78s |                   11.54s |

The wildcard SELECT contract was the slowest reported individual test in
all three hosted shards. Locally in isolation it took 0.23s, 0.06s, and
0.05s on Linux ARM64. The Windows package difference needs a hosted
profile that includes concurrent execution.
[Previous main shard](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47293615699/job/144907714851)
· [PR shard](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47297144175/job/144919369553)

## Local package profiles

Both full packages passed with Go 1.27.4, FTS5, no cgo, and shuffle seed 31415. They ran concurrently with one CPU profile per package. Migration
calls appeared in 75.61% of database CPU samples and 83.14% of API CPU
samples. The database test helper `newTestDBWithMigrations` accounted for
55.74% of database samples. These are inclusive CPU shares on Linux.

```bash
set -e
profiles=$(mktemp -d)
for package in db api; do
  CGO_ENABLED=0 go test -c -tags fts5 -o "$profiles/$package.test" "./internal/$package"
done
pids=()
for package in db api; do
  (
    cd "internal/$package"
    "$profiles/$package.test" -test.shuffle=31415 -test.timeout=2m \
      -test.cpuprofile="$profiles/$package.cpu" >"$profiles/$package.log" 2>&1
  ) &
  pids+=("$!")
done
for pid in "${pids[@]}"; do
  wait "$pid"
done
for package in db api; do
  go tool pprof -top -cum "$profiles/$package.test" "$profiles/$package.cpu"
done
```

In a disposable checkout, the database test helper used a private copy
of a migrated fixture. The baseline-first Linux comparison took 21.37
seconds with repeated migrations and 7.27 seconds with fixture copies.
The reverse comparison took 6.91 seconds with fixture copies and 21.21
seconds with repeated migrations. All four runs produced the same 1,343
named pass and skip results. The prototype was confined to the test
helper in the disposable checkout.

The next experiment is to repeat the fixture comparison and profile
both packages on Windows. Tests that exercise migrations need to retain
fresh databases. Verify the same test outcomes and full Windows shard
timing under both versions.
[Five-minute gate tracking](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)

The disposable latest-version mobile install passed strict npm
resolution and audit, then failed Expo validation for React 19.3.1 and
TypeScript 7.0.2. The SDK lists 19.3.0 for both React and React DOM, and
the checkout passed Expo validation. No dependency pull request was open
at the end of the session.
[Expo React compatibility tracking](https://github.com/Ambiguous-Interactive/lit-ledger/issues/318)
