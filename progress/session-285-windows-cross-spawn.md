# Session 285 · Windows development dependency

[CI Success on main](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46747972820/job/143007296953)
passed at `35230650d0863798248217389ca4a9e45189f874`. GitHub confirmed that
the local base matched main and listed two open PRs, both ready for review.
[PR #203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46577512643/job/142406206976)
and [PR #236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46577341032)
failed `CI Success` and propose TypeScript 7.0.2 where the root and web lint
manifests still use 6.0.3. The prior devcontainer work is merged in
[PR #307](https://github.com/Ambiguous-Interactive/lit-ledger/pull/307).
The original stash remains available.

For [issue #305](https://github.com/Ambiguous-Interactive/lit-ledger/issues/305),
`npm ls cross-spawn --omit=dev` initially reported 7.0.6 for both Expo CLI
dependency paths, and `npm audit --omit=dev` failed with one critical advisory.
The [upstream advisory](https://github.com/advisories/GHSA-ghv9-86vm-4v8m)
identifies 7.1.0 as the first patched 7.x release. The existing ranges admit
7.1.2, so the lockfile changes only that package's version, URL, and integrity.

After `npm ci`, both paths reported 7.1.2 and the same audit reported zero
vulnerabilities. Shared-package and mobile type checks and all 37 mobile tests
passed. The web build, frontend artifact verification, and Vite smoke check
passed. The PowerShell launcher suite passed on Linux, including its
Windows routing contracts. Its native Windows cases require the hosted
Windows launcher lane.
