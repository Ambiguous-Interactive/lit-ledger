# Session 208 · Dependency refresh

The starting `main` commit passed `CI Success`. The open Dependabot proposals
overlapped with the dependency refresh in PR #174. The current Calibre 9.19.0,
Ollama 0.40.17, Grafana LGTM 0.41.1, and Go devcontainer
`2.3.7-1.27-bookworm` pins all supersede those in PRs #144 and #158. The image
mirror, Docker Hub reachability, and devcontainer contracts passed. Both PRs
were closed as superseded.

PR #176 failed `npm ci` because its manifest and lockfile disagreed. PR #177
failed the dependency guard, mobile export analysis, and web test-source type
checking after replacing the TypeScript 6 JavaScript API with TypeScript 7.
The web build already uses the TypeScript 7 native compiler. Root tools and web
lint and AST tests still use TypeScript 6.0.3, which is the latest release on
that line and satisfies typescript-eslint's `<6.1.0` peer range. PR #176 was
closed after verifying that both web type checks pass with TypeScript 7.0.2.
Expo SDK 58 and the React Native 0.88.1 renderer pin mobile React to 19.3.0.
Web React and React DOM already use 19.3.1. `expo install --check` expects the
mobile `typescript` package on 6.0.3, so mobile also uses the native alias
for its TypeScript 7 type checks.

The refresh moves mobile type checking to 7.0.2, updates Lucide React to
1.78.0, and updates eight indirect Go modules. A targeted npm update also
refreshes transitive lockfile entries within the ranges set by their parents.
The Go import check now recommends the same `goimports` version as CI.
SQLite 1.63.0 documents an exact `modernc.org/libc` version requirement, so
its support modules follow the versions selected by upstream.

A clean workspace install with Node 26 and npm 11.20.0 passed. The mobile
type check, export guard and its 44 tests, 37 mobile tests, and frontend peer
guard also passed. The frontend production build and all 1,488 web tests
passed. `make check-vuln` found zero called vulnerabilities.
