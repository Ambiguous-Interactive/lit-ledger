# Session 317 · Run the CI artifact build locally

The branch started at `ab5890ff7a3f5f74f6d19182b0e0f18754dbe58c`, where
all 35 CI jobs passed. [Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47243979197/job/144745322175)

[Issue #126](https://github.com/Ambiguous-Interactive/lit-ledger/issues/126)
tracks moving build and validation logic out of workflow YAML. The artifact
matrix now calls `scripts/build-ci-artifact.sh` from the checkout. The script
builds the server with FTS5, verifies its embedded frontend, and publishes
the exact path for the upload step.

To reproduce the matrix's Windows AMD64 build from the repository root,
prepare `web/dist` with the frontend build, then run the following command.

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 bash scripts/build-ci-artifact.sh
```

Before editing, the exact inline workflow block built
`bin/lit-ledger-windows-amd64.exe` with Go 1.27.4 and wrote
`artifact_path=bin/lit-ledger-windows-amd64.exe` to the step output file.
The extracted command produced the same path and output. Go build metadata
confirmed Windows AMD64 and CGO disabled in both binaries. A Linux ARM64
build also passed from the checkout without a GitHub step output file.

A disposable fixture added an asset absent from the built binary.
The command reported the missing embedded asset and exited before
publishing the artifact path. Existing workflow contracts now check
that CI invokes the script and uploads its explicit output path.

The first hosted run exposed a second contract that still looked for the
Go build command in the workflow file. That contract now checks directory
creation and the Go build command in the script. Workflow preflight runs it
alongside the wiring checks so a future mismatch fails before staging.
