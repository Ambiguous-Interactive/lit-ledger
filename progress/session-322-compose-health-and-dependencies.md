# Session 322 · Check Compose health from inside the app container

The session started at `0e01b4594f3440fc33b15c7aa76b5597e67111e9`.
GitHub showed no open pull requests and all 35 main CI jobs passed.
[Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47270293384/job/144833533252)

## Compose integration

Run the required CI check from a disposable Docker host and checkout.

```sh
RUN_DOCKER_INTEGRATION=1 bash scripts/run-supervisor-compose-ci.sh
```

The command refuses to start without explicit opt-in, a Compose plugin, and a
reachable Docker daemon. The test waits for the app's `/api/health` and for
the supervisor's `/health` over the shared socket. Both requests run under
the app container's configured user, bypass proxies, and require HTTP 200.

In an isolated fixture, the app's curl failed while a host Unix socket
returned HTTP 200. The old test passed by using that host socket. The revised
test failed with the app curl error and never opened the host socket. When
the app returned HTTP 302 once and then both container requests returned
HTTP 200, the revised test passed. All 96 workflow guard tests passed.
[Workflow extraction #126](https://github.com/Ambiguous-Interactive/lit-ledger/issues/126)

## Dependency refresh

- The app and supervisor runtime stages, three dependency initialization
  services, and the development ownership-repair helper use Alpine 3.25.
  Docker Hub lists active AMD64 and ARM64 images. All 15 dependency-state
  tests, 49 non-Docker development-dependency tests, and the socket and GID
  contracts passed. In disposable ARM64 Alpine 3.24 and 3.25 root filesystems,
  the real server and supervisor returned HTTP 200 as separate unprivileged
  users. The app user needed membership in the runtime group to reach the
  supervisor socket, which retained mode `0660`. The fixture used a stub Docker
  ping endpoint. The hosted Compose job exercises AMD64, and a native ARM64
  Compose run remains to be verified.
  [Alpine upgrade #348](https://github.com/Ambiguous-Interactive/lit-ledger/issues/348)
- Ollama 0.40.21 is Docker Hub's current default image for AMD64 and ARM64.
  The supervised and standalone pins moved together, and `make check-dep-images`
  and the pin and supervisor contracts passed.
  [Ollama release](https://github.com/ollama/ollama/releases/tag/v0.40.21)
- A clean npm 12.2.3 refresh found one new resolved name/version pair,
  `electron-to-chromium` 1.5.501. The compact lockfile passed `npm ci
--strict-peer-deps`, `npm ls --all`, the workspace peer guard, audit, live
  Expo validation, web lint, 1,650 web tests, and 39 mobile tests. The mobile
  React pair and TypeScript API remain within Expo SDK 58's compatibility matrix.
  [Expo validation](https://docs.expo.dev/more/expo-cli/#version-validation)
- GoReleaser 2.20.4 replaces 2.20.3 in both snapshot and release jobs. With
  identical inputs, both tools built all six release archives. The executable
  hashes matched, and both Windows ZIPs passed checksum and architecture
  verification. The release publish path still needs a tagged run.
  [GoReleaser release](https://github.com/goreleaser/goreleaser/releases/tag/v2.20.4) ·
  [Windows publishing #311](https://github.com/Ambiguous-Interactive/lit-ledger/issues/311)

The Go proxy reported no updates for the explicit module requirements or for
modules reached by the FTS5 build and test graphs on the six release targets.
The pinned Go toolchain, public workflow actions, development container
features, and Python tooling matched their current release lines.
