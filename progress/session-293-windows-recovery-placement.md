# Session 293 · Windows ARM64 recovery placement

The nightly full workspace recovery fixture now uses a disposable checkout
under the hosted GitHub workspace. The required PR suite still runs its small
recovery fixture on native Windows ARM64.

Both hosted ARM64 runners used Node 26.14.0 and npm 12.2.3. Each ran a clean
install, verified that removing the API-client junction broke resolution,
reinstalled with the production recovery command, and checked resolution
and the Vite executable. The source, copied, installed, and recovered lock
hashes were identical across all four samples.

| Runner order    | Fixture placement | Checkout | Initial npm install | Recovery cleanup | npm reinstall | Vite probe | Teardown |  Total |
| --------------- | ----------------- | -------: | ------------------: | ---------------: | ------------: | ---------: | -------: | -----: |
| System first    | System temp (C:)  |     4.0s |              423.6s |            56.6s |        397.8s |       1.2s |    57.2s | 15m41s |
| System first    | Workspace (D:)    |     1.4s |               34.6s |             7.8s |         35.5s |       1.2s |     6.1s |  1m27s |
| Workspace first | Workspace (D:)    |     1.1s |               47.6s |             6.7s |         47.7s |       1.6s |     6.8s |  1m52s |
| Workspace first | System temp (C:)  |     2.5s |              498.2s |            71.7s |        469.2s |       1.3s |    89.8s | 18m53s |

Both orderings saved over 14 minutes in the full recovery fixture. These are
paired timings for the nightly job. The PR gate uses a different, smaller
recovery scenario.

[System-first runner](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46816673922/job/143239912720) ·
[Workspace-first runner](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46816673922/job/143239913137) ·
[Tracking issue](https://github.com/Ambiguous-Interactive/lit-ledger/issues/179)

The focused workflow test rejected the previous invocation because it
omitted the workspace parent. Passing the parent explicitly restored the
workflow and guard checks.
