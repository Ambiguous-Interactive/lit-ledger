#!/usr/bin/env bash
# scripts/record-export-provenance.sh
# The extracted "Record export provenance" step body from the ci.yml
# export job: append the fresh export's manifest to the step summary as a
# fenced JSON block, so every PR records exactly which tree the export
# gate verified.
#
# Usage: record-export-provenance.sh <export-dir>
#   <export-dir>  the assembled public-export tree whose
#                 .public-export.json manifest is recorded.
#
# GITHUB_STEP_SUMMARY must point at the step-summary file (CI provides
# it); the script appends so multiple records accumulate like the inline
# block did.
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "usage: record-export-provenance.sh <export-dir>" >&2
  exit 2
fi

export_dir=$1
manifest=$export_dir/.public-export.json
if [[ ! -f $manifest ]]; then
  echo "record-export-provenance: no export manifest at $manifest" >&2
  exit 1
fi

summary=${GITHUB_STEP_SUMMARY:?GITHUB_STEP_SUMMARY must point at the step-summary file}
{
  echo '## Public export provenance'
  echo '```json'
  cat "$manifest"
  echo '```'
} >>"$summary"
