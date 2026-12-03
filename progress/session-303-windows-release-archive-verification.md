# Session 303 · Verify Windows release archives locally

GitHub main matched the local checkout at `3620cc530533`. Its
[CI Success gate](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46997146892/job/143883748496)
and ruleset drift check both succeeded. The GitHub connector
supplied the hosted state after the SSH transport failed host verification.
The two open dependency updates, #203 and #236, still had failing gates.
They replace TypeScript 6 where the tooling still uses its JavaScript API.

## Reproduction

On Linux, use Bash, GNU `sha256sum`, `unzip`, and Go. Give the verifier a
GoReleaser output directory with all archives listed in `checksums.txt`.

```bash
bash scripts/verify-windows-release-archives.sh dist
```

Before extraction, the workflow step accepted two ZIPs made with real Go
Windows AMD64 and ARM64 executables when `RUNNER_TEMP` was set. It failed
on the same valid inputs with `RUNNER_TEMP` unset. The new command
accepted the archives outside the runner using archive and temporary paths
with spaces. Both implementations rejected a missing archive, mismatched
checksum, and wrong executable architecture. The new command also rejected
a duplicate ARM64 archive, a missing checksum entry, and a ZIP with no
`lit-ledger.exe`. The temporary directory was empty after every case.

The first standalone version could check a different directory when
`CDPATH` contained another `dist` or when Bash interpreted the argument
`-` as `OLDPWD`. The release contracts reproduced both failures and
confirmed that the revised verifier uses the requested directory in
both cases.

The release snapshot job calls the checkout script before uploading its
archive. The Windows ARM64 startup job downloads that archive by artifact
ID. [GitHub Actions shell and run syntax](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_idstepsrun)

This is one step toward [#126](https://github.com/Ambiguous-Interactive/lit-ledger/issues/126).
Publishing the Windows release remains tracked in [#311](https://github.com/Ambiguous-Interactive/lit-ledger/issues/311).
CI latency and job fan-out are tracked in [#179](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)
and [#314](https://github.com/Ambiguous-Interactive/lit-ledger/issues/314).
