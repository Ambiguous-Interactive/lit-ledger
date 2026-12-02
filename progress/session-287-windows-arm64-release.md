# Session 287 · Windows ARM64 release archives

[Issue #311](https://github.com/Ambiguous-Interactive/lit-ledger/issues/311)
tracks a release ZIP that Windows ARM64 users can download, verify, and
start. The starting main revision was `9966696` and its required CI passed.

The same GoReleaser v2.20.3 snapshot command on both revisions used Go
1.27.4, Node 26.14.0, and Syft 1.57.2. Before the change it produced only
the AMD64 Windows ZIP. Afterward it produced both Windows ZIPs. Each ZIP
contained `lit-ledger.exe` with the expected PE machine type, matched the
SHA-256 entry in `checksums.txt`, and had a generated SBOM.

```bash
make release-snapshot
```

The release contract failed before the workflow changes because CI lacked
ARM64 archive verification and the Docker image path kept uppercase
characters. It passed with the release snapshot and native smoke jobs
wired into CI. The PowerShell smoke script also started the Linux ARM64
executable from the local snapshot and received `data.status: ok` from
`/api/health` using a fresh SQLite directory. Hosted Windows ARM64 CI
extracts the Windows snapshot ZIP and runs that same script.
The archive verifier passed with both real ZIPs and rejected an AMD64
executable packaged under the ARM64 filename with a matching checksum.
It also rejected a checksum manifest that listed only the Linux archive.

GoReleaser derives the release repository from the checkout remote. The
tagged workflow uses one lowercase GHCR image name for both image tags
and the attestation, installs Syft, and initializes QEMU before Buildx.
The notes and the configuration were checked against
[GoReleaser's repository settings](https://goreleaser.com/customization/publish/scm/)
and [Docker's QEMU setup](https://github.com/docker/setup-qemu-action/tree/v4#usage).
The first authorized tagged publication still needs a check of the
download and registry URLs.

The npm registry still lists TypeScript 7.0.2 and Expo SDK 58.1.0.
The native TypeScript compiler is current. Type-aware ESLint still
needs the TypeScript 6 API, and Expo's bundled React versions are
unchanged. The existing dependency PRs #203 and #236 still propose
incompatible changes to those packages.
