# Session 344 · Mobile bundle check and preview APK build (M1b)

Focus item M1b (#407) split in two. M1b now bundles the app in CI and
builds the Android preview APK on a GitHub runner. M1c (#410) installs
that APK on an emulator and signs in to a local compose server. The
repo has no test OIDC issuer, so the emulator sign-in needs one, plus an
emulator with a browser for the auth session and Maestro. That would not
fit in this session.

## What changed

- `scripts/check-mobile-bundle.mjs` exports the Android bundle with
  `expo export --source-maps` and reads each bundle's source map through
  the export's `metadata.json`. It fails unless the map lists exactly one
  `node_modules/react/cjs/react.production.js`, and it names every copy it
  finds. A bundle without a source map or an Android bundle also fails.
  The API Contracts job runs it and its tests, and the CI guard requires
  both steps. The preflight runs them when the check, the mobile manifest,
  `app.json`, the Metro or Babel config, or the lockfile changes.
- `.github/workflows/mobile-preview.yml` runs on dispatch and on pull
  requests that change native inputs. It runs `expo prebuild --platform android`
  and then Gradle `:app:assembleRelease` for arm64-v8a and x86_64. It
  uploads the APK as `lit-ledger-android-preview` and writes its size to
  the step summary. Prebuild signs release builds with its generated debug
  keystore, so the APK suits internal installs only, as the `preview`
  profile in `eas.json` intends. No Expo account or secret is involved.

## Measurements

| Check                                                | Before (`4a73ac6`) | After                     |
| ---------------------------------------------------- | ------------------ | ------------------------- |
| CI jobs that bundle the mobile app                   | 0                  | 1 (API Contracts)         |
| React copies in the Android Hermes bundle            | 1 (unchecked)      | 1, checked                |
| Real export with the root React 19.3.1 also required | not checked        | fails, naming both copies |
| Native Android builds                                | none               | 1 preview APK per run     |
| Local bundle check (`npm run check:mobile-bundle`)   | not applicable     | 6.7 s                     |

The first workflow run on PR #411 (head `3e4e420`) built the APK in
31m21s. Gradle ran 508 tasks, prebuild took 1 s, and `npm ci` took 18 s.
The APK holds arm64-v8a and x86_64 and is 53,744,927 bytes. The uploaded
artifact zip is 20,539,317 bytes. In CI the bundle check took 21 s, and
the API Contracts job took 2m50s in total.
[APK run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47559484469/job/145797190382)

The mutation check added `require("../../node_modules/react/index.js")`
to `apps/mobile/index.ts`. The export then held
`/apps/mobile/node_modules/react/cjs/react.production.js` and
`/node_modules/react/cjs/react.production.js`, and the check exited 1.

## Findings that shaped the change

- Metro writes source map `sources` relative to the workspace root, such
  as `/apps/mobile/node_modules/react/...`, so the check matches the
  `node_modules/react/cjs/` suffix rather than an absolute path. A
  package whose name only ends in `react` does not match.
- `expo prebuild --platform android --no-install` on Expo SDK 58 left
  every tracked file unchanged. It generated Gradle 9.4.1, Hermes, the new
  architecture, and four ABIs by default. The workflow limits the build to
  arm64-v8a for phones and x86_64 for the M1c emulator.
- The prebuild template gives no stable Gradle files before the build, so
  the workflow does not cache Gradle. The build took 31 minutes, and the
  gaps between Gradle task lines point at native CMake builds, release
  resource optimization and the lint vital model. Pull requests therefore
  run the build only when native inputs change: the mobile manifest,
  `app.json`, the lockfile or the workflow. JavaScript-only changes are
  covered by the bundle check, which runs the same Metro export that
  Gradle bundles.

## Follow-up

M1c (#410) adds the test OIDC issuer, the emulator job, Maestro and the
signed-in capture. If its emulator run has to build on every mobile pull
request, an x86_64-only build for the emulator or a Gradle build cache
should cut the 31 minutes first.
