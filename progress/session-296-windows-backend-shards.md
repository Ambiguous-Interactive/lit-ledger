# Session 296 · Windows backend shard balance

GitHub's `main` and the local checkout both pointed to `a5f9c3154b9f`.
The hosted [CI Success check](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46822497418/job/143262460612)
passed. The two open dependency PRs both failed the required check on their
current heads. [#203](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46816373291/job/143241402454)
updates the TypeScript package and the Expo React pair.
[#236](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46816226038/job/143240635611)
updates the web TypeScript package. The GOAL.md and GitHub MCP stashes are
represented by #202 and #307 respectively. The old dependency branch has
been superseded by subsequent refreshes.

## Windows backend

The first Windows job took 413 seconds on the main run. Services took
312.303 seconds and API took 100.546 seconds on that runner. The second
Windows job took 206 seconds, including 112.039 seconds for the database
package. Packages can run concurrently, so their elapsed times cannot be
added to predict a job's duration.
[First shard](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46822497418/job/143259427998) ·
[Second shard](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46822497418/job/143259428234)

Give services its own runner. Move API to the second shard and retain the
same two-job matrix. The updated partition contract failed with API and
services assigned to the first shard. It passed after the move and still
checks that both Windows shards together run all 46 packages exactly once.
On the first hosted PR revision `30051717b1b6`, the first shard finished in
296 seconds and the second in 235 seconds. Services took 206.057 seconds,
API took 116.695 seconds, and the database package took 109.619 seconds.
The first shard was 117 seconds faster than on the main run above. The
second took 29 seconds longer. This is one comparison for
[#179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179).
[PR first shard](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46826933081/job/143274208035) ·
[PR second shard](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46826933081/job/143274207990)

## Dependencies

The npm registry reported Lucide React 1.86.0 as the only available direct
npm update within the existing workspace constraints. Refreshed the lockfile
at that version with npm 12.2.3. Expo SDK 58.1.0 still expects React and React
DOM 19.3.0 on mobile (#318). All workspace type checks already run TypeScript
7.0.2, while the ESLint integration still requires the TypeScript 6 API.
The `typescript-eslint` 8.74.0 peer range is `>=4.8.4 <6.1.0` (#124).
The Go module proxy reported no newer direct requirements. None of the
modules with available upgrades supplied a package in the Linux FTS5 test
dependency graph. `go mod tidy -diff` was empty on Go 1.27.4.

The clean install, workspace builds and type checks, web lint, 1,639 web
tests, and 37 mobile tests passed. Expo validated the installed mobile
versions. npm audit reported zero findings. Lucide rendered 90 of the 92
named imports identically in both versions. The Inbox and Database icons
have comparable screenshots in [the PR](https://github.com/Ambiguous-Interactive/lit-ledger/pull/326).
The Calibre, Ollama, and Grafana image pins matched their registries' latest
digests, and both devcontainer feature locks matched their selected major
tags. A full lockfile refresh in an isolated checkout hit the ESLint 10
peer constraint of `eslint-plugin-jsx-a11y`. A targeted refresh of five
transitive packages left the lockfile unchanged.
