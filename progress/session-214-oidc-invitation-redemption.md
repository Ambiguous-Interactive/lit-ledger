# Session 214 — OIDC invitation redemption

The GitHub connector confirmed that main at `d1490ba` passed
[CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45293416646/job/138109675734)
and that no pull requests were open. The first-time reader journey in
[issue #186](https://github.com/Ambiguous-Interactive/lit-ledger/issues/186)
was the next family-library access milestone.

```bash
npm run test --workspace web -- src/pages/auth/__tests__/InviteRedeemPage.test.tsx -t 'offers provider sign-in'
npm run test --workspace web -- src/__tests__/WizardGate.test.tsx -t 'lets a reader'
go test -tags fts5 ./internal/api -run '^TestOIDCInvitationGrantsAndRevokesLibraryAccess$' -count=1
```

The first browser-component test originally found no single sign-on option on
the invitation page. The second found the instance setup wizard at the reader's
library URL when the instance configuration API returned 403. Both tests passed
after wiring the invitation into the existing callback and restricting the
setup gates to instance administrators.

In Chromium 159.0.8154.6, an isolated Go server and a loopback identity provider
completed the authorization-code exchange with a signed ID token and
matching PKCE verifier. Before the routing fix, the reader received the
library role but the book heading never appeared. After the fix, the reader
opened the invited library's book, the other library's book returned 404, and
reloading the first book after membership revocation returned 404.
The same browser scenario passed with the verified email supplied only by
UserInfo. In that run the administrator created the invitation in Memberships,
and the reader opened the resulting share link in a separate browser context.

The API integration test checks search, book details, covers, collections, and
EPUB downloads for two libraries. It also checks rejection, expiry, replay,
and successful retry, and verifies that later invitations reuse the bound
issuer and subject and preserve an existing higher grant. The repository
contract checks that a duplicate identity rolls back the pending invitation
and session on SQLite and PostgreSQL 19. The callback requires the initiating
browser's cookie before consuming OIDC state. The provider test covers verified
UserInfo email with a matching subject and rejection of a different subject.

The repository contract ran the earlier server's redemption statement against
an SSO-required invitation. It originally marked the invitation as redeemed.
The database now rejects the write, and the same invitation can still be
accepted with a verified provider account.

The frontend also originally accepted a legacy creation response for an
invitation that required single sign-on. It now sends the request to the
dedicated endpoint and displays the share link only after confirmation.
Two independent rechecks found no remaining actionable issues.

Hosted Playwright exposed an unmocked `GET /api/auth/status` request in the
Memberships visual fixture. Running the desktop route scenarios locally
reproduced all four failures. After the fixture returned auth status, the
same four scenarios passed. The full Playwright suite passed 31 tests with
the weekly-only persistence scenario skipped as configured.

The advisory PR review raised email casing. Repeating the signed invitation
journey with a mixed-case provider address and a lowercase invitation passed
with the existing callback normalization.

The account-binding decision follows OpenID Connect's stable issuer and
subject claims. Provider-verified email limits who can use the invitation.
[OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0.html#ClaimStability)

[Issue #200](https://github.com/Ambiguous-Interactive/lit-ledger/issues/200)
tracks applying the browser binding to regular web sign-in.
