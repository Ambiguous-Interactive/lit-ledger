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
sign-out. It waits for a pending refresh before opening a stream. Where Web
Locks are available, an exclusive refresh lock and a shared read lock
coordinate tabs on the same origin. The stream and its JSON refetches release
the lock after receiving HTTP headers. Each read checks that it still has the
current credential before sending.
[Web Locks API](https://www.w3.org/TR/web-locks/)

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
