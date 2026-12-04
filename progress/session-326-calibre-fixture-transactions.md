# Session 326 · Batch writes when services tests create Calibre databases

Main at `414b126ca5795ad42c14fbd09326997f06a9f000` had no open pull
requests and all 35 CI jobs passed. The Windows CPU profile from session 325
showed SQLite's commit path in about two-thirds of sampled CPU time across
all commit callers. SQLite commits implicit transactions at statement
boundaries. Building a test library in one explicit transaction should
cut the number of commits during fixture creation without changing the
database the tests exercise.
[Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47293615699/job/144911049917)
· [Windows profile](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47290599706/job/144897799925)
· [SQLite transaction documentation](https://sqlite.org/lang_transaction.html)

All six Calibre schema creation sites in the services tests now share
one fixture builder. It commits the schema and seed rows together and
closes the database before returning it to a test. Format-file paths,
the missing-file cases, journal settings, and the production sync path
are preserved.

The full baseline and candidate tests passed locally. On Linux ARM64,
three interleaved runs per version with Go 1.27.4, FTS5, no cgo, and
shuffle seed 31415 gave medians of 7.59 seconds for the baseline and
5.48 seconds for the initial transaction candidate. The candidate
subsequently added a check for errors while closing the database and
passed the same shuffled suite again. Statement coverage for the package
was 72.1% in both versions with the same seed.

```sh
CGO_ENABLED=0 go test -tags fts5 -count=1 -shuffle=31415 ./internal/services
```

The paired hosted experiment uses the same shuffle seed and compares
all named pass and skip outcomes. Each Windows runner executes both
binaries in the same job, with opposite execution orders across the two
jobs. The acceptance target is at least 5% less Windows services test
time with identical outcomes.

| Trial order     | Baseline | Candidate | Time reduction |
| --------------- | -------: | --------: | -------------: |
| Baseline first  |  182.93s |    59.77s |          67.3% |
| Candidate first |  347.49s |   104.38s |          70.0% |

Both jobs passed, with identical sets of 1,247 named pass and skip results
within each pair. Absolute times varied between the two hosted runners.
[Baseline-first job](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47295186670/job/144912882662)
· [Candidate-first job](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47295186670/job/144912882975)

Services runs alone in Windows shard 1. On the starting main run, shard
2 finished last with 218.128 seconds in `internal/db` and 161.892 seconds
in `internal/api` while running packages concurrently. The measurements
in this session concern services test time. The five-minute PR gate
needs a separate end-to-end measurement.
[Starting Windows shard 2](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47293615699/job/144907714851)
· [PR gate latency tracking](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)
