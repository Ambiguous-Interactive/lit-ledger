#!/usr/bin/env bash
set -euo pipefail

if (( $# != 1 )) || [[ -z "$1" ]]; then
    printf 'Usage: bash %s ARCHIVE_DIRECTORY\n' "$0" >&2
    exit 2
fi

archive_directory="$1"
# An explicit relative path bypasses CDPATH and treats "-" as a directory.
if [[ "$archive_directory" != /* ]]; then
    archive_directory="./$archive_directory"
fi
cd -- "$archive_directory"
sha256sum --strict --check checksums.txt

binary="$(mktemp)"
trap 'rm -f -- "$binary"' EXIT
shopt -s nullglob
for architecture in amd64 arm64; do
    archives=(*_windows_"${architecture}".zip)
    if (( ${#archives[@]} != 1 )); then
        printf 'Expected one Windows %s archive, found %s\n' "$architecture" "${#archives[@]}" >&2
        exit 1
    fi

    # GNU checksum lines start with 64 hex digits and two mode characters.
    if ! ARCHIVE_NAME="${archives[0]}" awk 'substr($0, 67) == ENVIRON["ARCHIVE_NAME"] { count++ } END { exit count != 1 }' checksums.txt; then
        printf 'Expected one checksum entry for %s\n' "${archives[0]}" >&2
        exit 1
    fi

    unzip -p "./${archives[0]}" lit-ledger.exe > "$binary"
    metadata="$(go version -m "$binary")"
    if ! grep -Fx $'\tbuild\tGOOS=windows' <<< "$metadata" ||
        ! grep -Fx $'\tbuild\tGOARCH='"$architecture" <<< "$metadata"; then
        printf 'Expected a Windows %s executable in %s\n' "$architecture" "${archives[0]}" >&2
        exit 1
    fi
done
