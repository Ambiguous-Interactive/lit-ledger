#!/usr/bin/env bash
# =============================================================================
# scripts/check-dep-images.sh
#
# Reachability probe for the auto-host dep image tags pinned in
# docker/docker-compose.dependencies.yml. Hits Docker Hub's per-tag
# manifest API for every "image: repo:tag" entry and exits non-zero on
# any 404 / network failure so the operator who bumped a tag (or the
# dependabot PR that proposed one) gets an actionable signal BEFORE
# merge instead of the "creating container ... No such image" surface
# from the supervisor.
#
# Source-of-truth for the tag list is
# docker/docker-compose.dependencies.yml; the image_tag_consistency
# contract test asserts that file stays in lockstep with
# internal/supervisor/dockerspecs.go's defaults, so a pass here implies
# the supervisor's pre-pull will succeed too.
#
# Docker Hub returns:
#   200 → tag exists; OK.
#   404 → tag does not exist; FAIL with the file:tag.
#   429 → rate-limited; honour `Retry-After` and try once more.
#   5xx → transient backend error; FAIL with rerun guidance.
#
# Run via:
#   make check-dep-images
#   bash scripts/check-dep-images.sh
# =============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

DEPS_FILE="$REPO_ROOT/docker/docker-compose.dependencies.yml"

RED=$'\033[0;31m'
GREEN=$'\033[0;32m'
NC=$'\033[0m'

fail() {
    printf '%s[check-dep-images] %s%s\n' "$RED" "$1" "$NC" >&2
}

if [[ ! -f "$DEPS_FILE" ]]; then
    fail "deps file missing: $DEPS_FILE"
    exit 1
fi

# Mirror lint-deps-yaml-services.sh's grep/awk approach (no yq dep): pull
# every "image: repo:tag" line from the services block. Strip optional
# inline comments and surrounding whitespace. The leading 4-space indent
# is the per-service nested mapping indent; the awk pattern is anchored
# so a top-level "image:" key (which compose v2 does not support but a
# malformed file might contain) is ignored.
mapfile -t IMAGES < <(awk '
    /^[[:space:]]*#/ { next }
    /^    image:[[:space:]]*/ {
        sub(/^[[:space:]]*image:[[:space:]]*/, "")
        sub(/[[:space:]]*#.*$/, "")
        sub(/[[:space:]]+$/, "")
        if (length($0) > 0) print
    }
' "$DEPS_FILE")

if [[ ${#IMAGES[@]} -eq 0 ]]; then
    fail "no image: entries found in $DEPS_FILE"
    exit 1
fi

if ! command -v curl >/dev/null 2>&1; then
    fail "curl not on PATH; cannot probe Docker Hub"
    exit 1
fi

reachable=0
unreachable=0
total=${#IMAGES[@]}

# probe_image hits Docker Hub's per-tag manifest endpoint and prints
# the resulting status code (and Retry-After seconds for 429s) on
# stdout. The output shape is `<status> <retry_after>` separated by a
# space; retry_after is `0` when missing so the caller can always read
# the second field. Curl writes headers + status to a temp file via
# `--dump-header`; we extract the HTTP status (the trailing digits on
# the first response line) and the Retry-After header (numeric or
# HTTP-date — for an HTTP-date we default to 30s which is what
# Docker Hub returns in practice). Network errors that produce no HTTP
# response surface as `000`.
probe_image() {
    local url="$1"
    local hdr_file body_file curl_rc status retry_after
    hdr_file="$(mktemp)"
    body_file="$(mktemp)"
    set +e
    curl --silent --show-error --max-time 15 \
        --dump-header "$hdr_file" \
        --output "$body_file" \
        --write-out '%{http_code}' \
        "$url" >"$body_file.code" 2>/dev/null
    curl_rc=$?
    set -e
    status="$(cat "$body_file.code" 2>/dev/null || echo "000")"
    retry_after="$(awk '
        BEGIN { IGNORECASE = 1 }
        /^retry-after:[[:space:]]*[0-9]+/ {
            gsub(/[^0-9]/, "", $2); print $2; exit
        }
    ' "$hdr_file" 2>/dev/null || true)"
    if [[ -z "$retry_after" ]]; then
        retry_after=0
    fi
    rm -f "$hdr_file" "$body_file" "$body_file.code"
    # Curl exit codes >0 with no HTTP response (e.g. DNS failure,
    # connection refused) yield status="000".
    if [[ -z "$status" ]] || [[ "$status" == "0" ]]; then
        status="000"
    fi
    if [[ "$curl_rc" -ne 0 ]] && [[ "$status" == "000" ]]; then
        status="000"
    fi
    printf '%s %s' "$status" "$retry_after"
}

for image_ref in "${IMAGES[@]}"; do
    # repo:tag → repo (strip last colon-segment). Repos like
    # "linuxserver/calibre" (slash-separated) are preserved; tag-less
    # entries (no colon) are rejected because the deps file MUST
    # always pin a tag.
    if [[ "$image_ref" != *:* ]]; then
        fail "FAIL: $image_ref in $DEPS_FILE is missing a tag (repo:tag form is required)"
        unreachable=$((unreachable + 1))
        continue
    fi
    repo="${image_ref%:*}"
    tag="${image_ref##*:}"

    # Docker Hub's library/* shorthand: bare names like "ollama" are
    # actually "library/ollama". Pinned dep images all use the
    # publisher/repo form (linuxserver/calibre, ollama/ollama) so we
    # don't normalise here, but a future single-segment repo would need
    # the library/ prefix. Refuse rather than silently 404.
    if [[ "$repo" != */* ]]; then
        repo="library/$repo"
    fi

    url="https://hub.docker.com/v2/repositories/${repo}/tags/${tag}/"
    probe_result="$(probe_image "$url")"
    status="${probe_result% *}"
    retry_after="${probe_result#* }"

    # 429 retry: honour Retry-After (default 30s) and re-probe ONCE.
    # Docker Hub's anonymous pull-rate quota recovers in seconds, so a
    # single retry is sufficient; multiple retries would only mask a
    # legitimately-throttled CI run.
    if [[ "$status" == "429" ]]; then
        if [[ "$retry_after" -le 0 ]]; then
            retry_after=30
        fi
        printf '%s[check-dep-images] WARN: 429 rate-limit on %s; sleeping %ss then retrying once%s\n' "$RED" "$image_ref" "$retry_after" "$NC" >&2
        sleep "$retry_after"
        probe_result="$(probe_image "$url")"
        status="${probe_result% *}"
    fi

    case "$status" in
        200)
            printf '%s[check-dep-images] OK: %s reachable on Docker Hub%s\n' "$GREEN" "$image_ref" "$NC"
            reachable=$((reachable + 1))
            ;;
        404)
            fail "FAIL: ${DEPS_FILE}:${image_ref} tag not found on Docker Hub (status 404, url=$url)"
            unreachable=$((unreachable + 1))
            ;;
        429)
            fail "FAIL: $image_ref still rate-limited after retry (status 429, url=$url); rerun later or wait out Docker Hub's quota window"
            unreachable=$((unreachable + 1))
            ;;
        5*)
            fail "FAIL: $image_ref transient Docker Hub error (status $status, url=$url); rerun the workflow"
            unreachable=$((unreachable + 1))
            ;;
        *)
            fail "FAIL: $image_ref unreachable on Docker Hub (status $status, url=$url)"
            cat >&2 <<EOF

Remediation:
  1. Verify the tag exists at https://hub.docker.com/r/${repo}/tags
  2. If the tag is wrong: edit docker/docker-compose.dependencies.yml
     AND internal/supervisor/dockerspecs.go (defaultCalibreImage /
     defaultOllamaImage) to a real tag. The image_tag_consistency
     contract test will block any drift between those locations.
  3. If your network blocks Docker Hub: run with --max-time bypass or
     skip this check in your local workflow; CI nightly will still
     catch the drift.
EOF
            unreachable=$((unreachable + 1))
            ;;
    esac
done

if [[ $unreachable -gt 0 ]]; then
    fail "FAIL: $unreachable/$total dep images unreachable on Docker Hub"
    exit 1
fi

printf '%s[check-dep-images] OK: %d/%d dep images reachable on Docker Hub%s\n' "$GREEN" "$reachable" "$total" "$NC"
exit 0
