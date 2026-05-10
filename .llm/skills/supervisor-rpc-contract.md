# Skill: Supervisor RPC Contract

<!-- trigger: lit-ledger-supervisor, supervisor.Client, proto.Request, proto.Action, proto.AllActions, ActionEnsure, ActionStatus, ActionStop, ActionRestart, DisallowUnknownFields, MaxBytesReader, supervisor.sock, dockerdriver, dockerspecs, rpc_contract_test, supervisor security boundary, lint-no-docker-socket-in-main, lint-runtime-gid-shared, RUNTIME_GID | The lit-ledger ⇄ supervisor RPC stays narrow forever — adding a field, an action, or a path argument requires CHANGELOG opt-in plus contract-test allowlist plus security review | Feature -->

**Trigger**: When modifying
[`internal/supervisor/proto/proto.go`](../../internal/supervisor/proto/proto.go),
[`internal/supervisor/server.go`](../../internal/supervisor/server.go),
[`internal/supervisor/client.go`](../../internal/supervisor/client.go),
[`cmd/supervisor/`](../../cmd/supervisor/), or
[`docker/Dockerfile.supervisor`](../../docker/Dockerfile.supervisor).

**Audience**: Any contributor — human or LLM — touching the unix-socket
RPC that the lit-ledger main process uses to ask the supervisor sidecar
to start, stop, or status a managed dependency.

---

## The Invariant

The supervisor sidecar holds the Docker socket. Every byte of input it
accepts from lit-ledger is a potential lift point for full host
compromise. The RPC surface MUST simultaneously satisfy ALL of the
following — a regression on any of them re-opens the very risks the
sidecar was built to contain:

1. **Two-field Request**.
   [`proto.Request`](../../internal/supervisor/proto/proto.go#L88-L94)
   has EXACTLY `Action` (`Action`) and `DepID` (`string`). Adding a
   field requires (a) a CHANGELOG opt-in entry; (b) updating
   [`internal/supervisor/rpc_contract_test.go`](../../internal/supervisor/rpc_contract_test.go)'s
   `approvedExtraRequestFields` allowlist with a rationale comment;
   (c) a security review.

2. **Action allowlist**.
   [`proto.AllActions`](../../internal/supervisor/proto/proto.go#L68-L73)
   enumerates every `Action` constant declared in the proto package.
   The contract test cross-references the constant block against the
   slice; a missing entry fails CI.

3. **DisallowUnknownFields**. `server.go`'s `handleRPC` MUST call
   `dec.DisallowUnknownFields()` on the JSON decoder
   ([`server.go:267-272`](../../internal/supervisor/server.go#L267-L272)).
   The contract test asserts the call's presence via AST. Without it,
   a smuggled `{"imagePath": "/etc/shadow"}` would silently ride the
   request body and become exploitable the moment a future server
   reads it.

4. **Body cap**. The handler wraps `r.Body` with
   `http.MaxBytesReader(w, r.Body, maxRPCBodyBytes)` (4096 bytes) AND
   sets `httpSrv.MaxHeaderBytes = 4096`
   ([`server.go:163-180`](../../internal/supervisor/server.go#L163-L180)).
   The canonical request is two short JSON strings; anything larger is
   either a bug or a memory-exhaustion attack.

5. **DepID character set**.
   [`proto.Validate`](../../internal/supervisor/proto/proto.go#L124-L137)
   enforces `^[a-z0-9][a-z0-9_-]{0,30}$`. Restricting the alphabet
   means a DepID can never contain shell metacharacters, path
   separators, or whitespace — defense in depth on top of the
   server-side allowlist check.

6. **Per-DepID concurrency**. The Docker driver (`dockerdriver.go`)
   serializes Ensure/Stop/Restart/Status per DepID via a per-id mutex.
   One in-flight verb per DepID at a time — concurrent ensures of the
   same dep would race on the docker compose state.

7. **No user-controlled paths**. The supervisor refuses to act on
   bind-mount paths, image tags, or extra args from RPC. Per-dep
   configuration (image tag, library path, mounts) lives in
   environment variables on the supervisor container itself; the RPC
   carries ONLY `Action` + `DepID`. lit-ledger cannot smuggle Docker
   arguments because it does not pass any.

8. **Sanitized errors**. JSON-decode errors are NEVER echoed in the
   response body verbatim
   ([`server.go:273-287`](../../internal/supervisor/server.go#L273-L287)).
   Clients see `"request body could not be parsed"`; the server logs
   the full error WITHOUT the raw body. The raw `err` from
   `json.Decoder.Decode` can include fragments of the request body
   (e.g. `json: unknown field "<smuggled-secret>"`); echoing it is a
   reflected-disclosure surface.

9. **Socket permissions**. The unix socket is created with mode
   `0o660` inside `/run/lit-ledger`. `/run/lit-ledger` is chowned at
   image build time to `supervisor:runtime` mode `0o770` (see
   [`docker/Dockerfile.supervisor`](../../docker/Dockerfile.supervisor));
   the supervisor binary additionally `MkdirAll`s + `Chmod`s the dir to
   `0o770` on every `Listen()` so stale ownership from prior installs
   self-heals across volume resets. The parent directory is `Lstat`'d
   before `MkdirAll` to refuse symlinks. Both containers MUST be built
   with the same `RUNTIME_GID` build arg (default `1100`) — the
   supervisor's primary group is `runtime`, the main image's `appuser`
   joins the same numeric gid as a supplementary group; the directory
   group bit + socket group bit together form the auth surface (no
   token-based authn — process boundaries are the trust boundary). This
   is the ONLY cross-container access path; a gid mismatch surfaces as
   `dial unix /run/lit-ledger/supervisor.sock: no such file or directory`.
   Parent-dir chmod policy is strict by default. A dev-only relaxed mode
   (`SUPERVISOR_SOCKET_DIR_CHMOD_POLICY=relaxed`) may continue on parent-dir
   chmod permission errors for bind-mounted paths, but socket-file chmod
   failures remain fatal.
   Enforced by
   [`scripts/lint-runtime-gid-shared.sh`](../../scripts/lint-runtime-gid-shared.sh)
   (matching defaults + `addgroup -g` consumption + compose
   build-arg forwarding).

10. **Non-root container**.
    [`docker/Dockerfile.supervisor`](../../docker/Dockerfile.supervisor)
    runs as a non-root user with the docker gid added. NEVER `USER
root` in the runtime stage — running the supervisor as root
    expands the blast radius of any future container-escape vuln in
    the docker daemon library.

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
[`internal/supervisor/rpc_contract_test.go`](../../internal/supervisor/rpc_contract_test.go)
is the LOAD-BEARING enforcement layer — anything not asserted there is
invisible to future reviewers. Treat the test as part of the security
boundary, not an afterthought.

---

## Enforcement Layers

| Layer                                                                                                   | What it catches                                                                                                                     | Runner                                    |
| ------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------- |
| Go test [`internal/supervisor/rpc_contract_test.go`](../../internal/supervisor/rpc_contract_test.go)    | `Request` struct field set; `AllActions` ↔ Action constant alignment; presence of `DisallowUnknownFields` in `handleRPC` (AST scan) | `go test ./internal/supervisor/...`       |
| Go test [`internal/supervisor/proto/proto_test.go`](../../internal/supervisor/proto/proto_test.go)      | `Validate` rejects empty DepID, bad character sets, unknown actions; round-trip JSON shape                                          | `go test ./internal/supervisor/proto/...` |
| Go test [`internal/supervisor/server_test.go`](../../internal/supervisor/server_test.go)                | Body cap (HTTP 413), header cap, DisallowUnknownFields enforcement (HTTP 400), allowlist rejection, sanitized error messages        | `go test ./internal/supervisor/...`       |
| Go test [`internal/supervisor/dockerdriver_test.go`](../../internal/supervisor/dockerdriver_test.go)    | Per-DepID lock, name-conflict, substring-safe label/filter                                                                          | `go test ./internal/supervisor/...`       |
| Shell lint [`scripts/lint-no-docker-socket-in-main.sh`](../../scripts/lint-no-docker-socket-in-main.sh) | `lit-ledger` service in `docker-compose.yml` MUST NOT mount the Docker socket                                                       | pre-push                                  |
| Shell lint [`scripts/lint-runtime-gid-shared.sh`](../../scripts/lint-runtime-gid-shared.sh)             | Both Dockerfiles share `ARG RUNTIME_GID=`, consume it via `addgroup -g`, and compose forwards it to BOTH services                   | pre-push, `agent-workflow-checks`         |

Skill size ceiling enforced by `make lint-skill-sizes` (≤300 lines).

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
| Mounting the docker socket on the `lit-ledger` service in `docker-compose.yml`                            | `lint-no-docker-socket-in-main.sh` fails on pre-push; the entire reason for the supervisor sidecar collapses                                                                                       |
| `USER root` in `docker/Dockerfile.supervisor` runtime stage                                               | Expands blast radius of any docker-daemon CVE; the supervisor MUST run as a non-root user with the docker gid added                                                                                |
| Letting a DepID through that contains `/`, `..`, or shell metacharacters                                  | `proto.Validate`'s regex catches it, but bypass attempts (e.g., by hand-crafting a Request without `Validate`) would reach the driver. Never bypass `Validate` — every server entry point calls it |
| Shrinking the `MaxBytesReader` cap is fine; raising it requires the same five-step gate as adding a field | Memory-exhaustion attack surface widens; CHANGELOG + security review                                                                                                                               |

- Calling `Status` without ever having called `Ensure`. `Status` only
  inspects existing containers; the supervisor will not create them on
  demand. The reconciler in
  [`internal/deps/reconciler.go`](../../internal/deps/reconciler.go) is
  the canonical caller; UI-triggered `POST /api/deps/:id/ensure` is the
  operator path.

---

## Related Skills

- [dependency-autohost](./dependency-autohost.md) — the Manager
  contract that dispatches to this RPC in ModeAuto. The Manager is the
  consumer; this skill governs the transport.
- [settings-registry](./settings-registry.md) — `dep.*.mode=auto`
  triggers a supervisor `ActionEnsure` call; the settings layer is the
  user-facing surface for that decision.
- [security-review](./security-review.md) — mandatory checklist for
  any RPC widening. The supervisor is a security boundary; treat
  every change here as security-sensitive.
- [calibre-integration](./calibre-integration.md) — one of the two
  managed deps the supervisor knows how to start; its adapter at
  [`internal/deps/calibre/manager.go`](../../internal/deps/calibre/manager.go)
  is the canonical caller of `supervisor.Client`.
