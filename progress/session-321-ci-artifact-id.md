# Session 321 · Validate artifact IDs before downloading in CI

The checkout started at `68acd6cafa2f6e68a40c71ed974b657f5b88e8f9`.
GitHub confirmed main was current, all 35 CI jobs passed, and there were no
open pull requests. [Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47265985181/job/144818933660)

The Windows ARM64 release smoke test and the frontend asset consumers now
share one checkout action. It validates the same artifact ID the next step
passes to the download action. It rejects missing IDs, whitespace, lists, and
integers that JavaScript cannot represent safely.
[Workflow extraction #126](https://github.com/Ambiguous-Interactive/lit-ledger/issues/126)

```bash
node --test --test-name-pattern='downloads verify|artifact ID validation' scripts/check-ci-workflow-guards.test.mjs
```

Before the change, PowerShell returned `True` for `"31\n"` against the
Windows step's pattern because .NET's `$` can match before the final newline.
The new wiring regression failed against the two old inline checks. A second
regression first accepted `9007199254740993`, which the pinned download action
would round when parsing it. The shared action now rejects both values and
accepts `31` and the largest safe integer. The same two tests pass with the
new wiring and validator.
[.NET Regex anchors](https://learn.microsoft.com/en-us/dotnet/standard/base-types/anchors-in-regular-expressions) ·
[Artifact ID parser](https://github.com/actions/download-artifact/blob/9000827ccba6bdab643e8b6fd33ac0654aef8333/src/download-artifact.ts#L105-L126)

The npm registry still lists npm 12.2.3, Expo 58.1.1, and React 19.3.1 as
latest. The SDK 58 version matrix still requires React 19.3.0 and the
TypeScript 6.0 API for the mobile app.
[Expo SDK validation](https://docs.expo.dev/more/expo-cli/#version-validation)
