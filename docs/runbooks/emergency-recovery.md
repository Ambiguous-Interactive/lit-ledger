# Emergency Recovery Sessions

`POST /api/auth/recovery-session` is an operator recovery path for
self-hosted instances. It is disabled unless `RECOVERY_TOKEN` is configured,
requires the same value in `X-Recovery-Token`, rejects requests with forwarded
client headers, and only accepts direct loopback peers.

## Reverse Proxy Rule

Do not expose this route through a public reverse proxy. A same-host proxy can
make public traffic arrive at the application from `127.0.0.1`; if that proxy
also strips forwarding headers, the application cannot distinguish it from a
local operator command. Block the path at the proxy before forwarding any
traffic to lit-ledger.

Nginx:

```nginx
location = /api/auth/recovery-session {
    return 404;
}
```

Caddy:

```caddyfile
@recovery path /api/auth/recovery-session
respond @recovery 404
```

Traefik users should attach a deny middleware for the exact
`/api/auth/recovery-session` path on every public router that forwards to the
lit-ledger service.

## Local Use

Run recovery from the host that can reach the lit-ledger loopback listener:

```bash
curl -sS \
  -X POST \
  -H "X-Recovery-Token: ${RECOVERY_TOKEN}" \
  http://127.0.0.1:8080/api/auth/recovery-session
```

The response contains a short-lived bearer `sessionToken`. Treat it like a
password and revoke it with `POST /api/auth/logout` after the repair is
complete.
