# Session 299 · Local frontend install diagnostics

The [workflow extraction issue](https://github.com/Ambiguous-Interactive/lit-ledger/issues/126)
covers making CI logic runnable from the repository. The frontend lint
step now calls `scripts/npm-ci-with-diagnostics.sh`.

The original inline command was characterized with test npm and tee
executables. With an Actions summary path, successful npm and tee exited 0,
a failed npm exited 42, and a failed tee took precedence with exit 17.
Without a summary path, a successful install produced both diagnostic
files and then exited 1 when it tried to append to an empty path.

The extracted script preserves the Actions exit codes, summary text and
artifact paths. The local case now exits 0 and still writes both files. A
parsed workflow test checks that the frontend job calls the script and a
set of shell fixtures checks the five exit combinations.

```bash
bash scripts/npm-ci-with-diagnostics.sh
node --test --test-name-pattern='frontend (CI runs|npm install diagnostics)' scripts/check-ci-workflow-guards.test.mjs
```

Ran the standalone command with npm 12.2.3 and no Actions summary in an
isolated copy. It installed all workspaces, wrote both files, and recorded
exit 0 for npm and tee.
