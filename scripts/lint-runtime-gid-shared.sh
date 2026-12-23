#!/usr/bin/env bash
# =============================================================================
# lint-runtime-gid-shared.sh
#
# Forever-enforcement guard for the supervisor sidecar's socket-permission
# contract:
#
#   The shared 'runtime' group MUST have the SAME numeric gid in both the
#   lit-ledger main image (docker/Dockerfile) and the supervisor sidecar
#   image (docker/Dockerfile.supervisor). The supervisor chowns
#   /run/lit-ledger to supervisor:runtime mode 0o770 and creates the socket
#   inside it with mode 0o660. The main image's appuser must be a member of
#   the SAME numeric gid to traverse the directory and dial the socket.
#
#   Without this lint, each Dockerfile previously created its 'supervisor'
#   or 'appgroup' with `addgroup -S`, which assigns a build-time-random gid.
#   Two random gids never collide; appuser in the main image then hits
#   EACCES on the 0o770 dir, which Linux surfaces as ENOENT through
#   connect(2) — observable as `dial unix /run/lit-ledger/supervisor.sock:
#   no such file or directory` on the lit-ledger side. This was Bug 5 in the
#   "five UI/infra defects" plan.
#
# This script asserts THREE invariants, with line-numbered diagnostics on
# any violation:
#
#   1. Both Dockerfiles declare `ARG RUNTIME_GID=<value>` with the SAME
#      default value (otherwise the implicit `docker compose build` defaults
#      drift apart silently).
#   2. Both Dockerfiles consume the ARG via an `addgroup -g "${RUNTIME_GID}"`
#      invocation — otherwise the ARG is decorative and the actual gid is
#      still random.
#   3. docker/docker-compose.yml forwards `RUNTIME_GID` as a build arg to
#      BOTH the `lit-ledger` and `lit-ledger-supervisor` services, so an
#      operator overriding RUNTIME_GID in their environment overrides BOTH
#      images in lockstep (not just one).
#
# Project shell-lint contract notes (see .llm/context.md):
#   - `set -euo pipefail`.
#   - `grep` exit 2+ MUST be treated as a hard error, never conflated with
#     the exit-1 "no match" branch (otherwise an invalid regex silently
#     passes the lint). We funnel every grep call through `grep_line` /
#     `grep_count` helpers that classify rc explicitly.
#
# Exits:
#   0 — all three invariants hold.
#   1 — at least one invariant violated; remediation message printed to
#       stderr.
#
# Run via:
#   make lint-runtime-gid-shared
#   bash scripts/lint-runtime-gid-shared.sh
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

DOCKERFILE_MAIN="$REPO_ROOT/docker/Dockerfile"
DOCKERFILE_SUPERVISOR="$REPO_ROOT/docker/Dockerfile.supervisor"
COMPOSE_FILE="$REPO_ROOT/docker/docker-compose.yml"

RED=$'\033[0;31m'
GREEN=$'\033[0;32m'
NC=$'\033[0m'

fail() {
    printf '%s[lint-runtime-gid-shared] %s%s\n' "$RED" "$1" "$NC" >&2
}
pass_note() {
    printf '%s[lint-runtime-gid-shared] %s%s\n' "$GREEN" "$1" "$NC" >&2
}

# grep_line PATTERN FILE — return the first matching line:lineno (line:N\tcontent)
# rc=0 found / rc=1 not-found / rc=2+ hard grep error (treated as caller fault).
# We deliberately split rc=1 from rc>=2 so a bad regex / unreadable file
# does not silently masquerade as "pattern absent" (per project contract).
grep_line() {
    local pattern="$1" file="$2" out rc
    set +e
    out="$(grep -nE -- "$pattern" "$file" 2>/dev/null | head -n 1)"
    rc=$?
    set -e
    if [[ $rc -ge 2 ]]; then
        fail "internal: grep failed with rc=$rc on $file (pattern: $pattern)"
        exit 1
    fi
    if [[ $rc -eq 0 && -n "$out" ]]; then
        printf '%s\n' "$out"
        return 0
    fi
    return 1
}

# extract_arg_default DOCKERFILE — print the integer default of `ARG RUNTIME_GID=N`,
# or fail with a clear message. Anchors to start-of-line to avoid matching
# the literal token inside a comment.
extract_arg_default() {
    local file="$1" line value lineno
    if ! line="$(grep_line '^[[:space:]]*ARG[[:space:]]+RUNTIME_GID=' "$file")"; then
        fail "FAIL: $file does not declare 'ARG RUNTIME_GID=<value>'"
        fail "  Add: ARG RUNTIME_GID=1100 (must match the other Dockerfile)"
        return 1
    fi
    lineno="${line%%:*}"
    # The captured line looks like: "27:ARG RUNTIME_GID=1100"
    # Strip the "<lineno>:" prefix, then the "ARG RUNTIME_GID=" prefix.
    value="${line#*:}"
    value="${value#*RUNTIME_GID=}"
    # Strip trailing comments / whitespace.
    value="${value%%[[:space:]]*}"
    value="${value%%#*}"
    if ! [[ "$value" =~ ^[0-9]+$ ]]; then
        fail "FAIL: $file:$lineno: ARG RUNTIME_GID default '$value' is not an integer"
        return 1
    fi
    printf '%s\t%s\n' "$value" "$lineno"
    return 0
}

# assert_addgroup_consumes_arg DOCKERFILE — verify the file invokes
# `addgroup -g "${RUNTIME_GID}" runtime` (or single-quoted equivalent).
# Without this, ARG RUNTIME_GID is decorative and the actual gid is still
# random/system-assigned, defeating the whole point of the contract.
assert_addgroup_consumes_arg() {
    local file="$1"
    if ! grep_line 'addgroup[[:space:]]+-g[[:space:]]+"\$\{RUNTIME_GID\}"[[:space:]]+runtime' "$file" >/dev/null; then
        fail "FAIL: $file does not contain 'addgroup -g \"\${RUNTIME_GID}\" runtime'"
        fail "  The ARG must be consumed by an explicit-gid addgroup; otherwise"
        fail "  the runtime group's gid is build-time-random and the two images"
        fail "  cannot share access to /run/lit-ledger."
        return 1
    fi
    return 0
}

# assert_compose_forwards_arg COMPOSE_FILE SERVICE — verify the named
# service's `build.args:` block (specifically — NOT `environment:` or
# any other sibling key) forwards RUNTIME_GID. The previous version
# greped `^\s+RUNTIME_GID:` anywhere in the service block, which would
# silently pass if a future refactor moved RUNTIME_GID from `build.args`
# to `environment` — a regression vector that breaks the build-time
# contract (the gid must be baked into the image, not injected at run).
#
# Implementation: a single-pass awk that tracks indent depth and
# remembers the most recent indent->key mapping at each level. We assert
# RUNTIME_GID: appears at exactly the (services > <svc> > build > args)
# path. Awk failure is surfaced as a hard error per project grep contract.
assert_compose_forwards_arg() {
    local file="$1" target="$2"
    local awk_out awk_rc
    set +e
    awk_out="$(awk -v target="$target" '
        BEGIN { in_services = 0; svc = ""; in_build = 0; in_args = 0; svc_indent = -1; build_indent = -1; args_indent = -1 }
        # Strip trailing CR for safety on CRLF files.
        { sub(/\r$/, "") }
        # Skip blank/comment-only lines so they do not reset indent tracking.
        /^[[:space:]]*(#|$)/ { next }
        {
            # Compute leading-space count (the YAML indent of this line).
            line = $0
            match(line, /^[ ]*/)
            indent = RLENGTH
            content = substr(line, indent + 1)

            # Reset deeper context when this line outdents past it.
            if (in_args && indent <= args_indent) { in_args = 0; args_indent = -1 }
            if (in_build && indent <= build_indent) { in_build = 0; build_indent = -1; in_args = 0; args_indent = -1 }
            if (svc != "" && indent <= svc_indent) { svc = ""; svc_indent = -1; in_build = 0; build_indent = -1; in_args = 0; args_indent = -1 }
            if (in_services && indent == 0) { in_services = 0; svc = ""; svc_indent = -1; in_build = 0; in_args = 0 }

            # Top-level "services:" (indent 0).
            if (indent == 0 && content ~ /^services:[[:space:]]*$/) { in_services = 1; next }
            if (!in_services) { next }

            # Per-service header: indent > 0 and key matches target name.
            # Service block lives at the FIRST nesting level under services.
            if (svc == "" && content ~ /^[A-Za-z_][A-Za-z0-9_-]*:[[:space:]]*$/) {
                key = content; sub(/:.*/, "", key)
                if (key == target) { svc = key; svc_indent = indent }
                next
            }
            if (svc == "") { next }
            if (svc != target) { next }

            # build: header inside the target service.
            if (!in_build && indent > svc_indent && content ~ /^build:[[:space:]]*$/) {
                in_build = 1; build_indent = indent; next
            }
            if (!in_build) { next }

            # args: header inside build.
            if (!in_args && indent > build_indent && content ~ /^args:[[:space:]]*$/) {
                in_args = 1; args_indent = indent; next
            }
            if (!in_args) { next }

            # Inside build.args: look for RUNTIME_GID: <something>.
            if (indent > args_indent && content ~ /^RUNTIME_GID:[[:space:]]/) {
                printf "FOUND %d %s\n", NR, content
                exit 0
            }
        }
    ' "$file" 2>/dev/null)"
    awk_rc=$?
    set -e
    if [[ $awk_rc -ge 2 ]]; then
        fail "internal: awk failed with rc=$awk_rc scanning '$target' service block in $file"
        return 1
    fi
    if [[ -z "$awk_out" ]]; then
        # Differentiate "service missing" from "RUNTIME_GID missing under build.args"
        # to give the operator a sharper remediation hint.
        local svc_present rc2
        set +e
        printf '%s' "$(awk -v target="$target" '
            BEGIN { in_services = 0 }
            { sub(/\r$/, "") }
            /^[[:space:]]*(#|$)/ { next }
            {
                match($0, /^[ ]*/)
                indent = RLENGTH
                content = substr($0, indent + 1)
                if (indent == 0 && content ~ /^services:[[:space:]]*$/) { in_services = 1; next }
                if (in_services && indent > 0 && content ~ /^[A-Za-z_][A-Za-z0-9_-]*:[[:space:]]*$/) {
                    key = content; sub(/:.*/, "", key)
                    if (key == target) { print "yes"; exit 0 }
                }
            }
        ' "$file" 2>/dev/null)" >/dev/null
        rc2=$?
        svc_present="$(awk -v target="$target" '
            BEGIN { in_services = 0 }
            { sub(/\r$/, "") }
            /^[[:space:]]*(#|$)/ { next }
            {
                match($0, /^[ ]*/)
                indent = RLENGTH
                content = substr($0, indent + 1)
                if (indent == 0 && content ~ /^services:[[:space:]]*$/) { in_services = 1; next }
                if (in_services && indent > 0 && content ~ /^[A-Za-z_][A-Za-z0-9_-]*:[[:space:]]*$/) {
                    key = content; sub(/:.*/, "", key)
                    if (key == target) { print "yes"; exit 0 }
                }
            }
        ' "$file" 2>/dev/null)"
        set -e
        if [[ $rc2 -ge 2 ]]; then
            fail "internal: awk failed with rc=$rc2 while diagnosing missing-service for '$target'"
            return 1
        fi
        if [[ "$svc_present" != "yes" ]]; then
            fail "FAIL: $file does not declare a '$target' service"
            return 1
        fi
        fail "FAIL: $file: '$target' service does not forward RUNTIME_GID under build.args:"
        fail "  RUNTIME_GID MUST be a build-time arg (baked into the image), NOT an"
        fail "  environment variable; the runtime gid is fixed when 'addgroup -g'"
        fail "  runs in the Dockerfile, so injecting it at runtime is a no-op."
        fail "  Add: build.args.RUNTIME_GID: \"\${RUNTIME_GID:-1100}\""
        return 1
    fi
    return 0
}

# -- File presence ----------------------------------------------------------
for f in "$DOCKERFILE_MAIN" "$DOCKERFILE_SUPERVISOR" "$COMPOSE_FILE"; do
    if [[ ! -f "$f" ]]; then
        fail "required file missing: $f"
        exit 1
    fi
done

# -- Invariant 1: ARG RUNTIME_GID present + matching defaults ---------------
exit_code=0
main_pair=""
sup_pair=""
if ! main_pair="$(extract_arg_default "$DOCKERFILE_MAIN")"; then
    exit_code=1
fi
if ! sup_pair="$(extract_arg_default "$DOCKERFILE_SUPERVISOR")"; then
    exit_code=1
fi

if [[ $exit_code -eq 0 ]]; then
    main_default="${main_pair%%$'\t'*}"
    main_lineno="${main_pair##*$'\t'}"
    sup_default="${sup_pair%%$'\t'*}"
    sup_lineno="${sup_pair##*$'\t'}"
    if [[ "$main_default" != "$sup_default" ]]; then
        fail "FAIL: ARG RUNTIME_GID defaults differ"
        fail "  $DOCKERFILE_MAIN:$main_lineno: $main_default"
        fail "  $DOCKERFILE_SUPERVISOR:$sup_lineno: $sup_default"
        fail "  Both files MUST share the same default; otherwise an unqualified"
        fail "  'docker compose build' produces two different runtime gids and"
        fail "  the supervisor socket becomes unreachable from the main image."
        exit_code=1
    fi
fi

# -- Invariant 2: addgroup -g "${RUNTIME_GID}" runtime in both files --------
if ! assert_addgroup_consumes_arg "$DOCKERFILE_MAIN"; then
    exit_code=1
fi
if ! assert_addgroup_consumes_arg "$DOCKERFILE_SUPERVISOR"; then
    exit_code=1
fi

# -- Invariant 3: compose forwards RUNTIME_GID to BOTH services -------------
if ! assert_compose_forwards_arg "$COMPOSE_FILE" "lit-ledger"; then
    exit_code=1
fi
if ! assert_compose_forwards_arg "$COMPOSE_FILE" "lit-ledger-supervisor"; then
    exit_code=1
fi

if [[ $exit_code -ne 0 ]]; then
    cat >&2 <<'EOF'

Remediation:
  1. Declare `ARG RUNTIME_GID=1100` near the top of the runtime stage in
     BOTH docker/Dockerfile and docker/Dockerfile.supervisor.
  2. Consume it via `addgroup -g "${RUNTIME_GID}" runtime` (then
     `addgroup appuser runtime` in the main image, or `adduser -S -G runtime
     supervisor` in the supervisor image).
  3. Forward it from docker/docker-compose.yml under both services'
     `build.args` blocks: `RUNTIME_GID: "${RUNTIME_GID:-1100}"`.
  4. After re-building, run `docker volume rm lit-ledger_supervisor-socket`
     once to drop the stale chown from any previous build, then
     `docker compose up --build`.

See: .llm/skills/dependency-autohost/SKILL.md (invariant #9),
     .llm/skills/supervisor-rpc-contract/SKILL.md (section 9 Socket permissions).
EOF
    exit 1
fi

pass_note "OK: RUNTIME_GID is shared across both Dockerfiles and forwarded by docker-compose.yml"
exit 0
