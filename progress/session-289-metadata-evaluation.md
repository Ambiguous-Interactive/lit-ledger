# Session 289 · Metadata evaluation and dependency refresh

The checkout matched GitHub's `main` at `9eee803c51c3`, which passed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46794671586/job/143171123094).
The two open dependency PRs failed the required check on their current heads.
[PR #203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46783451241/job/143131121309)
also changes the mobile React pair.
[PR #236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46792404956/job/143161110666)
replaces the web TypeScript 6 JavaScript API with the TypeScript 7 package.
The earlier local dependency branch and stash content are represented by
#177, #202, and #307. The original local refs are available for comparison.

## Metadata-matching evaluation

After a clean npm installation, the documented command failed with
`ERR_MODULE_NOT_FOUND` for `@playwright/test`. The package was installed under
`web/node_modules`, outside Node's search path for a script under `scripts/`.
An isolated Node resolver hook pointed the original command at the web
workspace to capture a reference report with the original transpiler.

The evaluator now resolves Playwright from the web workspace and uses Node's
[type stripping](https://nodejs.org/api/module.html#modulestriptypescripttypescode-options)
for the browser module. The picker already uses erasable syntax and imports
its types with `import type`. This removes one JavaScript compiler API
consumer from [#124](https://github.com/Ambiguous-Interactive/lit-ledger/issues/124).

```bash
npm ci --workspaces --include-workspace-root
npm exec --workspace web -- playwright install chromium
node scripts/evaluate-metadata-matching.mjs > /tmp/metadata-matching-evaluation.json
```

The command worked with the committed lockfile layout on Node 26.14.0 and
Go 1.27.4. Its JSON matched the reference byte for byte, with SHA-256
`fccaea718d00acfa39acd0bfe0d58e21160ce4325d8f5c688f97662982d8147f`.
Node's experimental API warning went to stderr. The same report also ran
with TypeScript package imports disabled for the evaluator process.

## Dependency check

- Updated the web test dependency `@testing-library/user-event` to 14.6.14.
  The registry integrity matched the lockfile. A clean install, 1,636 web
  tests, 37 mobile tests, workspace builds and type checks, web lint, and
  the npm audit passed.
- The direct npm scan still shows the TypeScript 6 API declarations and
  Expo's mobile React 19.3.0 pair. Expo's version check passed. Remaining
  API consumers are tracked in #124, mobile React in #318, and npm 12
  platform qualification in #317.
- The Go module proxy reported no available updates to the direct Go
  requirements. The modules with an available update in the broader graph
  did not supply packages to the Linux build and test dependency list.
  `go mod tidy -diff` was empty on Go 1.27.4.
- The `setup-node` major tag still resolved to 7.1.0 after the immutable
  [7.2.0 release](https://github.com/actions/setup-node/releases/tag/v7.2.0).
  The workflow references now select 7.2.0 explicitly. They retain the
  Node.js 26 selection and existing cache settings. The Calibre, Ollama,
  and Grafana Compose tags matched the digests of their upstream `latest`
  container images.

The Windows release and registry workflow has a successful native startup
check on main. GitHub reports zero published releases, so the actual
download and registry URLs still depend on the tagged release tracked in
#311. The Linux SQLite fixture experiment is recorded in #316. Its mixed
full-package timings leave the hosted Windows comparison open.
