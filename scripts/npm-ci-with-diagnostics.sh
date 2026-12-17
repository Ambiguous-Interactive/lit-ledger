#!/usr/bin/env bash
set -euo pipefail

readonly install_log=npm-ci-install.log
readonly diagnostics=npm-ci-install-diagnostics.json

set +e
npm ci 2>&1 | tee "$install_log"
pipestatus=("${PIPESTATUS[@]}")
npm_ci_rc=${pipestatus[0]}
tee_rc=${pipestatus[1]}
set -e

npm_ci_succeeded=false
if [[ "$npm_ci_rc" -eq 0 ]]; then
    npm_ci_succeeded=true
fi

cat > "$diagnostics" <<EOF
{
  "npmCiExitCode": ${npm_ci_rc},
  "teeExitCode": ${tee_rc},
  "succeeded": ${npm_ci_succeeded},
  "logPath": "${install_log}"
}
EOF

if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
    {
        echo "### Frontend npm ci diagnostics"
        echo ""
        echo "- npm_ci_exit_code=${npm_ci_rc}"
        echo "- tee_exit_code=${tee_rc}"
        echo "- diagnostics_file=${diagnostics}"
        echo "- install_log=${install_log}"
    } >> "$GITHUB_STEP_SUMMARY"
fi

if [[ "$tee_rc" -ne 0 ]]; then
    echo "::error::npm ci diagnostics capture failed (tee exit code ${tee_rc})"
    exit "$tee_rc"
fi

if [[ "$npm_ci_rc" -ne 0 ]]; then
    echo "::error::npm ci failed (see ${install_log} and ${diagnostics})"
    exit "$npm_ci_rc"
fi
