# Session 307 · Consolidate the web ESLint installation

On main at `dced308`, `npm update --package-lock-only` exited with
`ERESOLVE`. The web workspace requires ESLint 10, and the latest published
`eslint-plugin-jsx-a11y`, 6.10.2, declares peer support through ESLint 9.
`npm ci` succeeds on main by installing ESLint 9 for the plugin peers and
ESLint 10 for the web lint CLI. A targeted `npm update --package-lock-only
eslint` succeeds on main and leaves both versions installed.
[Workspace refresh #334](https://github.com/Ambiguous-Interactive/lit-ledger/issues/334) ·
[Upstream plugin support](https://github.com/jsx-eslint/eslint-plugin-jsx-a11y/issues/1075)

The root override applies to the published plugin's exact version. Web lint
already runs the plugin under ESLint 10. Remove the override when the
installed plugin release declares ESLint 10 support. With the override, run
`npm update --package-lock-only eslint` to reproduce the lockfile. The result
has one ESLint installation, 10.16.0, and 22 fewer lockfile entries. It adds
no dependency versions to the existing version set. A clean `npm ci` passed.
The ESLint major guard and peer guard passed with zero mismatches, missing
packages, invalid peers, or extraneous packages. The full web lint passed.
A before-and-after JSX probe reported the same errors for all five enabled
accessibility rules and accepted the corrected JSX.

The scoped override also lets the unrestricted refresh get past the ESLint
peer conflict. On npm 12.2.3, lockfile-only mode then rejects Tailwind's
registry-hosted bundled WASM dependency with `EALLOWREMOTE`. npm merged
the upstream fix on December 1, 2026. The installed release still reproduces
the error.
[npm registry bundle fix](https://github.com/npm/cli/pull/9818)

Plain `npm update` completed during the experiment and grew the lockfile from
1,142 to 1,410 entries. It reintroduced `minimatch` 10.2.6 under
`@expo/fingerprint`, despite the existing override, and npm reported three
moderate findings in the resulting tree. That was the only new version in
the broad refresh. Retrying with `npm update --prefer-dedupe` kept the same
three findings. The targeted lockfile passed npm audit with zero findings.
Linux ARM64 glibc and musl dependency selection both passed a clean install
and the peer guards. The production web build, online Expo SDK check,
shared-package build, mobile type check, mobile unused-export check, and
all 1,639 web and 37 mobile tests passed.

The candidate stays local under the one-PR working-session limit after
[#335](https://github.com/Ambiguous-Interactive/lit-ledger/pull/335). Hosted CI
and a full refresh that preserves the audited dependency tree remain pending.
