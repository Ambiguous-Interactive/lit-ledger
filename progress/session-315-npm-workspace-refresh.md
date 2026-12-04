# Session 315 · Refresh npm workspace dependencies with strict peers

The branch started at `42fdf519080f3a37c804c4716aa94d2df9dd2bbd`.
GitHub confirmed that revision was main and all 35 required CI jobs passed.
[Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47230841745/job/144702549034)

## Strict workspace updates

`npm update --strict-peer-deps` on a clean fixture with Node 26.14.0 and
npm 12.2.3 installed minimatch 10.2.6 beneath `@expo/fingerprint`. This
violated the workspace's override. `npm ls --all` failed and npm audit
reported three moderate findings.

Scoping the same override to `expo > @expo/fingerprint` made the full
refresh, dependency tree check, and audit pass. A later refresh picked up
enhanced-resolve 5.27.2 under Tailwind and otherwise preserved the resolved
versions. A targeted npm update applied that release while keeping the
tracked lockfile's compact layout. The README documents the
working command. Both the compact and fully refreshed lockfiles still
reproduce npm 12.2.3's bundled registry tarball failure when using
`--package-lock-only`. The fix is merged upstream and has yet to appear
in npm's stable release.
[Workspace refresh #334](https://github.com/Ambiguous-Interactive/lit-ledger/issues/334) ·
[npm fix #9818](https://github.com/npm/cli/pull/9818) ·
[enhanced-resolve 5.27.2](https://registry.npmjs.org/enhanced-resolve/5.27.2)

The web workspace no longer declares a separate TypeScript compiler.
Its build and type checks already use the root native TypeScript 7.0.2
compiler. The installed TypeScript ESLint peer still resolves 6.0.3 in a
web-scoped install. Expo SDK 58 continues to require the mobile React pair
at 19.3.0 and the TypeScript API at 6.0.3.
[TypeScript rollout #124](https://github.com/Ambiguous-Interactive/lit-ledger/issues/124) ·
[Expo version validation](https://docs.expo.dev/more/expo-cli/#version-validation)

The compact lockfile passed strict clean installation, the full dependency
tree and audit checks, web lint, web and mobile type checking, and all
1,650 web tests. The Linux ARM64 install also passed with musl dependency
selection. The production web assets were byte-identical to the previous
main build. Expo's live SDK compatibility check passed. The current npm
registry reports only the three Expo-pinned mobile packages as outdated
direct workspace dependencies.

## Native mobile exports

Expo's `export --platform all` attempted to bundle the web target and
failed to resolve `react-native-web`. The mobile app now declares its two
native targets. The same export command produced Android and iOS Hermes
bundles in the compact-lockfile fixture and the working checkout. The
export manifest listed both targets. All 39 mobile tests passed, including
the regression check of the configured native platforms.

```bash
npm exec --workspace @lit-ledger/mobile -- expo export --max-workers 2 --platform all --output-dir dist
```

## Dependabot update groups

The root npm updater previously had one PR slot, which the Expo-incompatible
bundle occupied. The new contract failed against that configuration.
It passes with two slots and an Expo SDK group ordered ahead of the catch-all
group. Expo, React Native, React, and TypeScript proposals can be evaluated
together while unrelated npm updates can use the second slot. The contract
checks both classifications against the parsed configuration. Putting the
catch-all group first made the contract fail for Expo again. The next
scheduled Dependabot run will exercise the revised grouping.
[Dependabot grouping rules](https://docs.github.com/en/code-security/reference/supply-chain-security/dependabot-options-reference#groups)
