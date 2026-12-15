# Session 353 · Land the S3 storage provider (S4) on the AWS SDK for Go v2

Landed item **S4** ([#371](https://github.com/Ambiguous-Interactive/lit-ledger/issues/371)):
`storage.New` now constructs an S3 provider for `STORAGE_PROVIDER=s3` — prefix-scoped
private keys, SSE-S3 (or SSE-KMS), multipart with presigned part URLs, presigned
downloads, credentials only through the SDK default chain, and local-parity range
semantics — with the shared provider contract suite pinning both backends and a
`storage-s3` CI job running it against MinIO. The S4 line left the
[Focus queue](https://github.com/Ambiguous-Interactive/lit-ledger/blob/main/PLAN.md#focus-queue).

```
Hypothesis: the existing provider interface lets S3 drop in without touching callers
Metric: provider contract suite run against MinIO | Baseline: s3 backend unimplemented @ 638cb137
Gate: the shared provider contract tests pass on local and MinIO; no access keys are read from app config
Result: gate met — suite green on local and MinIO+KES; Config carries no credential field (tripwire test)
```

## Observed before/after

| Check                                                  | Before (main `638cb137`)                                     | After (PR head)                            |
| ------------------------------------------------------ | ------------------------------------------------------------ | ------------------------------------------ |
| `go test ./internal/storage -run TestS3ProviderContract` against MinIO | FAIL: `provider unavailable: the s3 backend is not implemented in this build` | pass                                       |
| Shared contract suite, local provider                  | n/a (new suite)                                             | pass                                       |
| Package coverage with the MinIO env                    | n/a                                                          | 83.1% statements (offline 64.9%, floor 27%) |
| Race on `internal/storage`, with and without MinIO     | pass                                                          | pass                                       |

The suite run against the live backend caught one real bug in the draft suite
(S3 parts under 5 MiB are `EntityTooSmall`) and one real provider bug from
review: `ReadRange` computed `offset+length-1` before clamping, so a
`math.MaxInt64` length overflowed into a malformed range; a contract case with
`math.MaxInt64` failed first and passes after the length-clamp fix
(`c509e392`). A window reaching past the object end stays a capped read, as
main's own `internal/storage/local_test.go` case "length past the end
truncates" and RFC 7233 §2.1 require; `storage.go` now states that contract
explicitly (`6237e3a4`).

## The MinIO rig

Two upstream facts changed the shape of the CI rig, both checked against
primary sources on 2026-12-15:

- MinIO archived its repo (2026-04-25) and stopped publishing binaries and
  images: `dl.min.io` returns 410 and the Docker Hub/quay manifests return 401
  while the `library/postgres` control returns 200 through the same flow. The
  archived release notes name `go install github.com/minio/minio@RELEASE...`
  as the install path, so `scripts/run-s3-storage-contracts.sh` builds
  MinIO `RELEASE.2025-10-15T17-29-55Z` and KES `63649d0e` from the module
  proxy at pinned versions, cached by the rig script's hash.
- MinIO rejects explicit SSE-S3 writes without a KMS
  (`cmd/encryption-v1.go`: `GlobalKMS == nil → errKMSNotConfigured`;
  observed as `NotImplemented` 501 on every `PutObject` that sent
  `x-amz-server-side-encryption: AES256`). The provider must keep sending the
  header — it is the production AWS behavior — so the rig attaches KES with a
  filesystem keystore, the vendor-recommended FS-KES setup: the MinIO client
  certificate is the KES admin identity, and `minio-default-key` is
  pre-created from the server config. With the rig up, `HeadObject` reports
  `ServerSideEncryption: AES256` for provider writes
  (`TestS3ProviderStoresObjectsServerSideEncrypted`).

An opt-in real-AWS smoke test (`LIT_LEDGER_TEST_S3_SMOKE_BUCKET`) ships in the
package and stays out of CI, per the item's scope.

## Post-merge checks

- [x] `gh pr checks 434` — every check passed or skipped on head `6237e3a4`;
      `CI Success` and `S3 Storage Provider Contracts` explicitly green.
- [x] `gh pr view 434 --json state,mergedAt` — `MERGED` (squash).
- [x] `git switch main`, HTTPS `pull --ff-only`, `git status -sb` shows
      `## main...origin/main` with no ahead/behind count.
- [x] #360 body: S4 checked, M2 named next.
- [x] #371 closed with the updated block.
