# Session 211 — Library invitation links

GitHub main matched the local base at `1ffc26a`. Its
[CI run](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45262035296)
passed `CI Success`, and no pull requests were open. The session took the
link-sharing step of the
[first-time invitee workflow](https://github.com/Ambiguous-Interactive/lit-ledger/issues/186).

## Before and after

Create an invitation from Memberships. Copy the link, open it in a signed-out
browser, and check the code before submitting the form.

```bash
npm test --workspace web -- src/pages/__tests__/Memberships.test.tsx src/pages/auth/__tests__/InviteRedeemPage.test.tsx
```

Before the change, the screen showed the one-time token and offered no
invitation link. The two fragment-prefill cases failed because the form only
read the query string. A follow-up regression reproduced a stale code when the
same route received a new fragment in the same tab.

With the change, Memberships copies the link and leaves a selectable field
available when clipboard access is denied. The landing page pre-fills the
code from the fragment, supports existing query-string links and manual
entry, and switches codes when a second invitation opens in the same tab.
With a redemption response held in flight, the first form previously
redirected to the home page after the second opened. The second form now
waits for the request to settle and stays open. An accepted first redemption
still retains the session issued by the server.

The browser keeps the fragment out of the initial HTTP request, as specified
by [RFC 9110 §7.1](https://www.rfc-editor.org/rfc/rfc9110.html#section-7.1).
The form sends the code when the recipient submits it.

A Chromium run used a scoped library-admin fixture to verify the copied link,
then opened it in a fresh signed-out context and verified the redemption
request and navigation. A second Chromium run confirmed the document request
target was `/invite` and an expired response rendered the existing error.
Both browser runs used synthetic API responses.

Issue #186 continues to track the OIDC handoff from the public invitation
page and the scoped access checks that follow it.
