# Session 332 · Share the nightly backend race runner

Main at `ad68381ea3081757696279a5092bb5da0ada453d` passed all 35 jobs
and the ruleset drift check. The CI maintainability work contributes to [#126](https://github.com/Ambiguous-Interactive/lit-ledger/issues/126).
[Starting CI gate](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47408392465/job/145308295915)

Run the nightly backend checks locally with the same script the workflow uses.

```bash
bash scripts/run-backend-ci-tests.sh race
```

The script selects the full tracked backend package inventory, enables CGO,
and runs the shuffled FTS5 suite with the race detector and a 50-minute
per-package timeout. The required PR workflow still uses its shard and
coverage modes.

The baseline workflow guard suite passed all 99 tests. With checks for the
new entry point added, three tests failed before the extraction and all 99
passed afterward. A recording Go shim ran both the old inline step and the
new script against the same checkout. Both passed exactly the same
arguments and CGO setting for all 46 targets, and both returned the shim's
exit status of 17.
