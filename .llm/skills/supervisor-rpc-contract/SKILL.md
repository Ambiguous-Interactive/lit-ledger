---
name: "supervisor-rpc-contract"
description: "The lit-ledger ⇄ supervisor RPC stays narrow forever — adding a field, an action, or a path argument requires CHANGELOG opt-in plus contract-test allowlist plus security review"
metadata:
  trigger: "lit-ledger-supervisor, supervisor.Client, proto.Request, proto.Action, proto.AllActions, ActionEnsure, ActionStatus, ActionStop, ActionRestart, DisallowUnknownFields, MaxBytesReader, supervisor.sock, dockerdriver, dockerspecs, rpc_contract_test, supervisor security boundary, lint-no-docker-socket-in-main, lint-runtime-gid-shared, RUNTIME_GID"
  category: "feature"
---

**Trigger**: When modifying
[`internal/supervisor/proto/proto.go`](../../../internal/supervisor/proto/proto.go),
[`internal/supervisor/server.go`](../../../internal/supervisor/server.go),
[`internal/supervisor/client.go`](../../../internal/supervisor/client.go),
[`cmd/supervisor/`](../../../cmd/supervisor), or [`docker/Dockerfile.supervisor`](../../../docker/Dockerfile.supervisor).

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
   [`proto.Request`](../../../internal/supervisor/proto/proto.go#L88-L94)
   has EXACTLY `Action` (`Action`) and `DepID` (`string`). Adding a
   field requires (a) a CHANGELOG opt-in entry; (b) updating
   [`internal/supervisor/rpc_contract_test.go`](../../../internal/supervisor/rpc_contract_test.go)'s
   `approvedExtraRequestFields` allowlist with a rationale comment;
   (c) a security review.

2. **Action allowlist**.
   [`proto.AllActions`](../../../internal/supervisor/proto/proto.go#L68-L73)
   enumerates every `Action` constant declared in the proto package.
   The contract test cross-references the constant block against the
   slice; a missing entry fails CI.

3. **DisallowUnknownFields**. `server.go`'s `handleRPC` MUST call
   `dec.DisallowUnknownFields()` on the JSON decoder
   ([`server.go:267-272`](../../../internal/supervisor/server.go#L267-L272)).
   The contract test asserts the call's presence via AST. Without it,
   a smuggled `{"imagePath": "/etc/shadow"}` would silently ride the
   request body and become exploitable the moment a future server
   reads it.

4. **Body cap**. The handler wraps `r.Body` with
   `http.MaxBytesReader(w, r.Body, maxRPCBodyBytes)` (4096 bytes) AND
   sets `httpSrv.MaxHeaderBytes = 4096`
   ([`server.go:163-180`](../../../internal/supervisor/server.go#L163-L180)).
   The canonical request is two short JSON strings; anything larger is
   either a bug or a memory-exhaustion attack.

5. **DepID character set**.
   [`proto.Validate`](../../../internal/supervisor/proto/proto.go#L124-L137)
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
   ([`server.go:273-287`](../../../internal/supervisor/server.go#L273-L287)).
   Clients see `"request body could not be parsed"`; the server logs
   the full error WITHOUT the raw body. The raw `err` from
   `json.Decoder.Decode` can include fragments of the request body
   (e.g. `json: unknown field "<smuggled-secret>"`); echoing it is a
   reflected-disclosure surface.

9. **Socket permissions**. The unix socket is created with mode
   `0o660` inside `/run/lit-ledger`. `/run/lit-ledger` is chowned at
   image build time to `supervisor:runtime` mode `0o770` (see
   [`docker/Dockerfile.supervisor`](../../../docker/Dockerfile.supervisor));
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
   [`scripts/lint-runtime-gid-shared.sh`](../../../scripts/lint-runtime-gid-shared.sh)
   (matching defaults + `addgroup -g` consumption + compose
   build-arg forwarding).

10. **Non-root container**.
    [`docker/Dockerfile.supervisor`](../../../docker/Dockerfile.supervisor)
    runs as a non-root user with the docker gid added. NEVER `USER root` in
    the runtime stage — running the supervisor as root
    expands the blast radius of any future container-escape vuln in
    the docker daemon library.

## Why

The supervisor holds the Docker socket; any widening of the RPC surface, any
input-validation gap, any error-leak vector, becomes full host compromise. The
contract test
[`internal/supervisor/rpc_contract_test.go`](../../../internal/supervisor/rpc_contract_test.go)
is the LOAD-BEARING enforcement layer — anything not asserted there is
invisible to future reviewers. Treat the test as part of the security
boundary, not an afterthought. The concrete failure modes, the five-step
change gate, the enforcement-layer table, and the common-mistakes table live
in [supervisor-rpc-contract-changes](../supervisor-rpc-contract-changes/SKILL.md).

## Children

| Child                                                                          | Covers                                                                                 |
| ------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------- |
| [supervisor-rpc-contract-changes](../supervisor-rpc-contract-changes/SKILL.md) | Failure-mode Why, enforcement layers, the five-step RPC-widening gate, common mistakes |

---

## Related Skills

- [supervisor-rpc-contract-changes](../supervisor-rpc-contract-changes/SKILL.md) — the change playbook any RPC widening must run.
- [dependency-autohost](../dependency-autohost/SKILL.md) — the Manager contract that dispatches to this RPC in ModeAuto.
- [settings-registry](../settings-registry/SKILL.md) — `dep.*.mode=auto` triggers a supervisor `ActionEnsure` call.
- [security-review](../security-review/SKILL.md) — mandatory checklist for any RPC widening; treat every change here as security-sensitive.
- [calibre-integration](../calibre-integration/SKILL.md) — one of the two managed deps the supervisor knows how to start; its adapter at [`internal/deps/calibre/manager.go`](../../../internal/deps/calibre/manager.go) is the canonical caller of `supervisor.Client`.
