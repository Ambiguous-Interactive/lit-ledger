# Session 338 · `GET /api/server-info` capability endpoint (S2)

Focus item S2 ([#364](https://github.com/Ambiguous-Interactive/lit-ledger/issues/364)).
Apps can now ask any Lit Ledger server, before sign-in, what it is and
what it supports. The endpoint is public, rate-limited per client and
documented in `docs/openapi.yaml`, and the generated client exposes it
as `getServerInfo`.

```json
{
  "data": {
    "name": "lit-ledger",
    "version": "v0.0.0-20261205033105-a78c02a259ed+dirty",
    "apiVersion": 1,
    "minClientApiVersion": 1,
    "features": ["koreaderSync", "opds", "uploads"],
    "auth": { "oidc": false, "nativeRedirect": false, "invitations": true }
  }
}
```

That body came from a locally built binary (`go build -tags fts5
./cmd/server`) with a fresh data directory and no OIDC issuer.

## Baseline and result

The tests in `internal/api/server_info_test.go` were written first. At
`a78c02a` both failed for the expected reason. The route did not exist,
so the authentication middleware rejected the anonymous request:

```text
anonymous GET /api/server-info status = 401, want 200 (public route). body={"error":{"code":401,"message":"unauthorized"}}
```

With the handler in place, the S1 parity contract failed next, as
intended, until the spec documented the route:

```text
registered /api routes without a docs/openapi.yaml operation (1): GET /api/server-info
```

After the spec change the parity test passes. The allowlist in
`internal/api/testdata/openapi-undocumented-routes.txt` is unchanged at
`# Count: 193`. The route classification contract required a `public`
entry in `docs/permissions/route-classification.yaml`, and its middleware
check confirms that the route bypasses bearer authentication.

| Check                                              | Result                       |
| -------------------------------------------------- | ---------------------------- |
| Exact key set at `response`, `data`, `data.auth`   | Pass, two configurations     |
| Seeded root, redirect, OPDS origin, issuer, client | Absent from the body         |
| 100 rapid requests from one address                | 429s with the standard error |
| Second address after the flood                     | 200                          |
| `npm run check:api-client`                         | Pass                         |
| Allowlist count                                    | 193 before and after         |
| Built binary, 40 requests from one client          | 19 × 200, then 21 × 429      |
| `go test -race` for `internal/api`, `cmd/server`   | Pass (338.8s and 22.2s)      |
| `go vet`, staticcheck, golangci-lint (`api`)       | Clean                        |

The end-to-end flood followed one probe request, so 20 requests passed,
which is the configured burst.

## Decisions

- **Envelope.** The document is wrapped in `data`, like every other
  item response, so the generated client and the mobile data layer handle
  it the same way.
- **Version.** `version` is the main module version Go stamps from
  version control (`runtime/debug.ReadBuildInfo`). Without version control
  information it is `dev`. A review claimed that GoReleaser builds report
  `(devel)`. The CI `release-snapshot` archive for this PR (GoReleaser
  v2.20.4, `lit-ledger.exe` read with `go version -m`) has
  `v0.0.0-20261205041516-884d41a9a7e8+dirty` and `vcs.modified=true`,
  so the claim does not hold. The `+dirty` comes from GoReleaser's own
  output: Go counts untracked files, and the root `dist/` directory is not
  ignored. Release builds will carry it too. The Docker build excludes
  `.git`, so images report `dev`.
  [#400](https://github.com/Ambiguous-Interactive/lit-ledger/issues/400)
  covers both. The app decides compatibility from `apiVersion`, not
  `version`.
- **Features.** The list has three stable identifiers. `koreaderSync` and
  `opds` are always registered. `uploads` appears only when upload staging
  storage is configured. Adding an identifier keeps `apiVersion`.
  Removing or renaming one is a breaking change. Push was left out because
  its future depends on the deferred relay (#387).
- **Auth flags.** `oidc` is `IdentityService.OIDCEnabled`, and
  `nativeRedirect` reuses `AuthHandler.nativeOIDCConfigured`. A redirect
  allowlist without an OIDC issuer therefore reports `false`.
  `invitations` is always `true`, because redemption works with or
  without OIDC. Native redirect URLs and issuer details are never echoed.
- **Rate limit.** Echo's token-bucket limiter runs at 5 requests per
  second with a burst of 20 per client. It uses the same client
  identifier as the filesystem and unsafe-admin limiters. The payload is
  computed once at startup, so the limit only bounds floods.
- **Versioning policy.** It lives in `info.description` of
  `docs/openapi.yaml`. A client that implements API version N can use a
  server whose `minClientApiVersion` is at most N and whose `apiVersion`
  is at least the oldest version the client supports. M1 (#367) builds
  its compatible, too-old, too-new and not-Lit-Ledger states on this rule.

## Environment note

The devcontainer's `/etc/environment` sets `GOTOOLCHAIN=local` with Go
1.26.11, and `go.mod` requires 1.27. Commands here ran with
`GOTOOLCHAIN=go1.27.4`. The 1.26 `gofmt` on `PATH` flags
`internal/db/notification_delivery_audience.go`. The 1.27 `gofmt` passes
on the whole tree.

## Review fix: open server-info schemas

The OpenAI review on `939801c` found a contradiction. The policy says
clients ignore unknown response fields, but the three server-info
schemas set `additionalProperties: false`. A client that validates
against them would reject a field a newer server adds.
`TestOpenAPIServerInfoSchemasStayOpen` in
`internal/api/openapi_schema_contract_test.go` was written first and
failed for all three schemas. The schemas are now open. The policy now
says that a closed response schema describes what the current version
sends, and that it does not let a client reject fields a newer server
adds. No contract requires closed schemas. The convention stays for
every other schema.
