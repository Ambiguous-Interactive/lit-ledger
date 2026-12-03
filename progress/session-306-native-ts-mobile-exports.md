# Session 306 · Move mobile export analysis to the native compiler

The mobile export checker now uses TypeScript 7.0.2 for project configuration,
syntax, and symbols. Run `npm run check:mobile-unused-exports` from the
repository root to audit the mobile source tree. The root manifest no longer
declares TypeScript 6. The lockfile change removes that declaration and keeps
all installed package versions.

The first native prototype passed the existing fixtures. A new fixture then
showed that the checker was reporting a used export as unused. When an ambient
declaration shadows an import alias, the native checker returns the ambient
symbol while the old checker follows the runtime file. Other fixtures exposed
differences for ambient-only star re-exports, script targets, and the order in
which compiler options are applied. The native API in the installed release
exposes symbol lookup. The mobile workspace's declared TypeScript 6 resolver
continues to supply physical paths using the checker's compiler options.
The native checker supplies external star-export symbols and falls back to the
physical source when the native symbol is absent.
[TypeScript 7 release notes](https://devblogs.microsoft.com/typescript/announcing-typescript-7-0/) ·
[TypeScript migration #124](https://github.com/Ambiguous-Interactive/lit-ledger/issues/124)

The new fixtures cover aliases, ambient declarations, script targets, and
configuration overrides. The checker on main and the final candidate both
passed all 49 fixtures. The candidate also audited the real mobile project.
Two independent rechecks cleared the import and re-export regressions.
On the same Linux ARM64 checkout and Node 26.14.0 install, the real audit's
median wall time was 1.223 seconds on main and 0.548 seconds on the candidate.
Each ran in a separate Node process, with alternating order over four
measured pairs after one warm-up pair. The two versions printed the same
success message.

A clean `npm ci` passed, followed by the web peer guard, the shared-package
build, the native mobile type check, all 37 mobile tests, all 1,639 web tests,
and the online Expo SDK compatibility check. Shared-package type checking,
generated API-client freshness and header tests, API-client generator tests,
the permission matrix and the documented OpenAPI route test passed too.
Repeated short-lived native snapshots occasionally emit `context canceled`
on stderr and exit successfully. A native API probe reproduced the message
independently of the export checker. The real checker completed without
that output.

Expo SDK 58 and the current web ESLint parser still require TypeScript 6.
[Dependabot #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236)
remain open with failed CI. This candidate stays local because
[#335](https://github.com/Ambiguous-Interactive/lit-ledger/pull/335) was the
published PR for the working session. Hosted CI, including Windows where
applicable, remains pending.
