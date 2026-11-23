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

## Subsecond follow-up

A disposable checkout of `245ef93` on Linux ARM64 used Go 1.27.4, Node 22.23.2 and Vitest 5.1.1 with installed dependencies. Each row uses ten red/green pairs and a distinct file revision for every save. Timing starts before the write and ends at the expected verdict. Vitest stays open after its first successful run. The React source edit changes the no-session boot path, and the Go path source edit changes the public normalization result. The other rows edit test assertions. The experiment verifies each expected failure and successful recovery.

| Check                                                  | Median | Nearest-rank p95 | Maximum |
| ------------------------------------------------------ | -----: | ---------------: | ------: |
| Go path test, source edit                              | 0.205s |           0.393s |  0.445s |
| Go path test, assertion edit                           | 0.185s |           0.234s |  0.273s |
| All 74 workflow guard tests                            | 0.258s |           0.287s |  0.320s |
| One React auth test in watch mode, source edit         | 0.735s |           0.933s |  0.965s |
| One React auth test in watch mode, assertion edit      | 0.665s |           0.762s |  0.772s |
| All 20 React auth tests in watch mode                  | 2.113s |           2.431s |  2.518s |
| SQLite migration test                                  | 2.556s |           2.952s |  3.605s |
| SQLite migration test with `-vet=off`                  | 2.235s |           2.351s |  2.798s |
| SQLite migration test with `-vet=off -ldflags='-s -w'` | 2.287s |           2.687s |  3.196s |

The SQLite test body took about 50ms on a sampled run. The full-package invocation still exceeded one second with vet disabled and with stripped debug symbols. The React command selects one test in the existing environment, using Vitest's watch mode to reuse transformed modules. Drop the name filter for the full file. [Vitest performance guide](https://vitest.dev/guide/improving-performance) · [Go test flags](https://pkg.go.dev/cmd/go#hdr-Testing_flags)

The implementation uses Go's named-file invocation for the self-contained SQLite smoke test. The Go command still compiles the production database package with the current embedded SQL and executes the test against a fresh SQLite database. The normal database package suite also discovers it. The web test script explicitly passes `--watch`. Before the change, the npm command in a non-interactive session executed once and exited. The installed npm script now watches and picks up source changes in that session. [Go named-file mode](https://pkg.go.dev/cmd/go#hdr-Compile_packages_and_dependencies)

| Implemented command and edit                       | Median | Nearest-rank p95 | Maximum |
| -------------------------------------------------- | -----: | ---------------: | ------: |
| SQLite smoke test, assertion edit                  | 0.421s |           0.499s |  0.575s |
| SQLite smoke test, embedded migration SQL edit     | 0.865s |           0.957s |  0.961s |
| npm watch, one React auth test after a source edit | 0.595s |           0.710s |  1.125s |

Each implementation sample comprised ten red/green pairs. The SQL red edit added a statement that queried a missing table, and the green edit restored valid SQL. Each save used a fresh revision to avoid reusing a compiled build for the same SQL. An earlier pilot of the named-file SQL loop measured 1.247s p95. The migration edit and React watch samples show how close these tasks are to the one-second budget.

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
