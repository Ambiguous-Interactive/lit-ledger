# Session 346 · Preview APK signs in on an Android emulator (M1d)

Focus item M1d (#412). The `Mobile E2E` workflow now installs an x86_64
release APK on an Android emulator and signs it in to the M1c compose
stack through the test issuer. Two app defects blocked that sign-in, and
both are fixed.

## What changed

- `android-emulator-sign-in` in `.github/workflows/mobile-e2e.yml` runs on
  `ubuntu-latest` with KVM. It frees disk with
  `endersonmenezes/free-disk-space` (v4.1.1, pinned by commit) and builds an
  x86_64-only APK. It caches the APK itself, keyed on `apps/mobile/**`
  without `maestro/`, both workspace packages, the root manifests and
  `.npmrc`. It starts the stack and runs the M1c spec to link the reader on
  the web. It then boots an API 34 Google APIs emulator and runs
  `apps/mobile/maestro/emulator-sign-in.sh` with Maestro 2.13.0
  (SHA-256 checked). The workflow now also runs on pull requests that change
  `apps/mobile/**`.
- `apps/mobile/plugins/withLoopbackCleartext.js` writes a network security
  config to the release source set. It permits cleartext only to
  `localhost` and `127.0.0.1`, which `normalizeServerBaseUrl` already
  accepts over HTTP. Android refuses cleartext to every host by default, so
  the release APK could not reach `http://localhost:8080`. Debug builds
  keep the blanket permission prebuild gives them for Metro, because a
  config in the main source set would replace it.
- `completeOidcSignIn` runs once per OIDC state through `createKeyedOnce`
  (`apps/mobile/src/auth/keyedOnce.ts`). Android hands the
  `litledger:///auth/callback` redirect both to `openAuthSessionAsync` on the
  sign-in screen and to the expo-router `/auth/callback` route, and each
  completed the sign-in. The server would see a second callback for a
  spent code, and one screen would show an error. Concurrent and later
  callers now share the first result. A failure frees the state for a
  retry.
- A dismissed auth session no longer clears its handoff, because Android
  can report the dismissal before it delivers the redirect. The next
  sign-in clears the handoff an abandoned attempt left.
- The server URL field has `testID="server-url"`.
- The workflow also runs when `packages/api-client/**` or
  `packages/domain/**` change, since the APK bundles both.

## Measurements

| Check                                         | Before (`bbb47d0`) | After                    |
| --------------------------------------------- | ------------------ | ------------------------ |
| Emulator sign-in runs                         | none               | `Mobile E2E`, every run  |
| x86_64 APK build, cold                        | not built          | 1007s and 1287s          |
| Two-ABI preview build (#411), for comparison  | 1881s and 1133s    | unchanged                |
| APK size                                      | 53,744,927 (2 ABI) | 30,675,483 (x86_64)      |
| Emulator job, cold / with the APK cached      | no job             | 25m26s / 10m14s          |
| Emulator uptime when the script started       | not applicable     | 66.6s, 75.0s, 75.2s      |
| Maestro sign-in flow                          | not applicable     | 1m17s cold, 2m13s cached |
| Free disk after cleanup / after the APK build | not measured       | 30G / 26G                |

Dropping arm64-v8a saved little: the x86_64 build took 1007s and 1287s,
within the range of the two-ABI build. The APK cache is what cuts the
time, from 25m26s to 10m14s. Pull request runs reuse the APK while its
inputs are unchanged. Other pull requests reuse it only once a run on
`main` saves it, and the weekly schedule does that.

Runs:
[dispatched, passed](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47603594539/job/145937119520)
· [pull request with the cached APK, passed](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47604800409/job/145940884688)

## Findings

- While the repository is private, `ubuntu-latest` has two vCPUs and KVM
  accepts two emulator cores. The second run asked for four. A "Process
  system isn't responding" dialog then covered the app, and Maestro's first
  assertion failed. The dispatched run had the same setting and passed, so
  the dialog is intermittent. The job now uses two cores, the script sets
  `hide_error_dialogs`, and the flow taps **Wait** if a dialog still shows.
- The first run built the APK, then failed to install the emulator with
  "No space left on device". The Gradle project and cache are deleted once
  the APK is copied.
- The API 34 Google APIs image ships Chrome 113. It served the auth session
  with no first-run screen, after the script wrote Chrome's command-line
  flags and set Chrome as the debug app.
- The double completion was found by reading `expo-web-browser` 58.1.0 and
  the routes. A provider test in `MobileQueryProvider.test.tsx` completes
  one sign-in from two callers and expects one server callback. Without
  `createKeyedOnce` it sees two.
- Android also races "app became active" against the redirect event. If
  the first wins, the sign-in screen got `dismiss` and cleared the pending
  handoff that the route needed. The OpenAI review flagged it on PR #414.
  The sign-in screen now leaves the handoff in place, and the next sign-in
  clears the one an abandoned attempt left. A provider test covers that
  clean-up and failed before the change. `cancelOidcSignIn` is gone. In
  every emulator run the redirect won the race.

## Follow-up

- CI1 (#314) is next in the Focus queue, by owner decision in this session.
  The plan to cut CI spend had been left out of the queue when ADR 0011
  reordered the work. This job adds about 10 to 25 Linux minutes to pull
  requests that touch the app or the sign-in paths. Every push to a pull
  request that changes `app.json` also reruns the two-ABI preview build.
- O4 (#369) changes the app id, so `appId` in
  `apps/mobile/maestro/sign-in.yaml` changes with it.
