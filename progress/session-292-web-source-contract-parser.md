# Session 292 · Web source contract parser

Part of [the TypeScript 7 migration](https://github.com/Ambiguous-Interactive/lit-ledger/issues/124).
The three web source contracts inspect TypeScript syntax without resolving
symbols. They now parse through [`rolldown/utils`](https://rolldown.rs/reference/Function.parseSync).
Vite 8.4.1 already uses Rolldown 1.3.4. A clean npm 12.2.3 install resolved one
copy and reported no audit findings.

The contract tests exercise library ID casing, outside pointer dismissal, and
explicit theme appearance. The characterization covers source locations with
Unicode and JSX, shorthand properties, quoted wire keys and methods, optional
and wrapped callbacks, private methods, and explicit `undefined` through
TypeScript expression wrappers.

```bash
npm -w web exec -- vitest run src/__tests__/library-id-naming.contract.test.ts src/__tests__/outside-dismiss.contract.test.ts src/__tests__/theme-application.contract.test.ts
npm run typecheck:test --workspace web
npm run lint --workspace web
npm test --workspace web
npm run build:packages
npm run build --workspace web
```

The focused contracts and source sweeps passed with both parsers on Linux
ARM64 with Node 26.14.0. The web test type check, lint and peer guards, all
1,639 unit tests, and 52 Chromium journeys passed, including three against
a freshly built Go server with SQLite. The production output matched main
byte for byte.

The mobile unused-exports checker still requires the TypeScript 6 compiler
API for symbol resolution. The
[typescript-eslint parser](https://typescript-eslint.io/users/dependency-versions/#typescript)
also requires a supported TypeScript version below 6.1. Web, mobile, and
shared package builds continue to run the TypeScript 7.0.2 compiler.
