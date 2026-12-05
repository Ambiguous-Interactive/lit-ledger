# Session 343 · Mobile data layer and server compatibility check (M1a)

Focus item M1 (#367) split in two. M1a adds the mobile query layer, the
`GET /api/server-info` compatibility check and `eas.json`. M1b (#407)
proves a preview build signs in to a local compose server. The split
happened because the repo and its visible org secrets have no
`EXPO_TOKEN`, ADR 0011 rules out an Expo account, and the devcontainer
(aarch64, no KVM) has no Android SDK or emulator.

## What changed

- `src/server/compatibility.ts` reads server-info and applies the policy
  in `docs/openapi.yaml`: this app (API version 1) can use a server whose
  `minClientApiVersion` is at most 1 and whose `apiVersion` is at least 1.
  The version range is checked before the rest of the document, so a
  server that has moved on still says "update the app".
- Sign-in runs the check first. After the existing first-admin setup
  check, it stops with a clear message when the server has no OIDC or
  does not allow a native redirect. Before, those
  servers failed later with an HTTP error from `POST /api/auth/oidc/start`.
- `src/data/` holds the query layer. `MobileQueryProvider` keeps one
  TanStack Query cache per server and user, so signing out drops cached
  data. `createSessionApiOptions` adds the bearer token to generated-client
  calls. A 401 for the current token ends the session. A 401 for a token
  that a refresh already replaced is ignored. 4xx answers are not retried.
  Queries refetch once stale when the app returns to the foreground. The
  principal refetches on every return, as review on PR #408 asked, so a
  revoked session is caught even within the 30-second fresh window.
- A session reset now signs out in memory before it clears secure
  storage, so a storage failure cannot keep the app signed in. Session
  writes and clears run through one queue, in call order. A reset's
  clear therefore lands after a refresh write that started before it,
  and never after a later sign-in's write. A reset also bumps a session
  generation, so the refresh installs nothing and schedules no timer.
  Background resets ignore storage failures, because the next launch
  re-validates any token left behind. Sign-out still reports one.
  Review on PR #408 found these gaps (CodeRabbit, then OpenAI on the first
  fix). Each has a provider test that failed first, and bypassing the
  queue fails the refresh-race test.
- The signed-in panel reads the principal through the query layer, so a
  revoked session returns to sign-in when the app is reopened. The layout
  is unchanged.
- `eas.json` defines `development`, `preview` (internal APK) and
  `production` profiles, with `appVersionSource: local`. `development` is
  a debug build, which loads JavaScript from Metro at a host fixed at
  build time. The Android emulator reaches it at 10.0.2.2, a USB device
  through `adb reverse`, and the iOS build targets the simulator, because
  a device build made on another machine would look for Metro there.

## Measurements

| Check                                                                      | Before (`0937e55`) | After                   |
| -------------------------------------------------------------------------- | ------------------ | ----------------------- |
| Mobile vitest                                                              | 39 tests, 7 files  | 82 tests, 10 files      |
| React copies in the Android Hermes bundle                                  | 1                  | 1                       |
| Android Hermes bundle (`expo export`)                                      | 2,049,776 bytes    | 2,168,700 bytes (+5.8%) |
| Tests failing with the 401 hook disconnected and the too-new check removed | not applicable     | 6 of 82                 |

Bundle command, run from `apps/mobile`:

```bash
CI=1 npx expo export --platform android --output-dir "$out" --source-maps
```

The React count reads `node_modules/react/cjs/react.production.js` entries
in the source map's `sources`. Both bundles use only
`apps/mobile/node_modules/react` (19.3.0), although expo-router,
react-native and TanStack Query resolve the workspace root's React 19.3.1
in Node.

## Findings that shaped the change

- Expo's `eas.json` reference says `developmentClient: true` "indicates
  that this build depends on expo-dev-client", and the app-versions page
  calls the remote version source, stored on EAS servers, the recommended
  one. With no Expo account, the development profile is a plain debug
  build and versions stay local, so no native dependency was added. The
  `@expo/eas-json` 28.1.1 Joi schema accepts every key used.
- TanStack Query's React Native guide wires `focusManager` to `AppState`
  and needs no NetInfo for refetch on focus.
- Vitest loaded two Reacts ("Invalid hook call") because the hoisted
  TanStack Query resolved the root React. `apps/mobile/vitest.config.mts`
  dedupes React and inlines TanStack Query, which matches Metro's bundle.
- `npm install` also bumped the shared TanStack Query to 5.108.5. Web
  resolves the same hoisted copy, so the lockfile keeps 5.108.4, and the
  only lockfile change is the mobile manifest.

## Follow-up

CI never bundles the mobile app. M1b (#407) adds the build workflow. Its
first step can run `expo export` and assert one React copy in the bundle.
