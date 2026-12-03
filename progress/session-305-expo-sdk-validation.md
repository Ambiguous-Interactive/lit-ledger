# Session 305 · Verify the installed mobile SDK dependencies

The API Contracts check ran Expo offline on `dced308cecc1`. Its local
dependency map omits TypeScript, while Expo's published SDK 58 matrix
expects `~6.0.3`. In a disposable install, the mobile-only 7.0.2
candidate passed the offline check, all 37 mobile tests, the unused export
check, and the iOS and Android bundle exports. Expo's online check exited
1 and reported the installed TypeScript version and expected range.
[Issue #336](https://github.com/Ambiguous-Interactive/lit-ledger/issues/336) ·
[Expo SDK versions](https://api.expo.dev/v2/versions)

The candidate CI step runs the installed Expo CLI's noninteractive JSON
check and requests current matrix data. Expo can report a successful
verdict after falling back to its bundled map. The checkout command
reports that condition separately from an out-of-range dependency.
It bounds the CLI invocation to 45 seconds.
The checkout command also reads Expo's structured SDK events from a
separate pipe. Expo can return a successful verdict if the remote response
omits the requested SDK or only lets it check part of the dependency set.
The check requires evidence of coverage for TypeScript and the React,
React DOM, and React Native runtime packages.
The CLI event reports package names even when a corresponding range is
null. The checkout command reads the published matrix and compares the
installed TypeScript version with its range using semver 7.8.6. This
also catches a mismatch when the two requests receive different data.
The extra request has a 10-second timeout.

```bash
npm ci
node scripts/check-expo-sdk-dependencies.mjs
```

The command exited 0 on the clean baseline and 1 for the TypeScript 7.0.2
and React 19.3.1 candidates. The fixtures cover compatible versions,
mismatches, bundled fallback, missing and partial SDK rows, an empty
TypeScript range, a failed request, and missing validation diagnostics.
The workflow test verifies that the check runs after install and before
mobile typechecking.
The final lockfile installed semver 7.8.6 and passed web lint, all 1,639
web tests, mobile typechecking, and all 37 mobile tests on Linux ARM64.

The candidate is local. Hosted verification is pending.
