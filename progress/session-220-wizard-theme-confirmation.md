# Session 220 — Setup wizard theme confirmation

Main was at `a2712cd` with
[CI Success green](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45345100936/job/138279801483).
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
was the only open PR. Its head `91e57b3` still failed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500).
The current manifests use TypeScript 6.0.3, with React and React DOM 19.3.1 on
web and 19.3.0 on mobile.

[Issue #209](https://github.com/Ambiguous-Interactive/lit-ledger/issues/209)
reported that a delayed theme save could advance the wizard after the user
selected another preset. Run the focused tests with

```bash
npm test --workspace web -- src/pages/__tests__/SetupWizard.test.tsx -t 'allows retry after a|does not let delayed Theme success|retains the submitted theme'
```

Before the fix, the Paper button could still be activated while Warm was
saving, and the save button could be pressed again during the success
transition. After the fix, the submitted preset stays selected while the
wizard waits. Back remains available. An HTTP 503 or a response containing a
different palette leaves the wizard on the theme step and announces an error.
The user can select Paper, save again, and see Paper selected after reloading.

The config PUT handler returns a read of the stored value after writing.
The wizard compares that value with its submission before completing the step.
Its mutation shares the Settings theme key, so the UI can see outstanding
saves across remounts. PR review found that reopening the step could still
lose the submitted choice and a later failure. The new regression cases
showed Paper selected again while Warm was saving. The reopened step now
reads the pending or failed wizard submission from the mutation cache. Both
cases keep Warm selected, and the failing case announces the error and retries
Warm successfully.
