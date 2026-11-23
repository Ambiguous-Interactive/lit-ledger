# Session 204 — Local iteration and required CI latency

## Local edit-to-verdict baseline

Each measurement started immediately before saving an assertion edit and stopped when the focused command returned the expected verdict. A disposable clone of `a71de0d` on Linux ARM64 used Go 1.27.4, Node 22.23.2 and installed npm workspaces. Each task had one green warm-up followed by ten red/green pairs. The runner checked both the exit status and test output. Go used `-count=1`; Vitest and Node started fresh processes. The local target is p95 below ten seconds per task.

| Task                                  | Verdicts | Median | Nearest-rank p95 | Maximum |
| ------------------------------------- | -------: | -----: | ---------------: | ------: |
| `TestNormalizeKey`                    |       20 | 0.152s |           0.178s |  0.184s |
| `TestRunMigrationsCreatesSchemaTable` |       20 | 2.808s |           3.993s |  4.738s |
| React auth context suite              |       20 | 2.984s |           5.748s |  7.760s |
| CI workflow contract suite            |       20 | 0.269s |           0.390s |  0.434s |

For each red, the experiment changed a known expected result. It restored the correct result for green. For example, the SQLite test queried a migrated database and compared the schema table name against an incorrect name. New dependency installations, cold builds, the time to write the code and full staging checks are outside this warm feedback measurement. The README lists the focused commands.

## Hosted baseline

GitHub Actions REST run and job records supplied UTC creation, start and completion timestamps. The sample uses the latest successful PR run per distinct PR, counts each PR once, and includes dependency changes. The 20th distinct green PR took the window back to June 29. The latest completed PR run was November 23 at 00:45:22 UTC. These runs span several workflow and dependency revisions. Use a rollout timestamp with the timing reporter to isolate subsequent samples.

| Measure                                           |     Baseline |
| ------------------------------------------------- | -----------: |
| Green PRs                                         |           20 |
| Dependency-bot PRs among green PRs                |            5 |
| Median creation to successful gate (nearest rank) |       16m29s |
| p95 creation to successful gate (nearest rank)    |       19m48s |
| p95 initial queue among green PRs                 |          22s |
| Completed workflow runs in cohort window          |          145 |
| Success / failure / cancellation                  | 37 / 71 / 37 |
| Cancellation rate                                 |        25.5% |
| p95 first failing step or job, when observed      |       16m58s |
| Extra attempts on the same workflow run           |            0 |
| Runner-minutes, all completed runs and attempts   |     9,043.60 |

Windows ARM64 dev reliability was the last non-gate job in 13 of the 20 green runs. A binary build was last in the other seven. The most recent successful run reached the gate in 15m52s, including a 2s initial queue, and used 77.13 runner-minutes. Its ARM64 npm cache restored successfully before two seven-minute installs. [PR 174 run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45088631722) · [ARM64 job](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45088631722/job/137412950780)

For reproduction, the green sample comprised PRs 174, 162, 154, 149, 148, 138, 137, 136, 135, 133, 134, 89, 127, 108, 107, 104, 103, 102, 100 and 99. `scripts/ci_timings.py` accepts `--since 2026-06-29T21:03:18Z --until 2026-11-23T00:45:22Z` to bound this historical window. The five-minute goal is evaluated on a fresh post-rollout cohort of at least 20 distinct green PRs.

## Candidate verification

The first candidate broke and restored npm workspace links in a disposable Windows ARM64 fixture on each PR. A sensitive diff or unavailable base triggered the complete install and recovery. The small fixture uncovered a stale failure exit after successful PowerShell native cleanup. It passed after the exit-code correction. On Linux ARM64 with PowerShell, the small fixture took 2.57s and full recovery took 56.26s.

All 57 previous Linux reliability recipe commands were accounted for across three groups. Each group passed locally. The real Docker smoke requires the hosted daemon. The two Vitest shards passed 737 and 750 tests respectively, spanning all 185 files. The two Go shards passed across all 44 packages. The Linux ARM64 run verifies dispatch and coverage of the inventories. Windows runner timing comes from Actions.

Independent lint, tests, database and integration jobs can start together. The five cross-compiles and the browser tests consume a shared frontend build. The required aggregation still covers each producer, consumer and matrix. Assess the scheduling and runner-minute tradeoff from hosted runs, including dependency-sensitive PRs.

The first candidate's Linux reliability groups finished within 3m35s of workflow creation. Backend lint took 6m02s from creation. Its vet step took 137s and staticcheck then took 160s. The next experiment runs the identical vet step as an independent required job. Compare the later of the two lint job completions and their combined runner-minutes. [First candidate run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45095159065)

## Windows recovery cadence after the hosted trial

The full-recovery PR runs reached CI Success in 20m33s and 17m15s, consuming 83.52 and 80.17 unweighted runner-minutes. Splitting vet reduced creation-to-lint completion from 6m02s to 3m16s. The small native Windows fixture took 7s in the first run. Installing the complete dependency tree twice dominated both runs. Seven of the 20 historical PR diffs would have selected that full path. [First run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45095159065) · [Final PR 178 run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45097098156)

Following that measurement, the team chose to keep the complete ARM64 install and recovery nightly and on manual dispatch. Every PR, including dependency changes, still exercises the small native recovery fixture and PowerShell tests. A regression specific to the complete dependency tree can first surface after merge. Measure the five-minute goal from this cadence change's rollout timestamp across 20 distinct green PRs. [Rollout tracking](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)

The first PR run with the approved cadence passed in 5m16s. The Windows ARM64 job completed in 42s, including the 6s native recovery fixture and 3s launcher suite. Backend coverage finished by 4m21s. Backend lint was the last job, finishing at 5m11s after running staticcheck for 155s and golangci-lint for another 138s. The next experiment runs the two analyzers independently and requires both results. [Cadence trial](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45100943351)

With the analyzers running concurrently, golangci-lint finished 1m58s after workflow creation and staticcheck finished at 2m40s. The required gate reported failure at 4m20s. The Windows Go suite found a shutdown race that could leave books pending after an enrichment job stopped. This run counts toward failure detection and runner cost. Only successful gates count toward the green PR latency sample. [Analyzer trial](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45102268527)

The local React loop uses Vitest's dependency-aware watch mode. The hosted workflow uses test sharding and shares the frontend build as a workflow artifact. [Vitest watch mode](https://vitest.dev/guide/features) · [Vitest performance guide](https://vitest.dev/guide/improving-performance) · [GitHub Actions workflow artifacts](https://docs.github.com/en/actions/concepts/workflows-and-actions/workflow-artifacts)
