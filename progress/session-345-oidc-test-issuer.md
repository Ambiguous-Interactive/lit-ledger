# Session 345 · Test OIDC issuer and the compose sign-in stack (M1c)

Focus item M1c (#410) was more than one session, so it was split. M1c now
adds a test OIDC issuer and a compose stack, and proves a browser sign-in
against them on a GitHub runner without the app. M1d (#412) installs the
preview APK on an emulator and signs in to the same stack.

## What changed

- `cmd/oidc-test-issuer` is an OpenID Connect provider for tests. It serves
  discovery, a JWKS, a consent page with one **Sign in** button, and a
  token endpoint. It accepts one client and its registered redirect URIs,
  requires PKCE S256, spends a code on its first redemption attempt, and
  signs RS256 ID tokens with a verified email. It never redirects a refused
  request. Its `-healthcheck` flag lets a `scratch` image run its own health
  check. It signs anyone in, so it listens on loopback by default.
- `docker/docker-compose.oidc-test.yml` runs the release server image
  with the issuer. The server joins the issuer's network namespace, so the
  server, the host browser and the issuer all reach the issuer at
  `http://localhost:9000`. The server accepts plain HTTP only for a
  loopback issuer. Both ports bind to loopback. The stack allowlists
  `litledger:///auth/callback`, so `GET /api/server-info` reports
  `auth.nativeRedirect: true`. The issuer image's Go builder is pinned with
  the others in `scripts/go-mod-version.test.sh`.
- `web/e2e/compose/oidc-sign-in.spec.ts` runs through
  `web/playwright.compose.config.ts` (`npm run test:e2e:compose --workspace web`).
  It bootstraps an admin and creates an OIDC invitation. Chromium accepts
  the invitation with single sign-on, presses the issuer's button and lands
  signed in on the dashboard. The spec then makes the mobile app's calls:
  native start with `litledger:///auth/callback`, the issuer page in the
  browser, and the callback with the handoff verifier. `/api/auth/me` returns
  the invited email for both sessions. The default Playwright config ignores
  `e2e/compose`.
- The `Mobile E2E` workflow runs the stack and the spec on `ubuntu-latest`.
  It runs on dispatch, weekly, and on pull requests that change the stack,
  the spec, or the server's or the web app's sign-in code. It uploads the
  captures as `oidc-sign-in-captures`.

## Choice of issuer

The choice was a small Go stub over a pinned mock-issuer image. The Go tests
drive the server's own `services.HTTPClientOIDCProvider` through the stub,
for the web and the native redirect. A drift between the two then fails
`go test` on every pull request, not only the end-to-end run. The stub adds
no third-party image, so there is no image to pin, pull through Docker Hub
limits or license-review. It reuses `golang-jwt`, which the server already
uses. Its consent page has one large button, which a Maestro tap and the
user gesture that Chrome Custom Tabs need for the custom-scheme redirect
both suit.

## Measurements

| Check                                                     | Before (`9358bf7`) | After                          |
| --------------------------------------------------------- | ------------------ | ------------------------------ |
| Test OIDC issuer in the repository                        | none               | `cmd/oidc-test-issuer`         |
| Issuer mutations caught (PKCE, redirect allowlist, reuse) | not applicable     | 3 of 3 fail `go test`          |
| Spec on a server without the native redirect allowlist    | not applicable     | fails at the server-info check |
| Spec on the full stack, local processes                   | not applicable     | passes in 2.8s                 |
| `Mobile E2E` job on `ubuntu-latest`, first run            | no job             | passes in 3m16s                |

The local runs used the server and issuer binaries as processes, because
the devcontainer has no Docker. The workflow runs the compose stack. In its
first run, building both images and starting the stack took 137s,
installing Chromium took 19s, and the spec took 3.1s.
[Mobile E2E run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/47582243655/job/145869136487)

## Findings

- A first OIDC sign-in succeeds only for an identity that an invitation
  linked: `completeOIDCIdentityLogin` returns 401 for an unknown subject.
  The server refuses OIDC invitations in the native flow, so the app cannot
  link a new reader by itself until M4's invitation deep links. M1d links
  the reader on the web first, as the spec does.
- The server allows one OIDC start, and one callback, per client every two
  seconds. The spec's native start followed the web sign-in within that
  window and got 429. The limiter refuses before reading the request, so
  the spec retries a 429 after a second.
- Chromium cannot open `litledger:` URLs, so the spec reads the issuer's
  302 `Location` from the approval response.
- `scripts/preflight-agent-contracts.test.sh` matches the Go-pin dispatch
  line in `scripts/preflight-agent-contracts.sh` as one literal string, and
  its sandbox needs a fixture for each pinned Dockerfile. The scoped
  preflight does not run that self-test, so the first CI run failed in
  `Dev Script Reliability (shell)`. `make test-scripts-shell` reproduces it
  locally in 86s. The fix extends the pattern, adds the fixture, and adds a
  dispatch case for the issuer's Dockerfile.
