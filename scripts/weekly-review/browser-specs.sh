#!/usr/bin/env bash
# scripts/weekly-review/browser-specs.sh
# The extracted spec-list splitting from the weekly-improvement.yml
# browser lanes: read the WEEKLY_BROWSER_SPECS env var (one
# whitespace-separated line of Playwright spec filenames, the shape the
# workflow defines), and print one spec per line so callers can mapfile
# it into an argv array. The split rules are the `read -ra` semantics
# the inline heredocs used — one input line, whitespace delimiters, no
# dedup — now testable outside Actions, and an empty selection fails
# instead of silently running (or vacuously passing) every lane.
set -euo pipefail

read -ra specs <<<"${WEEKLY_BROWSER_SPECS:-}"
if ((${#specs[@]} == 0)); then
  echo "browser-specs: WEEKLY_BROWSER_SPECS must list at least one spec" >&2
  exit 1
fi
printf '%s\n' "${specs[@]}"
