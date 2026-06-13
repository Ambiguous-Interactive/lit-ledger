# Skill: Shell Scripting

<!-- trigger: shell, bash, sh, script, ci, hook | Writing portable shell scripts for CI/hooks | Feature -->

**Trigger**: When writing shell scripts for CI/CD pipelines, git hooks,
or build automation.

---

## When to Use

- Git hooks (pre-commit, pre-push)
- CI/CD workflow steps
- Build and deployment scripts

## When NOT to Use

- Complex logic (use Python or Go instead)
- Anything Windows-only (use PowerShell)

---

## Script Template

```bash
#!/usr/bin/env bash
set -euo pipefail

# Brief description of what this script does

readonly SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

main() {
    # Script logic here
    echo "Done."
}

main "$@"
```

## Rules

1. **Always use `set -euo pipefail`** at the top
2. **Quote all variables** — `"$var"` not `$var`
3. **Use `[[ ]]`** for conditionals, not `[ ]`
4. **Use `$(command)`** not backticks
5. **Use `readonly`** for constants
6. **Use `local`** for function variables
7. **Use `--` separator** before file arguments in git/CLI tools
8. **Handle signals** for cleanup: `trap cleanup EXIT`
9. **Use source-aware `shellcheck`** to lint: `shellcheck -x script.sh`
10. **Never use `((var++))` with `set -e`** — use `var=$((var + 1))`
11. **Pair indirect-invocation suppressions**: If a function is invoked
    indirectly (for example via `trap`, test harness stub, or shim-only
    helper), use `# shellcheck disable=SC2317,SC2329` (both codes together)
    so lint behavior is stable across shellcheck versions
12. **Snapshot `PIPESTATUS` before reading multiple indices** —
    `var=${PIPESTATUS[0]}` is itself a one-command pipeline that resets
    `PIPESTATUS` to `(0)`, so a subsequent `var2=${PIPESTATUS[1]}` reads
    from the assignment, not the original pipeline. Always snapshot in a
    single statement:

    ```bash
    cmd_a | cmd_b
    pipestatus=("${PIPESTATUS[@]}")
    rc_a=${pipestatus[0]}
    rc_b=${pipestatus[1]}
    ```

    Enforced repo-wide by `assert_no_consecutive_pipestatus_reads` in
    `scripts/lib/contract-assertions.sh`. The detector flags ANY line
    that reads `${PIPESTATUS[...]}` (scalar assignment, indexed-array
    element, `[[ ]]` test, `printf -v`, command-substitution, `eval`
    string, or any other context), not just `<name>=` assignment forms,
    accepts any bash-legal subscript (`[0]`, `[$i]`, `[idx]`, etc.), and
    catches parameter-expansion modifier forms (`${PIPESTATUS[0]:-0}`
    default, `${PIPESTATUS[0]:+x}` alternate, `${PIPESTATUS[0]##*}` /
    `%x` strip, `${PIPESTATUS[0]:0:1}` substring, `${!PIPESTATUS[0]}`
    indirect, `${#PIPESTATUS[0]}` length). Heredoc bodies are exempt —
    they expand once at heredoc-start so multiple reads in the body
    observe the same PIPESTATUS. Two reads on consecutive logical lines
    record one `consecutive-pipestatus-reads` failure; two reads in
    separate statements on a single logical line (split by
    `;`/`&&`/`||`) record one `multi-read-single-line` failure.
    Backslash-continuation joins are a single statement and are NOT
    flagged unless the joined text also contains an explicit
    statement separator. The workflow-level scanner additionally catches
    the multi-line `if:` form
    (`if:\n  ${{ false }}`) at both job-level and step-level — see the
    `guard-disabled` failure kind. Coverage also includes
    trailing-inline-comment variants on the `if:` line itself
    (`if: # comment\n  ${{ false }}` and `if: ${{ false }} # comment`),
    via a YAML-spec-correct comment-strip (`[[:space:]]+#.*$`) applied
    to the working copy before if-recognition (literal-string forms
    like `if:#nocomment` — no whitespace before `#` — are correctly
    preserved). The scanner is self-tested via in-memory YAML fixture
    probes wired into the same suite. Wired into
    `scripts/workflow-contracts.test.sh` (against `.github/workflows/ci.yml`
    plus a sweep over every tracked `.github/workflows/*.yml` and
    `.github/workflows/*.yaml`) and
    `scripts/shell-lint-contracts.test.sh` (across tracked
    `scripts/*.sh`, `.githooks/pre-{commit,push}`, and
    `.devcontainer/*.sh`).

13. **Contract-test temp paths must preserve recorded failures** — in
    scripts that source `scripts/lib/contract-assertions.sh`, prefer
    `contract_assign_temp_file` / `contract_assign_temp_dir` over raw
    `mktemp` for stderr captures and synthetic fixtures; this is enforced
    by `assert_no_raw_mktemp_in_contract_script`. Do not call
    failure-recording helpers inside `$(...)`, `<(...)`, `>(...)`, or
    explicit `( ... )` groups: these run in subshell contexts, so
    mutations to `CONTRACT_FAILURES` are lost. The subshell-helper shape is enforced by
    `assert_no_contract_helpers_in_command_substitution`.
    In selftest helpers that write synthetic fixtures (e.g. a fake
    Makefile), shadow the global file-path variable with `local` (e.g.
    `local MAKEFILE`) and immediately assign it to the fixture path so
    all callees and any `contract_record_failure` in the function see
    the synthetic path — not the real file — without requiring an
    explicit prefix on every subshell invocation. Fixture directories
    must NOT be deleted before `contract_record_failure` and before the
    comparison step; on every failure path call `contract_finish` without
    prior cleanup (include `"fixture retained: $path"` in the diagnostic
    so developers can inspect the fixture); clean up with
    `rm -r -- "$tmpdir"` only at the end of the success path.

## Portable Patterns

```bash
# Safe arithmetic (works with set -e)
count=$((count + 1))

# Null-delimited file iteration
git diff --cached --name-only -z | while IFS= read -r -d '' file; do
    echo "Processing: $file"
done

# Check if command exists
if command -v rg &>/dev/null; then
    rg "pattern"
else
    grep -rn "pattern"
fi
```

---

## Related Skills

- [git-safe-operations](./git-safe-operations.md)
- [validate-before-commit](./validate-before-commit.md)
