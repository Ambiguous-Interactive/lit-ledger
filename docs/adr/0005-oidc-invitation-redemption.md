# ADR 0005 — OIDC invitation redemption

## Context

A library administrator can invite a reader before that reader has a Lit Ledger
account. OpenID Connect defines issuer and subject as the stable account key.
Email can change or be reassigned. A verified email claim can establish
eligibility for a particular invitation. [OpenID Connect Core claims and identity](https://openid.net/specs/openid-connect-core-1_0.html#ClaimStability)

## Decision

When the operator configures single sign-on, Memberships defaults new
email-targeted invitations to requiring it. The option is recorded on each
invitation and enforced server-side. Existing tokens keep their redemption
behavior. A targeted library invitation may also be accepted with single
sign-on when it was created without the requirement.

The admin client creates required invitations through a dedicated endpoint
and checks the requirement in the response before sharing the link. An older
server rejects the dedicated request before creating an invitation.

The browser sends the invitation code in the start request body. One-use OIDC
state stores the invitation token hash alongside the PKCE and nonce binding.
A short-lived, HttpOnly cookie binds that state to the initiating browser.
The callback validates the configured issuer, sole client audience, nonce,
subject, and verified target email. The provider may supply the email claims
in the signed ID token or through UserInfo with an exact subject match.
The account is created or resolved by issuer and subject. An existing
account with only a matching email is a separate identity.
[OAuth 2.0 browser binding](https://www.rfc-editor.org/rfc/rfc9700.html#section-2.1.1) · [OpenID Connect scope claims](https://openid.net/specs/openid-connect-core-1_0.html#ScopeClaims)

One transaction records the identity, library grant, invitation use, initial
bearer session, and audit events. A failed attempt requires a fresh provider
sign-in and leaves the invitation unconsumed. An existing active membership
keeps its role when the invitation offers lower access.

SQLite and PostgreSQL enforce the identity requirement at the point of
redemption. During a rolling upgrade, a previous server can continue
redeeming token-only invitations. Required single sign-on invitations
need an upgraded server to complete the provider exchange.
