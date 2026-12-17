# ADR 0010 — Authenticated realtime events

## Decision

The web app uses one fetch-backed server-sent event connection to
`/api/events` per tab, with the union of the topics its mounted views need.
It uses the same bearer-session client as ordinary API requests. The bearer
travels in the Authorization header. Native EventSource exposes only a
credential-mode option in its constructor.
[HTML Standard](https://html.spec.whatwg.org/multipage/server-sent-events.html#the-eventsource-interface)
[EventSource fetch override](https://github.com/EventSource/eventsource#specify-fetch-implementation)

The client replaces the connection on credential changes and aborts it on
sign-out. On origins with Web Locks, refresh holds an exclusive lock through
persistence of the successor. Boot and storage-event validation read the
current credential inside a shared lock. Protected data requests, writes,
downloads, and stream handshakes hold a shared lock through response headers.
Their response bodies can continue after the lock is released. When a slow
transfer holds a shared lock, renewal periodically gives up its pending
queue position so other requests can proceed. On plain HTTP LAN origins,
callers can wait for refresh already in progress in their own tab.
[Web Locks API](https://www.w3.org/TR/web-locks/)

A queued request captures its login before entering the lock. New logins
use the session ID from the grant to identify the browser login. An older
stored session learns its ID from its first successful account validation.
Renewal keeps that ID while replacing the bearer. A pending request can use
a successor from local storage before the browser delivers the storage
event. A different login or a cleared session cancels the pending request.
A short independent storage lock serializes publishing a login with
publishing or clearing a renewal. Before contacting the server, renewal
marks the stored predecessor so a lost response or a failed storage write
cannot turn it back into an eligible credential. A tab with only that
marked predecessor needs a fresh login. A rate limit or an explicit
preparation failure can clear the marker. A generic server error leaves it
in place because a database commit can succeed before its acknowledgement
fails. The web app also clears cached
account data when the login or validated grants change.
Authentication, expiry, and replay detection continue to run on the server.

The server rechecks the original bearer and its current grants before each
event or keepalive. Rotation, expiration, revocation, and grant changes end
the old response. New requests go through the ordinary bearer
authentication and replay check. Instance operators may
receive detailed bus frames. Other users receive query invalidations with
resource details limited to notifications they are authorized to see.

SSE is an invalidation channel. On reconnection the app refetches active
queries through their permission-checked endpoints so it can recover missed
updates. Activity uses its scoped snapshot on matching bus events, and the
notification badge retains its periodic reconciliation.
