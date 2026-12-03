# Session 308 · Check workspace dependencies in CI

A plain `npm update` under npm 12.2.3 installed `minimatch` 10.2.6 under
`@expo/fingerprint` despite the existing root override. The resulting
`npm ci` completed. The web-only `npm run guard:peer-deps --workspace web`
reported zero problems and exited 0. Running the same check from the
workspace root reported the invalid path through the mobile app, Expo,
and fingerprint, and exited 1. npm audit reported three moderate findings
along that chain.
[Workspace refresh #334](https://github.com/Ambiguous-Interactive/lit-ledger/issues/334)

Lint Frontend now runs `npm run guard:workspace-deps` from the repository root
after installing dependencies. It reuses the existing check of non-optional
dependencies and writes the same `web/peer-deps-report.json` artifact. The
web workspace command remains available for web-only installs. The
workflow contract now rejects a web-scoped command, a web working
directory, and an advisory check. The mutation test failed before the
contract was updated and passed afterward.

The root command checks the installed tree even when inherited npm
settings request a global, lockfile-only, shallow, linked-only, or
workspace-filtered view. It uses npm's default root traversal, explicitly
includes development dependencies, and fails when an npmrc still selects a
workspace. Fixtures reported missing workspace, root, and development
dependencies under the affected settings. The guard requests compact npm
JSON to keep an inherited long listing from exhausting the output buffer.
The npm-script path runs the npm CLI through Node. A direct Windows
invocation uses the command interpreter. Runtime checks ran on Linux.

After a clean install of the checked-in lockfile, both commands passed
with zero missing, invalid, and extraneous packages. On the saved lockfile
produced by the plain update, the web command still passed. The new root
command failed with the expected Expo path in the report. The tests used
Node 26.14.0 and npm 12.2.3 on Linux ARM64. All 86 workflow guard tests
and the repository-wide agent workflow checks passed.

The latest published npm remains 12.2.3. A targeted minimatch refresh,
an exact-version fingerprint override, an npm package extension for the
JSX-a11y peer, and a minimatch-major override each reproduced the audit
findings in the broad tree. The upstream registry tarball fix remains
unreleased at the time of testing.
[npm registry bundle fix](https://github.com/npm/cli/pull/9818)

This candidate stays local under the working session's one-PR limit after
[#335](https://github.com/Ambiguous-Interactive/lit-ledger/pull/335). Hosted CI
and the broader lockfile refresh remain pending.
