# Session 295 · Windows SQLite service fixture timing

Keep the current service contract fixture. An immutable migrated SQLite
template cut migration work in the focused group, but did not repeatedly
improve the full service package on hosted Windows x64.

Each comparison used Go 1.27.4, `CGO_ENABLED=0`, `GOMAXPROCS=4`, the FTS5
build tag and shuffle seed `596666111`. Each runner compiled both binaries
before starting the timed comparisons and compared test names and statuses.
The profiled run instrumented the migration mutex in both binaries. The
follow-up changed the full-package order to template then baseline, removed
the instrumentation from both, and allowed 15 minutes per sample.

| Comparison              | Order                                  |                           Package time |
| ----------------------- | -------------------------------------- | -------------------------------------: |
| Profiled contract group | Baseline, template, template, baseline | 299.184s, 137.620s, 142.542s, 184.524s |
| Profiled full package   | Baseline, template                     |                     586.871s, 569.058s |
| Unprofiled full package | Template, baseline                     |                     250.846s, 220.640s |

The profiled contract samples each recorded 164 passes and 71 skips.
Migration calls fell from 71 to 2. Mutex hold time fell from 101.986s and
67.730s for the two baseline samples to 1.040s and 0.792s for the two
template samples. Each completed full sample recorded 1,137 passes and 74
skips. The profiled full pair held the mutex for 485.450s and 439.958s,
respectively. The next template sample hit the 10-minute timeout with tests
still running, so the fourth sample did not start.

On nearby main at `6db4c12b48d5`, the first Windows backend shard took 385s,
including 298.109s in `internal/services`. The workflow took 393s from
creation to `CI Success`. These are separate from the experimental test
binary timings. The five-minute PR p95 remains tracked in
[#179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179).

[Profiled run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46812482216/job/143225908738) ·
[Unprofiled run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46819015884/job/143247766038) ·
[Main Windows job](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46819089740/job/143248013915) ·
[Recorded decision](https://github.com/Ambiguous-Interactive/lit-ledger/issues/316#issuecomment-7336415534)
