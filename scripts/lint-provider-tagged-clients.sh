#!/usr/bin/env bash
# =============================================================================
# lint-provider-tagged-clients.sh
#
# Forever-enforcement guard for the outbound HTTP tagging invariant: every
# *http.Client constructed under the provider-facing packages MUST go
# through observability.NewProviderClient (or NewProviderClientWithTimeout)
# so the resulting OTel spans carry a `provider` attribute. This drives
# the per-provider drill-down in the Latency dashboard and the
# internal/external scope filter on /api/otel/spans.
#
# Scope (production code only — `*_test.go` excluded):
#   internal/sources/         — connector clients (Calibre, Google Books, etc.)
#   internal/recommendations/ — TasteDive, provider LLM, etc.
#   internal/integrations/    — MEGA and similar
#   internal/notifications/   — SNS, web push
#   internal/llm/             — Ollama, embeddings
#   internal/metadata/        — provider metadata enrichers
#   internal/api/             — handler-level outbound calls (rare; gate
#                              still applies)
#
# Algorithm:
#   For each `*.go` file in scope (excluding `*_test.go`), grep every line
#   that introduces a literal `&http.Client{`, a bare `http.Client{`
#   (without the `&`), or `http.DefaultClient`. A line is OK if it ALSO
#   contains `NewProviderClient` (the helper the file uses to wrap the
#   underlying Client) OR carries the explicit allowlist comment marker
#   `observability-lint-allow:` on the same line. Anything else is a
#   violation.
#
# Allowlist:
#   For sites that genuinely cannot use the helper (e.g. the OTLP
#   preflight inside `internal/observability/otel.go` — already outside
#   the scoped set above; kept here for completeness), append a same-line
#   comment of the form:
#
#       client := &http.Client{Transport: t} // observability-lint-allow: <reason>
#
#   Use this ONLY when the construction is genuinely outside the
#   observability path itself. New adoption sites should wrap via
#   observability.NewProviderClient instead.
#
# Exits:
#   0 — every in-scope construction either uses NewProviderClient or
#       carries an allow-comment.
#   1 — at least one offender. Each offender is printed as
#       `<path>:<line>: <line text>` followed by the remediation pointer
#       to .llm/skills/otel-first-logging/SKILL.md.
#
# Run via:
#   make lint-provider-tagged-clients
#   bash scripts/lint-provider-tagged-clients.sh
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

RED=$'\033[0;31m'
GREEN=$'\033[0;32m'
NC=$'\033[0m'

fail() {
    printf '%s[lint-provider-tagged-clients] %s%s\n' "$RED" "$1" "$NC" >&2
}
pass_note() {
    printf '%s[lint-provider-tagged-clients] %s%s\n' "$GREEN" "$1" "$NC" >&2
}

cd "$REPO_ROOT"

SCOPES=(
    internal/sources
    internal/recommendations
    internal/integrations
    internal/notifications
    internal/llm
    internal/metadata
    internal/api
)

# Build the candidate-files list scoped to existing directories so a
# yet-to-land package doesn't make the lint shout about a missing path.
candidate_dirs=()
for dir in "${SCOPES[@]}"; do
    if [[ -d "$dir" ]]; then
        candidate_dirs+=("$dir")
    fi
done

if [[ ${#candidate_dirs[@]} -eq 0 ]]; then
    pass_note "OK: no in-scope directories present (nothing to lint)"
    exit 0
fi

# `grep -rn` lists every matching `path:line:content` triple. We keep the
# regex narrow enough to catch the three construction shapes the helper
# replaces, but loose enough to fire on `c := &http.Client{}` and
# `clients := []*http.Client{...}` alike. The downstream filter discards
# lines that already mention the helper or carry the allow-comment.
matches="$(grep -rn --include='*.go' --exclude='*_test.go' \
    -E '(&http\.Client\{|http\.DefaultClient|^[[:space:]]*http\.Client\{|[[:space:]]http\.Client\{)' \
    "${candidate_dirs[@]}" || true)"

if [[ -z "$matches" ]]; then
    pass_note "OK: no in-scope file constructs *http.Client outside NewProviderClient"
    exit 0
fi

violations=""
while IFS= read -r line; do
    [[ -z "$line" ]] && continue
    # The grep output is `path:lineno:content`. Strip the prefix so
    # comment-detection inspects only the source content, not a "//"
    # that happens to appear in the path.
    content="${line#*:}"
    content="${content#*:}"
    # Trim leading whitespace.
    trimmed="${content#"${content%%[![:space:]]*}"}"
    # Skip comment-only lines: a line whose source body starts with `//`
    # or `*` is a doc comment quoting the construction shape, not actual
    # construction. The lint targets executable code only.
    case "$trimmed" in
        '//'*) continue ;;
        '*'*) continue ;;
    esac
    # Skip lines that already go through the helper — every adoption
    # site reads `observability.NewProviderClient(...)` on the same line
    # as the assignment, which is the form we expect.
    if printf '%s' "$line" | grep -q 'NewProviderClient'; then
        continue
    fi
    # Allowlist escape hatch — explicit per-site rationale.
    if printf '%s' "$line" | grep -q 'observability-lint-allow:'; then
        continue
    fi
    violations+="$line"$'\n'
done <<< "$matches"

if [[ -z "$violations" ]]; then
    pass_note "OK: every in-scope *http.Client construction is provider-tagged or allowlisted"
    exit 0
fi

fail "FAIL: found *http.Client construction(s) that bypass observability.NewProviderClient"
printf '%s\n' "$violations" >&2
cat >&2 <<'EOF'

Outbound HTTP clients in the provider-facing packages MUST go through
observability.NewProviderClient(name) (or NewProviderClientWithTimeout)
so spans carry a `provider` attribute, enabling per-provider drill-down
in the Latency dashboard and the internal/external scope filter on
/api/otel/spans.

Remediation:
  - Replace `&http.Client{Timeout: d}` with
    `observability.NewProviderClientWithTimeout("<name>", nil, d)`.
  - Replace `&http.Client{Transport: t}` with
    `observability.NewProviderClient("<name>", t)`.
  - Replace `http.DefaultClient` (rare in production code) with the
    same helper.
  - For genuine exceptions (e.g. an observability-internal preflight
    that cannot self-instrument), append the same-line escape hatch
    `// observability-lint-allow: <reason>` and include the rationale
    in your PR description.

See:
  - .llm/skills/otel-first-logging/SKILL.md "Outbound HTTP clients" rule
  - internal/observability/httpclient.go (NewProviderClient,
    NewProviderClientWithTimeout)

EOF
exit 1
