---
name: "supervisor-rpc-contract-changes"
description: "How to widen the supervisor RPC safely: the concrete failure modes behind each invariant (smuggled fields, echoed decode errors), the enforcement-layer table (rpc_contract_test AST scans, proto/server/dockerdriver tests, shell lints), the five-step change gate (CHANGELOG first, allowlist, contract test, security review, full gate), and the common-mistakes table. Use when modifying the supervisor proto, server, client, Dockerfile, or docker-compose wiring."
metadata:
  trigger: "supervisor change gate, approvedExtraRequestFields, rpc_contract_test, DisallowUnknownFields removal, AllActions append, security review rpc, docker socket lint, RUNTIME_GID, MaxBytesReader cap, supervisor mistakes"
  category: "feature"
---

# Skill: Supervisor RPC Contract — Change Gate & Enforcement

Child of [supervisor-rpc-contract](../supervisor-rpc-contract/SKILL.md); the ten invariants
live in the parent.

## Why

The supervisor holds the Docker socket. Any widening of the RPC
surface, any input-validation gap, any error-leak vector, becomes full
host compromise:

- **Adding a field** without updating the contract-test allowlist
  passes silently, then a future feature that reads the field acts on
  attacker-controlled bytes.
- **Removing `DisallowUnknownFields()`** means a smuggled
  `{"imagePath": "/etc/passwd"}` becomes exploitable the moment any
  future code path reads it.
- **Echoing `json.Decode` errors** verbatim turns the supervisor into
  a reflected-disclosure surface for fragments of the request body.

The contract test
[`internal/supervisor/rpc_contract_test.go`](../../../internal/supervisor/rpc_contract_test.go)
is the LOAD-BEARING enforcement layer — anything not asserted there is
invisible to future reviewers. Treat the test as part of the security
boundary, not an afterthought.

---

## Enforcement Layers

| Layer                                                                                                      | What it catches                                                                                                                     | Runner                                    |
| ---------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------- |
| Go test [`internal/supervisor/rpc_contract_test.go`](../../../internal/supervisor/rpc_contract_test.go)    | `Request` struct field set; `AllActions` ↔ Action constant alignment; presence of `DisallowUnknownFields` in `handleRPC` (AST scan) | `go test ./internal/supervisor/...`       |
| Go test [`internal/supervisor/proto/proto_test.go`](../../../internal/supervisor/proto/proto_test.go)      | `Validate` rejects empty DepID, bad character sets, unknown actions; round-trip JSON shape                                          | `go test ./internal/supervisor/proto/...` |
| Go test [`internal/supervisor/server_test.go`](../../../internal/supervisor/server_test.go)                | Body cap (HTTP 413), header cap, DisallowUnknownFields enforcement (HTTP 400), allowlist rejection, sanitized error messages        | `go test ./internal/supervisor/...`       |
| Go test [`internal/supervisor/dockerdriver_test.go`](../../../internal/supervisor/dockerdriver_test.go)    | Per-DepID lock, name-conflict, substring-safe label/filter                                                                          | `go test ./internal/supervisor/...`       |
| Shell lint [`scripts/lint-no-docker-socket-in-main.sh`](../../../scripts/lint-no-docker-socket-in-main.sh) | `lit-ledger` service in `docker-compose.yml` MUST NOT mount the Docker socket                                                       | `agent-workflow-checks`                   |
| Shell lint [`scripts/lint-runtime-gid-shared.sh`](../../../scripts/lint-runtime-gid-shared.sh)             | Both Dockerfiles share `ARG RUNTIME_GID=`, consume it via `addgroup -g`, and compose forwards it to BOTH services                   | pre-push, `agent-workflow-checks`         |

Skill size ceiling enforced by `make lint-skill-sizes` (≤150 lines).

---

## When to Modify the RPC (Playbook)

The supervisor RPC is INTENTIONALLY immutable in shape. The five-step
gate exists to make widening a deliberate, audited act:

1. **Write the change description in `CHANGELOG.md`** under
   `## [Unreleased]` BEFORE writing code. This is the audit trail
   reviewers will see; it forces you to articulate the "why" in
   user-visible terms.

2. **Decide which extension you need**:
   - New `Action` constant? Append to the constant block AND to
     `AllActions` AND add a dispatch arm in `server.go`'s `handleRPC`
     switch.
   - New `Request` field? Append to the struct AND add a row to
     `approvedExtraRequestFields` in `rpc_contract_test.go` with a
     rationale comment. Keep the field type as narrow as possible
     (string with a character-set regex, not `map[string]any`).

3. **Run the contract test first**: `go test
./internal/supervisor/...`. The failure message tells you exactly
   what the new field/action requires (allowlist update, dispatch
   arm, AllActions append).

4. **Get a security review sign-off**. The supervisor is the security
   boundary; widening the RPC is a security-sensitive change. Use the
   `security-review` skill checklist (OWASP Top 5 + Go-specific
   sections).

5. **Run** `go test -race ./internal/supervisor/... ./internal/deps/...
&& make agent-workflow-checks`. Verify
   `lint-no-docker-socket-in-main` is still green.

---

## Common Mistakes

| Mistake                                                                                                   | Consequence                                                                                                                                                                                        |
| --------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Removing or moving the `DisallowUnknownFields()` call in `handleRPC`                                      | Contract test fails (AST scan); if you bypass the test by renaming the call, smuggled fields silently ride request bodies and become exploitable on the next server-side read                      |
| Adding a `Request` field "for future use" without an allowlist entry                                      | Contract test fails: "Request field (name) is not in the canonical {Action, DepID} set"; merge blocked until CHANGELOG + allowlist + security review are added                                     |
| Adding an `Action` constant without appending to `AllActions`                                             | `AllActions ↔ constant` cross-check in the contract test fails; runtime would still accept the new action but Validate would reject it                                                             |
| Echoing the raw `json.Decode` error in the response body                                                  | Reflected-disclosure of request body fragments; security regression. Always log raw, return `"request body could not be parsed"`                                                                   |
| Mounting the docker socket on the `lit-ledger` service in `docker-compose.yml`                            | `lint-no-docker-socket-in-main.sh` fails in explicit gates; the entire reason for the supervisor sidecar collapses                                                                                 |
| `USER root` in `docker/Dockerfile.supervisor` runtime stage                                               | Expands blast radius of any docker-daemon CVE; the supervisor MUST run as a non-root user with the docker gid added                                                                                |
| Letting a DepID through that contains `/`, `..`, or shell metacharacters                                  | `proto.Validate`'s regex catches it, but bypass attempts (e.g., by hand-crafting a Request without `Validate`) would reach the driver. Never bypass `Validate` — every server entry point calls it |
| Shrinking the `MaxBytesReader` cap is fine; raising it requires the same five-step gate as adding a field | Memory-exhaustion attack surface widens; CHANGELOG + security review                                                                                                                               |

- Calling `Status` without ever having called `Ensure`. `Status` only
  inspects existing containers; the supervisor will not create them on
  demand. The reconciler in
  [`internal/deps/reconciler.go`](../../../internal/deps/reconciler.go) is
  the canonical caller; UI-triggered `POST /api/deps/:id/ensure` is the
  operator path.

---

## Related Skills

- [supervisor-rpc-contract](../supervisor-rpc-contract/SKILL.md) — parent skill: the ten
  invariants.
- [security-review](../security-review/SKILL.md) — mandatory checklist
  for any RPC widening (playbook step 4).
- [dependency-autohost](../dependency-autohost/SKILL.md) — the Manager
  that dispatches to this RPC; see its playbook child for the
  add-a-dep steps.
