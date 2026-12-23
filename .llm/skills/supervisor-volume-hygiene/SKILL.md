---
name: "supervisor-volume-hygiene"
description: "Diagnose and recover from supervisor unix-socket / named-volume / RUNTIME_GID drift"
metadata:
  trigger: "supervisor.sock, supervisor-doctor, supervisor-reset, RUNTIME_GID, lit-ledger_supervisor-socket, dial unix, no such file or directory, calibre unhealthy, ollama unhealthy, supervisor RPC, named volume, runtime group"
  category: "feature"
---

**Trigger**: Any UI report of "supervisor RPC failed" or
`dial unix /run/lit-ledger/supervisor.sock: no such file or directory`;
any change to `docker/Dockerfile`, `docker/Dockerfile.supervisor`,
`docker/docker-compose.yml`, or the `RUNTIME_GID` defaults.

---

## When to Use

- Operator-visible: calibre or ollama showing "unhealthy" with the
  socket-missing error in Settings.
- Developer-visible: editing the supervisor Dockerfile, the main
  Dockerfile, the compose file, or any of the supervisor scripts.
- Reviewing CI failures from the YAML or live-compose contract tests.

## When NOT to Use

- Supervisor RPC widening — see
  [supervisor-rpc-contract](../supervisor-rpc-contract/SKILL.md).
- Adding a new managed dependency — see
  [dependency-autohost](../dependency-autohost/SKILL.md).

---

## Diagnose First (Always Safe)

```bash
make supervisor-doctor
```

Backed by
[`scripts/supervisor-doctor.sh`](../../../scripts/supervisor-doctor.sh).
Reports:

- `getent group $(RUNTIME_GID)` — does the runtime gid resolve in
  both containers?
- Named-volume inode for `lit-ledger_supervisor-socket`.
- `stat` of `/run/lit-ledger/supervisor.sock` from BOTH the supervisor
  and the lit-ledger container.

Final line is one of:

```text
DIAGNOSIS: ok
DIAGNOSIS: volume gid mismatch
DIAGNOSIS: socket missing
DIAGNOSIS: supervisor process not running
DIAGNOSIS: lit-ledger container not running
DIAGNOSIS: inconclusive
```

The doctor is read-only. Run it first, every time.

## Reset (Destructive — Gated)

```bash
CONFIRM=1 make supervisor-reset
```

Without `CONFIRM=1`,
[`scripts/supervisor-reset.sh`](../../../scripts/supervisor-reset.sh)
prints a REFUSAL banner showing the exact commands it would run, then
exits 0. With `CONFIRM=1`:

1. `docker compose down`
2. `docker volume rm lit-ledger_supervisor-socket`
3. `docker compose up --build -d`
4. Re-runs the doctor and requires `DIAGNOSIS: ok`.

The reset script is the only sanctioned destructive recovery path.
Do NOT manually `docker volume rm` without it — the post-reset doctor
check is the contract.

---

## Symptoms vs. Root Cause vs. Fix

| Operator symptom                                                                | Likely root cause                   | Fix                                                        |
| ------------------------------------------------------------------------------- | ----------------------------------- | ---------------------------------------------------------- |
| Settings shows "calibre unhealthy" with socket-missing error                    | Stale named volume after rebuild    | `CONFIRM=1 make supervisor-reset`                          |
| Settings shows "ollama unhealthy" with the same socket-missing error            | Same as above (shared transport)    | `CONFIRM=1 make supervisor-reset`                          |
| `dial unix .../supervisor.sock: connect: no such file or directory` in app logs | Supervisor not running OR gid drift | `make supervisor-doctor` then act on `DIAGNOSIS:`          |
| Doctor says `volume gid mismatch`                                               | `RUNTIME_GID` changed without reset | `CONFIRM=1 make supervisor-reset`                          |
| Doctor says `supervisor process not running`                                    | Sidecar crashed or failed to start  | `docker compose up --build -d` and inspect supervisor logs |
| Doctor says `lit-ledger container not running`                                  | Stack not up                        | `docker compose up -d`                                     |
| Doctor says `inconclusive`                                                      | Unknown — escalate                  | Capture full doctor output and engage maintainer           |

---

## Operator Runbook Flow

1. `make supervisor-doctor` — read the `DIAGNOSIS:` line.
2. If anything other than `ok`, run `CONFIRM=1 make supervisor-reset`.
3. The reset script re-runs the doctor; if it does not report
   `DIAGNOSIS: ok`, escalate with the full doctor output.
4. Do NOT loop reset blindly — a second consecutive non-`ok` indicates
   something the reset cannot fix (image build issue, host-side
   docker daemon problem, volume-driver bug).

---

## Children

| Child                                                                          | Covers                                                                                                |
| ------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------- |
| [supervisor-volume-gid-internals](../supervisor-volume-gid-internals/SKILL.md) | How `RUNTIME_GID` propagates into both images, the socket-permission auth surface, and the test fence |

---

## Related Skills

- [supervisor-rpc-contract](../supervisor-rpc-contract/SKILL.md) — the RPC
  surface that travels over this socket; widening it is a separate
  audited gate.
- [dependency-autohost](../dependency-autohost/SKILL.md) — the consumer
  contract that fails first when the socket is missing.
- [calibre-integration](../calibre-integration/SKILL.md) — the most common
  symptom surface in Settings.
- [otel-first-logging](../otel-first-logging/SKILL.md) — the bundled LGTM
  stack lives next to the supervisor in compose; both rely on
  named-volume hygiene during rebuilds.
