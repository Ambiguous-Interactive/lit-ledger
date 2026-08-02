# Session 191: Green PR Calibre Invariant

## Scope

- Carry the issue #74 media/download fix into the current session branch.
- Advance `PLAN.md` with the shipped Calibre media-resolution invariant.
- Verify the integrated branch and continue investigating its Windows-only CI
  failure before publishing.

## PLAN advancement

Phase 7 now records that legacy Calibre media resolution is scoped to libraries
mapped to the book. A mapped book with no active roots (for example, because
its library is inactive) must not use the first-active-library fallback; that
fallback is reserved for books with no mapping row. The invariant is covered by
the API and repository regression tests from session 190.

The adversarial review also found that list DTOs omitted remote cover URLs even
though grid cards need them to avoid a CORS-breaking authenticated redirect.
The integrated fix exposes only validated HTTP(S) URLs on list responses and
rejects embedded URL credentials in both the redirect handler and frontend
direct-load helper.

## Current CI evidence

PR #133's latest CI run passed every job except `Test Frontend
(windows-latest)`. The failing test was the `/Onboard` case in
`web/src/__tests__/OnboardGate.test.tsx`; its DOM remained at the gate loader
until the assertion timed out. Linux runs of the focused file pass repeatedly.

The branch is not complete until this platform-specific failure is either
reproduced and fixed or otherwise proven to be an external runner failure.
