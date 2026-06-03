#!/usr/bin/env bash
# =============================================================================
# lint-stat-card-link.test.sh
#
# Self-test for scripts/lint-stat-card-link.sh. Builds throwaway git repos
# with fixture .tsx files under web/src/, runs the script from there, and
# asserts the expected exit code.
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
LINT_SCRIPT="$SCRIPT_DIR/lint-stat-card-link.sh"

if [[ ! -x "$LINT_SCRIPT" ]]; then
    echo "FATAL: $LINT_SCRIPT is not executable" >&2
    exit 1
fi

PASS=0
FAIL=0

pass() { echo "PASS: $1"; PASS=$((PASS + 1)); }
fail() { echo "FAIL: $1"; FAIL=$((FAIL + 1)); }

run_lint() {
    local dir="$1"
    local want_rc="${2:-}"
    local log rc=0
    log="$(mktemp)"
    (cd "$dir" && bash scripts/lint-stat-card-link.sh) >"$log" 2>&1 || rc=$?
    if [[ -n "$want_rc" && "$rc" != "$want_rc" ]]; then
        echo "--- lint output (rc=$rc, want=$want_rc) ---" >&2
        sed 's/^/    /' "$log" >&2
        echo "--- end ---" >&2
    fi
    rm -f "$log"
    echo "$rc"
}

make_fixture_repo() {
    local relpath="$1"
    local contents="$2"
    local tmp
    tmp="$(mktemp -d)"
    (
        cd "$tmp"
        git init -q
        git config user.email "test@example.com"
        git config user.name "Test"
        mkdir -p "web/src/$(dirname "$relpath")"
        printf '%s' "$contents" > "web/src/$relpath"
        mkdir -p scripts
        cp "$LINT_SCRIPT" scripts/lint-stat-card-link.sh
        chmod +x scripts/lint-stat-card-link.sh
        git add -A
        git commit -q -m "fixture"
    )
    printf '%s' "$tmp"
}

cleanup_repo() {
    local dir="$1"
    [[ -n "$dir" && -d "$dir" ]] && rm -rf "$dir"
}

# ---------------------------------------------------------------------------
# missing_link_wrapper — bare <StatCard> with nothing in the preceding
# 10 lines that looks like a link wrapper or escape.
# ---------------------------------------------------------------------------
test_missing_link_wrapper() {
    local tmp
    tmp="$(make_fixture_repo "pages/Bare.tsx" \
'function Bare() {
  return (
    <div>
      <StatCard title="Books" />
    </div>
  );
}
')"
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ $rc -eq 1 ]]; then
        pass "missing_link_wrapper"
    else
        fail "missing_link_wrapper (expected 1, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# static_opt_out_ok — `as="static"` is a documented escape hatch.
# ---------------------------------------------------------------------------
test_static_opt_out_ok() {
    local tmp
    tmp="$(make_fixture_repo "pages/Static.tsx" \
'function StaticPage() {
  return <StatCard as="static" title="Read-only" />;
}
')"
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "static_opt_out_ok"
    else
        fail "static_opt_out_ok (expected 0, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# link_wrapper_ok — ancestor <Link> within the 10-line window.
# ---------------------------------------------------------------------------
test_link_wrapper_ok() {
    local tmp
    tmp="$(make_fixture_repo "pages/Wrap.tsx" \
'function Wrap() {
  return (
    <Link to="/library">
      <StatCard title="Books" />
    </Link>
  );
}
')"
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "link_wrapper_ok"
    else
        fail "link_wrapper_ok (expected 0, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# to_prop_ok — `to="..."` on StatCard itself satisfies the guard.
# ---------------------------------------------------------------------------
test_to_prop_ok() {
    local tmp
    tmp="$(make_fixture_repo "pages/ToProp.tsx" \
'function Prop() {
  return (
    <StatCard
      to="/library"
      title="Books"
    />
  );
}
')"
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "to_prop_ok"
    else
        fail "to_prop_ok (expected 0, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# real_repo_clean — the current repo tree should be clean under the guard.
# ---------------------------------------------------------------------------
test_real_repo_clean() {
    local rc
    rc="$(run_lint "$REPO_ROOT" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "real_repo_clean"
    else
        fail "real_repo_clean (expected 0 on current tree, got $rc)"
    fi
}

# ---------------------------------------------------------------------------
# missing_web_src — absent frontend tree exits cleanly.
# ---------------------------------------------------------------------------
test_missing_web_src() {
    local tmp
    tmp="$(mktemp -d)"
    (
        cd "$tmp"
        git init -q
        git config user.email "test@example.com"
        git config user.name "Test"
        mkdir -p scripts
        cp "$LINT_SCRIPT" scripts/lint-stat-card-link.sh
        chmod +x scripts/lint-stat-card-link.sh
        git add -A
        git commit -q -m "fixture"
    )
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "missing_web_src"
    else
        fail "missing_web_src (expected 0, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# statcard_in_component_primitive_is_exempt — StatCard.tsx itself never fires.
# ---------------------------------------------------------------------------
test_statcard_primitive_exempt() {
    local tmp
    tmp="$(make_fixture_repo "components/StatCard.tsx" \
'export function StatCard() {
  return <StatCard title="bare inside primitive" />;
}
')"
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "statcard_primitive_exempt"
    else
        fail "statcard_primitive_exempt (expected 0, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# tests_dir_exempt — components/__tests__/** is exempt.
# ---------------------------------------------------------------------------
test_tests_dir_exempt() {
    local tmp
    tmp="$(make_fixture_repo "components/__tests__/StatCard.test.tsx" \
'function T() {
  return <StatCard title="bare in tests" />;
}
')"
    local rc
    rc="$(run_lint "$tmp" 0)"
    if [[ $rc -eq 0 ]]; then
        pass "tests_dir_exempt"
    else
        fail "tests_dir_exempt (expected 0, got $rc)"
    fi
    cleanup_repo "$tmp"
}

# ---------------------------------------------------------------------------
# data_attr_on_component_rejected — `data-stat-card-static="true"` on a
# <StatCard> callsite is not a supported source-level escape hatch.
# ---------------------------------------------------------------------------
test_data_attr_on_component_rejected() {
    local tmp
    tmp="$(make_fixture_repo "pages/DataAttr.tsx" \
'function DataAttrPage() {
  return <StatCard data-stat-card-static="true" title="Read-only" />;
}
')"
    local rc
    rc="$(run_lint "$tmp" 1)"
    if [[ $rc -eq 1 ]]; then
        pass "data_attr_on_component_rejected"
    else
        fail "data_attr_on_component_rejected (expected 1, got $rc)"
    fi
    cleanup_repo "$tmp"
}

test_grep_failure_is_hard_error() {
    local tmp fakebin log rc
    tmp="$(make_fixture_repo "pages/Clean.tsx" \
'function Clean() {
  return <div>Clean</div>;
}
')"
    fakebin="$(mktemp -d)"
    log="$(mktemp)"
    cat > "$fakebin/grep" <<'EOF'
#!/usr/bin/env bash
echo "fake grep failure" >&2
exit 2
EOF
    chmod +x "$fakebin/grep"

    rc=0
    (cd "$tmp" && PATH="$fakebin:$PATH" bash scripts/lint-stat-card-link.sh) >"$log" 2>&1 || rc=$?
    if [[ $rc -eq 2 ]] && grep -q "grep failed while scanning" "$log"; then
        pass "grep_failure_is_hard_error"
    else
        echo "--- lint output (rc=$rc) ---" >&2
        sed 's/^/    /' "$log" >&2
        echo "--- end ---" >&2
        fail "grep_failure_is_hard_error (expected exit 2 with diagnostic, got $rc)"
    fi
    rm -f "$log"
    rm -rf "$fakebin"
    cleanup_repo "$tmp"
}

test_missing_link_wrapper
test_static_opt_out_ok
test_link_wrapper_ok
test_to_prop_ok
test_data_attr_on_component_rejected
test_grep_failure_is_hard_error
test_real_repo_clean
test_missing_web_src
test_statcard_primitive_exempt
test_tests_dir_exempt

echo ""
echo "Results: $PASS passed, $FAIL failed"
if [[ $FAIL -gt 0 ]]; then
    exit 1
fi
exit 0
