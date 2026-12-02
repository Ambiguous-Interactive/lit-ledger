# Session 300 · Expo dependency compatibility in CI

The API Contracts job now checks the installed mobile dependencies against
the version map bundled with Expo. The check runs offline after `npm ci`
and before mobile typechecking. It reports mismatches without installing
packages or changing the lockfile.

```bash
CI=1 EXPO_OFFLINE=1 npm exec --offline --workspace @lit-ledger/mobile -- expo install --check
```

With Expo 58.1.0 and the declared React and React DOM 19.3.0 pair, the
command exited 0. In an isolated install with only the mobile React pair
updated to 19.3.1, the same command exited 1 and identified both mismatches.
This gives dependency PRs an SDK compatibility check even when mobile
typechecking succeeds. The test for the required workflow step failed
before adding it and passed afterward.

[Expo CLI dependency validation](https://docs.expo.dev/more/expo-cli/#version-validation) ·
[Mobile React upgrade](https://github.com/Ambiguous-Interactive/lit-ledger/issues/318)
