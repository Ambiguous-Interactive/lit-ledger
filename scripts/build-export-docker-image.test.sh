#!/usr/bin/env bash
set -euo pipefail

# Behavior fixtures for scripts/build-export-docker-image.sh (O6b, #373).
# The real build needs a Docker runtime, which the devcontainer lacks, so
# these fixtures stand in a fake docker on PATH and prove:
#
#   - the builder runs `docker build` with the export directory as the
#     build context and the production Dockerfile;
#   - a failing docker build fails the builder;
#   - a directory that is not an export (no docker/Dockerfile) and a
#     wrong argument count fail closed.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

readonly BUILDER_SCRIPT="scripts/build-export-docker-image.sh"
readonly EXPECTED_DOCKERFILE="docker/Dockerfile"
readonly EXPECTED_TAG="lit-ledger-export:export-gate"

contract_init "public-export Docker image builder behavior"

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assign_fixture_temp_dir() {
    local out_var="$1"
    local description="$2"
    if ! contract_assign_temp_dir "$out_var" "$description" "$BUILDER_SCRIPT" "tempdir" \
        "${TMPDIR:-/tmp}/build-export-docker-image-XXXXXX"; then
        contract_finish
    fi
}

tmpdir=""
assign_fixture_temp_dir tmpdir "export docker builder fixture temp dir must be creatable"
trap 'rm -rf "$tmpdir"' EXIT

# make_export_dir <dir>: lays out the part of an export the builder
# checks before invoking docker.
make_export_dir() {
    local dir="$1"
    mkdir -p "$dir/docker"
    printf 'FROM alpine:3.25\n' >"$dir/docker/Dockerfile"
    printf '{"schema":1}\n' >"$dir/.public-export.json"
}

# fake_docker <dir> <exit-code>: writes a docker stand-in that records
# its working directory and arguments, then exits with the given code.
fake_docker() {
    local dir="$1" exit_code="$2"
    mkdir -p "$dir"
    cat >"$dir/docker" <<EOF
#!/usr/bin/env bash
printf '%s\n' "\$PWD" >"$dir/docker-cwd"
printf '%s\n' "\$@" >"$dir/docker-args"
exit $exit_code
EOF
    chmod +x "$dir/docker"
}

# --- Case: the builder runs docker in the export directory -------------------

export_dir="$tmpdir/export"
make_export_dir "$export_dir"
fake_docker "$tmpdir/fake-bin" 0
output="$(PATH="$tmpdir/fake-bin:$PATH" bash "$REPO_ROOT/$BUILDER_SCRIPT" "$export_dir" 2>&1)" \
    || builder_rc=$?
builder_rc="${builder_rc:-0}"
if [[ "$builder_rc" -ne 0 ]]; then
    printf '%s\n' "$output" | sed 's/^/    /' >&2
    fail "the builder must succeed when docker build succeeds"
fi
if [[ "$(cat "$tmpdir/fake-bin/docker-cwd")" != "$export_dir" ]]; then
    fail "docker build must run with the export directory as its working directory"
fi
if mapfile -t args <"$tmpdir/fake-bin/docker-args" &&
    [[ "${args[0]}" == "build" &&
        "${args[1]}" == "--file" && "${args[2]}" == "$EXPECTED_DOCKERFILE" &&
        "${args[3]}" == "--tag" && "${args[4]}" == "$EXPECTED_TAG" &&
        "${args[5]}" == "." ]]; then
    :
else
    fail "docker must be invoked as 'build --file $EXPECTED_DOCKERFILE --tag $EXPECTED_TAG .': $(cat "$tmpdir/fake-bin/docker-args")"
fi

# --- Case: a failing docker build fails the builder --------------------------

export_dir="$tmpdir/export-failing"
make_export_dir "$export_dir"
fake_docker "$tmpdir/fake-bin-failing" 1
output="$(PATH="$tmpdir/fake-bin-failing:$PATH" bash "$REPO_ROOT/$BUILDER_SCRIPT" "$export_dir" 2>&1)" \
    || failing_rc=$?
failing_rc="${failing_rc:-0}"
if [[ "$failing_rc" -eq 0 ]]; then
    fail "a failing docker build must fail the builder"
fi

# --- Case: a directory that is not an export fails closed --------------------

not_export="$tmpdir/not-export"
mkdir -p "$not_export"
fake_docker "$tmpdir/fake-bin-missing" 0
output="$(PATH="$tmpdir/fake-bin-missing:$PATH" bash "$REPO_ROOT/$BUILDER_SCRIPT" "$not_export" 2>&1)" \
    || missing_rc=$?
missing_rc="${missing_rc:-0}"
if [[ "$missing_rc" -eq 0 ]]; then
    fail "a directory without docker/Dockerfile must fail the builder"
fi
if [[ "$output" != *"must be a public-export directory holding .public-export.json"* ]]; then
    fail "a non-export directory must be explained: $output"
fi
if [[ -e "$tmpdir/fake-bin-missing/docker-cwd" ]]; then
    fail "docker must not run for a directory that is not an export"
fi

# --- Case: a Dockerfile without the export marker is not an export ----------

unmarked_export="$tmpdir/unmarked-export"
mkdir -p "$unmarked_export/docker"
printf 'FROM alpine:3.25\n' >"$unmarked_export/docker/Dockerfile"
fake_docker "$tmpdir/fake-bin-unmarked" 0
output="$(PATH="$tmpdir/fake-bin-unmarked:$PATH" bash "$REPO_ROOT/$BUILDER_SCRIPT" "$unmarked_export" 2>&1)" \
    || unmarked_rc=$?
unmarked_rc="${unmarked_rc:-0}"
if [[ "$unmarked_rc" -eq 0 ]]; then
    fail "a directory without the provenance marker must fail the builder"
fi
if [[ "$output" != *"must be a public-export directory holding .public-export.json"* ]]; then
    fail "a directory without the export marker must be explained: $output"
fi
if [[ -e "$tmpdir/fake-bin-unmarked/docker-cwd" ]]; then
    fail "docker must not run for a directory without the export marker"
fi

# --- Case: wrong argument count fails closed ---------------------------------

fake_docker "$tmpdir/fake-bin-args" 0
output="$(PATH="$tmpdir/fake-bin-args:$PATH" bash "$REPO_ROOT/$BUILDER_SCRIPT" 2>&1)" \
    || args_rc=$?
args_rc="${args_rc:-0}"
if [[ "$args_rc" -ne 2 ]]; then
    fail "a builder invocation without <export-dir> must exit 2"
fi
if [[ "$output" != *"usage: scripts/build-export-docker-image.sh <export-dir>"* ]]; then
    fail "a wrong argument count must print the usage: $output"
fi

echo "PASS: public-export Docker image builder behavior fixtures"
contract_finish
