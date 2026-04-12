#!/usr/bin/env bash
set -euo pipefail

readonly INSTALL_HOOKS_SCRIPT="scripts/install-hooks.sh"

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

assert_contains() {
    local file="$1"
    local pattern="$2"
    local message="$3"
    if ! grep -Eq "$pattern" "$file"; then
        fail "$message"
    fi
}

[[ -f "$INSTALL_HOOKS_SCRIPT" ]] || fail "missing $INSTALL_HOOKS_SCRIPT"

assert_contains "$INSTALL_HOOKS_SCRIPT" 'stage_safe_alias=.*git rev-parse --show-toplevel' "install-hooks must define stage-safe alias with repo-root discovery"
assert_contains "$INSTALL_HOOKS_SCRIPT" 'stage_safe_alias=.*scripts/stage-safe\.sh' "install-hooks must define stage-safe alias to invoke scripts/stage-safe.sh"
assert_contains "$INSTALL_HOOKS_SCRIPT" 'git config alias\.stage-safe "[$]stage_safe_alias"' "install-hooks must configure git alias.stage-safe from stage_safe_alias"

tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT INT TERM

mkdir -p "$tmpdir/scripts" "$tmpdir/.githooks" "$tmpdir/bin" "$tmpdir/internal" "$tmpdir/subdir"
cp scripts/install-hooks.sh "$tmpdir/scripts/install-hooks.sh"
cp scripts/stage-safe.sh "$tmpdir/scripts/stage-safe.sh"
chmod +x "$tmpdir/scripts/install-hooks.sh" "$tmpdir/scripts/stage-safe.sh"

cat > "$tmpdir/.githooks/pre-commit" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF

cat > "$tmpdir/.githooks/pre-push" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF

chmod +x "$tmpdir/.githooks/pre-commit" "$tmpdir/.githooks/pre-push"

cat > "$tmpdir/bin/make" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

for arg in "$@"; do
    if [[ "$arg" == "check-dev-reliability-deps" ]]; then
        exit 0
    fi
done

echo "unexpected make invocation: $*" >&2
exit 64
EOF
chmod +x "$tmpdir/bin/make"

cat > "$tmpdir/bin/npm" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

if [[ "$#" -ne 2 || "${1:-}" != "run" || "${2:-}" != "preflight:all-early" ]]; then
    echo "stage-safe must run: npm run preflight:all-early" >&2
    exit 64
fi

exit 0
EOF
chmod +x "$tmpdir/bin/npm"

(
    set -euo pipefail
    cd "$tmpdir"

    git init --initial-branch=main >/dev/null 2>&1

    if ! PATH="$tmpdir/bin:$PATH" bash scripts/install-hooks.sh >/dev/null 2>&1; then
        fail "install-hooks must succeed when dependency preflight passes"
    fi

    alias_value="$(git config alias.stage-safe || true)"
    if [[ "$alias_value" != *'git rev-parse --show-toplevel'* ]]; then
        fail "install-hooks must persist stage-safe alias with repo-root discovery"
    fi

    cat > internal/example.go <<'EOF'
package internal

func Example() {}
EOF

    (
        cd subdir
        if ! PATH="$tmpdir/bin:$PATH" git stage-safe -- internal/example.go >/dev/null 2>&1; then
            fail "git stage-safe alias must work when invoked from repository subdirectories"
        fi
    )

    if ! git diff --cached --name-only | grep -qx 'internal/example.go'; then
        fail "git stage-safe alias must stage requested paths"
    fi

    git reset --quiet HEAD -- internal/example.go

    cat > internal/another.go <<'EOF'
package internal

func Another() {}
EOF

    (
        cd subdir
        if ! PATH="$tmpdir/bin:$PATH" git stage-safe -- internal/example.go internal/another.go >/dev/null 2>&1; then
            fail "git stage-safe alias must forward all provided paths"
        fi
    )

    staged_paths="$(git diff --cached --name-only | sort)"
    expected_paths=$'internal/another.go\ninternal/example.go'
    if [[ "$staged_paths" != "$expected_paths" ]]; then
        fail "git stage-safe alias must stage all requested paths"
    fi

    git reset --quiet HEAD -- internal/example.go internal/another.go
    rm -f .githooks/pre-commit .githooks/pre-push

    if ! PATH="$tmpdir/bin:$PATH" bash scripts/install-hooks.sh >/dev/null 2>&1; then
        fail "install-hooks must succeed even when no hook files are present"
    fi
)

echo "install hooks contracts passed"
