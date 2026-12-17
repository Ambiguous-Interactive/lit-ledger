# ADR 0006 — Browser-bound regular OIDC sign-in

## Decision

Regular web sign-in uses a short-lived, host-only HttpOnly cookie for each
OIDC state. On HTTPS, browsers enforce host-only issuance using the
`__Host-` prefix and the Secure attribute. On loopback HTTP, the cookie is
scoped to the callback API path. Per-attempt cookies let multiple sign-ins
remain pending. The state repository consumes an unexpired state atomically
when its verifier hash matches, then the service exchanges the code with the
provider.

If the state store fails before consumption can be confirmed, the callback
returns 503 and leaves the cookie in place. The web callback keeps the saved
destination through temporary failures and rate limiting so the reader can
retry the same attempt.

Regular web proofs use a separate hash namespace from the existing native
and invitation handoffs. The native JSON field and invitation cookie keep
their existing format and hash during rolling upgrades. A server running
this change rejects regular web states issued without a verifier. Regular
web attempts crossing server versions may need to restart once the rollout
finishes. Sessions already issued can continue.

Use the public origin configured in `OIDC_REDIRECT_URL` for both sign-in
and the callback. A callback alias uses a dedicated frontend path outside
`/api`. The embedded web server maps the alias to `/auth/callback` on that
origin and preserves the query. The provider still receives the exact
registered redirect URI for authorization and exchange. A separately hosted
frontend needs the same alias redirect.

PKCE and nonce remain part of the code exchange. Browser proof identifies
which client started that exchange, following the guidance to bind an
authorization transaction to the client and user agent. [RFC 9700, section 2.1.1](https://www.rfc-editor.org/rfc/rfc9700.html#section-2.1.1)
