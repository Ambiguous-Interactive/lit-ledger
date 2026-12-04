# Session 323 · Reproduce the frontend artifact from a checkout

The session started at `427ddee7f59db903ea3cf6dcfbe6e720fbd82b1f`.
GitHub showed no open pull requests and all 35 main CI jobs passed.
[Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47279812110/job/144865134411)

With Node 26, the npm version pinned in `package.json`, and Python 3, run
the frontend asset build from a disposable checkout.

```sh
bash scripts/build-frontend-assets.sh
```

The checkout command installs from the lockfile, builds the shared packages,
reports the compiler configuration, builds the web workspace, and verifies
the generated `web/dist`. The required CI producer uploads only after that
command succeeds. The build, release snapshot, and Playwright jobs still
download the same verified artifact.

The original inline workflow and the checkout command emitted identical
SHA-256 hashes for all seven output files. The command also worked when
invoked by absolute path from outside the checkout. A disposable fixture
with a missing script reference exited nonzero. A second fixture supplied
a valid stale build but failed the npm install. The command propagated
that failure and skipped later steps. The Linux ARM64 artifact build
verified the embedded frontend and published its binary path.
[Workflow extraction #126](https://github.com/Ambiguous-Interactive/lit-ledger/issues/126)

A clean strict npm refresh resolved the same 1,000 name/version pairs and
passed the workspace peer guard and Expo validation. The Go proxy reported
no updates for the explicit module requirements. The pinned Calibre, Ollama,
and Grafana images matched their publishers' current default digests. The
mobile React pair and JavaScript TypeScript API still follow Expo SDK 58's
compatibility matrix.
[Mobile React tracking #318](https://github.com/Ambiguous-Interactive/lit-ledger/issues/318)
