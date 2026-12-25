#!/usr/bin/env bash
# scripts/weekly-review/browser-specs.sh
# The extracted spec-list splitting from the weekly-improvement.yml
# browser lanes: read the WEEKLY_BROWSER_SPECS env var (one
# whitespace-separated line of Playwright spec filenames, the shape the
# workflow defines), and print one spec per line. Callers capture the
# output with a status-checked command substitution — `specs_raw=$(...)`,
# whose failure `set -e` enforces — and then mapfile the lines into an
# argv array; a process substitution would swallow the nonzero exit and
# let an empty selection run (or vacuously pass) the whole lane. The
# split rules are the `read -ra` semantics the inline heredocs used —
# one input line, whitespace delimiters, no dedup — now testable outside
# Actions, and an empty selection fails.
set -euo pipefail

read -ra specs <<<"${WEEKLY_BROWSER_SPECS:-}"
if ((${#specs[@]} == 0)); then
  echo "browser-specs: WEEKLY_BROWSER_SPECS must list at least one spec" >&2
  exit 1
fi
printf '%s\n' "${specs[@]}"
