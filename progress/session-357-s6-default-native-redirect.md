# Session 357 · Default native redirect for the official app (S6)

Focus item **S6** (#374): a stock server accepts the official app's native
sign-in by default. Tracker: #360.

## Baseline

On main at a68bfbbe, `POST /api/auth/oidc/start` rejected every redirect
until `OIDC_NATIVE_REDIRECT_URLS` was set: a self-hoster who configured only
the four web OIDC variables saw the official app answer "This server does not
allow sign-in from the mobile app yet" (`AuthProvider.tsx` surfaces the
server-info `nativeRedirect: false` flag). The baseline tests —
`TestLoadOIDCNativeRedirectDefault` and
`TestAuthNativeOIDCStartAcceptsDefaultOfficialRedirect` — failed for the
expected reason: `DefaultOIDCNativeRedirectURL` did not exist and
`config.Load()` produced an empty allowlist when the variable was unset.

## Change

- `internal/config`: `DefaultOIDCNativeRedirectURL` is
  `litledger:///auth/callback`, the exact redirect the official app sends
  (`apps/mobile/src/auth/AuthProvider.tsx`). `Load()` reads the variable with
  `os.LookupEnv`: an explicit value replaces the default, an explicit empty or
  whitespace-only value keeps native sign-in off, and unset applies the
  default after `validateOIDCConfig` so it never counts as "OIDC configured"
  and never demands issuer settings on a server without OIDC.
- Docs: the OpenAPI `redirectUri` and `nativeRedirect` descriptions name the
  default; the README gains a "Single sign-on and the official mobile app"
  section with the variable table and the threat note.
- No handler change: `nativeOIDCConfigured()` already gates on
  `IdentityService.OIDCEnabled()`, so the dormant default changes nothing for
  servers without a provider, and `GET /api/server-info` keeps reporting
  `nativeRedirect: false` until one is configured.

## Threat model recorded in the PR

A custom scheme can be claimed by another installed app, so a hostile app can
receive the authorization response meant for the official app. The exchange
stays bound to the legitimate app: PKCE (S256) ties the code to the starting
flow (`internal/services/oidc_provider.go`), the one-use native handoff
verifier returned at start is required at callback time, the state row is
consumed once, and the allowlist exact-matches entries after rejecting
userinfo, queries, fragments, and non-https/non-private-use schemes. The
interceptor cannot mint a session; the worst case is a visible failed
sign-in. Operators who need third-party schemes list them explicitly.

## Tests

- `internal/config/config_test.go`: unset applies the default; the default
  does not enable OIDC by itself (validation ordering guard); explicit empty
  opts out; the constant satisfies `validateOIDCNativeRedirectURL`.
- `internal/api/auth_test.go`: a stock `config.Load()` config accepts the
  default redirect (200 with authorization URL and handoff verifier) and
  rejects `evil:///auth/callback` (400); the disabled table gains an
  explicitly-empty allowlist case (503).

## Results

- `go test -tags fts5 ./internal/config ./internal/api`: pass after the
  change. The baseline run failed with
  `undefined: DefaultOIDCNativeRedirectURL`, as expected.

<!-- CI evidence lands in the PR: the required check runs both packages
plus the frontend and export gates on the PR head. -->
