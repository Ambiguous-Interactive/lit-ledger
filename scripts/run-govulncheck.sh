#!/usr/bin/env bash
# =============================================================================
# scripts/run-govulncheck.sh
#
# CI / pre-commit gate that runs `govulncheck -format json -tags fts5 ./...`
# and FAILS on any "called" vulnerability whose GO-ID is not present in
# scripts/govulncheck-suppress.yaml.
#
# Why a wrapper instead of bare `govulncheck`?
#   - govulncheck has no built-in suppression / allowlist.
#   - The suppression list records justification and a re-check date.
#     New findings fail closed.
#
# Output (always printed, regardless of pass/fail):
#   - Per-finding line: "<status>  <GO-ID>  <module>  <summary>"
#       status ∈ {SUPPRESSED, UNSUPPRESSED}.
#   - Final summary: "0 unsuppressed; N suppressed; M stale (see scripts/govulncheck-suppress.yaml)".
#
# Exit codes:
#   0  - All called vulnerabilities are listed in the suppression file
#        AND no suppression entry is older than GOVULNCHECK_STALE_FAIL_DAYS.
#   1  - At least one un-suppressed called vulnerability OR govulncheck
#        itself failed OR the suppression file is malformed OR a suppression
#        entry has review_by older than GOVULNCHECK_STALE_FAIL_DAYS days
#        in the past OR the entry's `module` does not match the actual
#        finding's call-graph modules.
#
# Environment variables:
#   GOTOOLCHAIN_OVERRIDE         - if "1", do NOT pin GOTOOLCHAIN. Default
#                                  behaviour exports the EXACT toolchain from
#                                  go.mod so the analysed stdlib matches CI's.
#                                  GOTOOLCHAIN=auto would not do this: it only
#                                  upgrades an older local toolchain, so a
#                                  developer on a NEWER Go than the pin would
#                                  scan a stdlib nobody deploys and see fewer
#                                  findings than CI. Set to "1" only when you
#                                  intentionally want to scan against the host
#                                  runtime's own stdlib.
#   GOVULNCHECK_STALE_FAIL_DAYS  - hard-fail threshold (default 90). When a
#                                  suppression entry's `review_by` is more
#                                  than this many days in the past, the
#                                  wrapper exits 1. Below the threshold but
#                                  past `review_by`, the wrapper warns and
#                                  surfaces the count in the summary line.
# =============================================================================

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
SUPPRESS_FILE="$SCRIPT_DIR/govulncheck-suppress.yaml"
STALE_FAIL_DAYS="${GOVULNCHECK_STALE_FAIL_DAYS:-90}"

if ! command -v govulncheck >/dev/null 2>&1; then
  echo "ERROR: govulncheck is not on PATH." >&2
  echo "Install with: bash scripts/install-govulncheck.sh golang.org/x/vuln/cmd/govulncheck@ef4cb2f7cae47fe3e21fc596455f694951867b29" >&2
  exit 1
fi

if ! command -v python3 >/dev/null 2>&1; then
  echo "ERROR: python3 is required to parse govulncheck JSON output." >&2
  exit 1
fi

if [[ ! -f "$SUPPRESS_FILE" ]]; then
  echo "ERROR: suppression file not found: $SUPPRESS_FILE" >&2
  exit 1
fi

# Pin GOTOOLCHAIN to the EXACT toolchain in go.mod so the stdlib govulncheck
# analyses is the one CI analyses.
#
# GOTOOLCHAIN=auto is NOT sufficient and was an active footgun: `auto` only
# switches toolchains when the local one is OLDER than the directive, so a
# developer whose Go is NEWER than the pin scans a stdlib nobody deploys. CI
# installs exactly the pinned toolchain (`setup-go` with `go-version-file:
# go.mod`), so the gate passed locally on go1.26.7 while failing in CI on
# go1.26.5 with seven stdlib findings. Pinning the exact version makes local
# and CI analyse the same stdlib, in both directions.
#
# Operators who genuinely want to scan against the host runtime can set
# GOTOOLCHAIN_OVERRIDE=1 and export GOTOOLCHAIN themselves before invoking.
if [[ "${GOTOOLCHAIN_OVERRIDE:-0}" != "1" ]]; then
  pinned_toolchain="$(awk '/^toolchain[[:space:]]+/ {print $2; exit}' "$REPO_ROOT/go.mod")"
  if [[ -z "$pinned_toolchain" ]]; then
    echo "ERROR: go.mod has no toolchain directive; cannot pin the stdlib under analysis." >&2
    echo "Add a patch-level toolchain directive so this gate is reproducible between local and CI." >&2
    exit 1
  fi
  export GOTOOLCHAIN="$pinned_toolchain"
  # govulncheck's package loader probes release tags with modules disabled.
  # In that mode Go uses the local binary even when GOTOOLCHAIN is set.
  pinned_go_root="$(go env GOROOT)"
  export GOROOT="$pinned_go_root"
  export PATH="$pinned_go_root/bin:$PATH"
fi

cd "$REPO_ROOT"

# Run govulncheck. Capture stdout (JSON stream) and stderr (diagnostic
# messages) into SEPARATE files so the JSON parser is never confused by
# stderr-side noise. On failure, the FULL stderr is surfaced (no
# truncation) prefixed with a clear marker — operators must see the real
# error, not the first 80 lines of it.
JSON_OUT="$(mktemp)"
ERR_OUT="$(mktemp)"
trap 'rm -f "$JSON_OUT" "$ERR_OUT"' EXIT

set +e
govulncheck -format json -tags fts5 ./... >"$JSON_OUT" 2>"$ERR_OUT"
GOVULN_EXIT=$?
set -e

# Exit codes per `govulncheck -h`:
#   0 = no vulnerabilities found
#   3 = called vulnerabilities found (we want to inspect, not fail outright)
#   anything else = govulncheck itself errored
if [[ "$GOVULN_EXIT" -ne 0 && "$GOVULN_EXIT" -ne 3 ]]; then
  echo "ERROR: govulncheck failed with exit $GOVULN_EXIT" >&2
  echo "=== govulncheck stderr ===" >&2
  cat "$ERR_OUT" >&2 || true
  echo "=== end govulncheck stderr ===" >&2
  exit 1
fi

# Hand the JSON stream + suppression file to a single Python program that
# does the parsing, classification, and reporting. Keeping the logic in
# one place avoids fragile awk/jq pipelines.
if ! python3 - "$JSON_OUT" "$SUPPRESS_FILE" "$STALE_FAIL_DAYS" <<'PYEOF'
import datetime
import json
import sys
from collections import defaultdict

import yaml

govulncheck_path = sys.argv[1]
suppress_path = sys.argv[2]
try:
    stale_fail_days = int(sys.argv[3])
except ValueError:
    print(
        f"ERROR: GOVULNCHECK_STALE_FAIL_DAYS must be an integer, got {sys.argv[3]!r}",
        file=sys.stderr,
    )
    sys.exit(1)
if stale_fail_days < 0:
    print(
        f"ERROR: GOVULNCHECK_STALE_FAIL_DAYS must be >= 0, got {stale_fail_days}",
        file=sys.stderr,
    )
    sys.exit(1)

today = datetime.date.today()


def fail(msg: str) -> None:
    print(f"ERROR: {msg}", file=sys.stderr)
    sys.exit(1)


# --- Parse the streamed govulncheck JSON output. Each top-level object is
#     one of {config, SBOM, progress, osv, finding}. --------------------
findings: list[dict] = []
osvs: dict[str, dict] = {}
try:
    with open(govulncheck_path, encoding="utf-8") as fh:
        content = fh.read().lstrip()
    decoder = json.JSONDecoder()
    idx = 0
    while idx < len(content):
        obj, end = decoder.raw_decode(content, idx)
        idx = end
        while idx < len(content) and content[idx] in " \n\r\t":
            idx += 1
        if "finding" in obj:
            findings.append(obj["finding"])
        elif "osv" in obj:
            osvs[obj["osv"]["id"]] = obj["osv"]
except (json.JSONDecodeError, OSError) as exc:
    fail(f"failed to parse govulncheck JSON: {exc}")


# --- A finding is "called" iff its top trace frame has a function symbol.
#     Bare-import findings (Information level in the text format) carry no
#     function name and are filtered before suppression matching. ------
called_by_osv: dict[str, list[dict]] = defaultdict(list)
for f in findings:
    trace = f.get("trace") or []
    if trace and trace[0].get("function"):
        called_by_osv[f["osv"]].append(f)


def modules_for(osv_id: str) -> list[str]:
    """Return every module that appears anywhere in the called_by_osv trace
    frames for `osv_id`. Used to verify the suppression entry's `module`
    field actually matches reality — the wrapper MUST NOT accept a
    suppression whose module string was typo'd or maliciously swapped."""
    seen: list[str] = []
    for f in called_by_osv[osv_id]:
        for frame in f.get("trace", []):
            mod = frame.get("module")
            if mod and mod not in seen:
                seen.append(mod)
    return seen


def primary_module(osv_id: str) -> str:
    mods = modules_for(osv_id)
    return mods[0] if mods else "<unknown>"


def summary_for(osv_id: str) -> str:
    return (osvs.get(osv_id) or {}).get("summary", "")


# --- Load the suppression file and validate every entry has the
#     required fields. Defaulting to {} keeps an empty file valid. --
try:
    with open(suppress_path, encoding="utf-8") as fh:
        suppress_doc = yaml.safe_load(fh) or {}
except (yaml.YAMLError, OSError) as exc:
    fail(f"failed to parse suppression file: {exc}")

if not isinstance(suppress_doc, dict):
    fail("suppression file must be a mapping with key 'suppressions'")

raw_entries = suppress_doc.get("suppressions") or []
if not isinstance(raw_entries, list):
    fail("'suppressions' must be a list")

REQUIRED_STRING_FIELDS = ("id", "module", "reason", "tracking_url")
REQUIRED_DATE_FIELDS = ("accepted_at", "review_by")


def parse_iso_date(value: object, field: str, osv_id: str) -> datetime.date:
    if isinstance(value, datetime.date) and not isinstance(value, datetime.datetime):
        # PyYAML auto-decodes plain YYYY-MM-DD into datetime.date already.
        return value
    if not isinstance(value, str) or not value:
        fail(f"suppression {osv_id!r} field {field!r} must be a YYYY-MM-DD date; got {value!r}")
    try:
        return datetime.date.fromisoformat(str(value))
    except ValueError as exc:
        fail(
            f"suppression {osv_id!r} field {field!r} is not a valid YYYY-MM-DD date: "
            f"{value!r} ({exc})"
        )


suppress_by_id: dict[str, dict] = {}
for entry in raw_entries:
    if not isinstance(entry, dict):
        fail(f"suppression entry must be a mapping; got {type(entry).__name__}")
    osv_id = str(entry.get("id") or "<missing id>")
    missing = [f for f in REQUIRED_STRING_FIELDS if not entry.get(f)]
    missing += [f for f in REQUIRED_DATE_FIELDS if entry.get(f) in (None, "")]
    if missing:
        fail(f"suppression entry {osv_id!r} missing required fields: {missing}")
    entry["accepted_at_date"] = parse_iso_date(entry["accepted_at"], "accepted_at", osv_id)
    entry["review_by_date"] = parse_iso_date(entry["review_by"], "review_by", osv_id)
    if entry["review_by_date"] < entry["accepted_at_date"]:
        fail(
            f"suppression {osv_id!r} review_by ({entry['review_by_date']}) is before "
            f"accepted_at ({entry['accepted_at_date']}); fix the dates"
        )
    if osv_id in suppress_by_id:
        fail(f"duplicate suppression entry for {osv_id}")
    suppress_by_id[osv_id] = entry


# --- Verify, for every suppression that matches a called finding, that
#     the entry's `module` field actually appears somewhere in the
#     finding's call-graph trace frames. A suppression with a wrong /
#     drifted / maliciously-swapped module is REJECTED so the YAML
#     cannot silently launder one advisory's allowlist into another. -
for osv_id, entry in suppress_by_id.items():
    if osv_id not in called_by_osv:
        continue
    actual = modules_for(osv_id)
    if entry["module"] not in actual:
        fail(
            f"mismatched module for {osv_id}: suppress says {entry['module']!r}, "
            f"finding says {actual!r}"
        )


# --- Classify every called finding and print a per-OSV row. ------------
unsuppressed: list[str] = []
suppressed: list[str] = []
unused_suppressions = set(suppress_by_id.keys())

print("govulncheck findings:")
for osv_id in sorted(called_by_osv):
    module = primary_module(osv_id)
    summary = summary_for(osv_id)
    if osv_id in suppress_by_id:
        suppressed.append(osv_id)
        unused_suppressions.discard(osv_id)
        print(f"  SUPPRESSED   {osv_id}  {module}  {summary}")
    else:
        unsuppressed.append(osv_id)
        print(f"  UNSUPPRESSED {osv_id}  {module}  {summary}")

if not called_by_osv:
    print("  (no called vulnerabilities found)")


# --- Stale review_by enforcement. Two tiers:
#       * past review_by (any amount) -> WARN, count in summary
#       * past review_by by > GOVULNCHECK_STALE_FAIL_DAYS -> FAIL hard
#     This converts the previous "review_by is just a comment" failure
#     mode into a real escalation contract. --------------------------
warn_stale: list[tuple[str, datetime.date, int]] = []
hard_stale: list[tuple[str, datetime.date, int]] = []
for osv_id, entry in suppress_by_id.items():
    review_by = entry["review_by_date"]
    if review_by >= today:
        continue
    days_overdue = (today - review_by).days
    if days_overdue > stale_fail_days:
        hard_stale.append((osv_id, review_by, days_overdue))
    else:
        warn_stale.append((osv_id, review_by, days_overdue))

print()
print(
    f"Summary: {len(unsuppressed)} unsuppressed; "
    f"{len(suppressed)} suppressed; "
    f"{len(warn_stale)} stale suppressions "
    f"(see {suppress_path})"
)

if warn_stale:
    print()
    print(
        "WARNING: suppression entries past review_by but within "
        f"{stale_fail_days}-day grace window:",
        file=sys.stderr,
    )
    for osv_id, review_by, days in sorted(warn_stale):
        print(f"  - {osv_id}: review_by={review_by} ({days} days overdue)", file=sys.stderr)

if unused_suppressions:
    print()
    print("WARNING: suppressions with no matching called finding (stale?):")
    for osv_id in sorted(unused_suppressions):
        print(f"  - {osv_id}")
    print("If the upstream fix is now available, bump the dependency and remove the entry.")

if hard_stale:
    print()
    print(
        f"FAIL: suppression entries past review_by by more than {stale_fail_days} days:",
        file=sys.stderr,
    )
    for osv_id, review_by, days in sorted(hard_stale):
        print(f"  - {osv_id}: review_by={review_by} ({days} days overdue)", file=sys.stderr)
    print(
        "Either bump the affected dependency to a fixed version, or re-justify "
        f"the suppression with a fresh review_by in {suppress_path}.",
        file=sys.stderr,
    )
    sys.exit(1)

if unsuppressed:
    print()
    print("FAIL: at least one un-suppressed called vulnerability is present.", file=sys.stderr)
    print("Either:", file=sys.stderr)
    print("  1) Bump the affected dependency to a fixed version, or", file=sys.stderr)
    print(
        f"  2) Add a justified entry to {suppress_path} "
        "(id / module / reason / tracking_url / accepted_at / review_by).",
        file=sys.stderr,
    )
    sys.exit(1)

print()
print("OK: no un-suppressed called vulnerabilities.")
PYEOF
then
  # Surface stderr from the prior govulncheck run on parser failure too,
  # so the operator never has to dig for the underlying error.
  if [[ -s "$ERR_OUT" ]]; then
    echo "=== govulncheck stderr ===" >&2
    cat "$ERR_OUT" >&2
    echo "=== end govulncheck stderr ===" >&2
  fi
  exit 1
fi
