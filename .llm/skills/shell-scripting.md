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
