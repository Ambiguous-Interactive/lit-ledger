# Session 325 · Surface slow tests in backend CI logs

The checkout started at `27dc06b286f58ba52437a2247766bb809e8ac6c2`, with
no open pull requests and all 35 main CI jobs passing.
[Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47289355719/job/144896116764)

```sh
bash scripts/run-backend-ci-tests.sh shard 1/2
```

Successful backend shards report up to ten passing top-level tests in
descending order of elapsed time after the existing package timings. The
previous script's output did not include any of the named test timings. The
regression fixture verifies the order, tie-breaking, and limit using real
`jq`, with explicit launcher-only coverage when `jq` is unavailable. It also
verifies that failures retain their original status and diagnostic output.
[CI latency issue #179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)

## Windows profile

A one-off Windows x64 job compiled the FTS5 services test binary at the
starting main revision with `CGO_ENABLED=0`. It ran from the package
directory with shuffle seed 31415 and Go's CPU profiler enabled. The
package took 177.694 seconds. The longest passing top-level test took
9.61 seconds and the next took 8.71 seconds. SQLite's `_vdbeCommit` frame
appeared in 66.82% of the sampled CPU time, including callees. The profile
aggregates all commit callers. A follow-up can attribute that cost before
changing SQLite settings or test behavior. The five-minute PR p95 continues
to be tracked separately.
[Windows profile](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47290599706/job/144897799925)

The strict npm refresh selected the same 1,000 package-version pairs and
passed the workspace peer and Expo checks. The Go proxy reported no
updates to the 74 explicit module requirements. The mobile React pair and
JavaScript TypeScript API still follow Expo SDK 58's declared versions.
