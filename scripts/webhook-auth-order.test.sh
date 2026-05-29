#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

cd "$REPO_ROOT"
mkdir -p "$REPO_ROOT/.cache/go-build"
export GOCACHE="${GOCACHE:-$REPO_ROOT/.cache/go-build}"

# Enforce fail-fast auth/content-type behavior without coupling to local
# variable names or exact source ordering.
go test -tags fts5 ./internal/api -run 'TestWebhookEbookReadyMissingSignatureRejectsUnreadableBodyWithoutReading|TestWebhookEbookReadyInvalidSignatureRejectsUnreadableBodyWithoutReading|TestWebhookEbookReadyRejectsUnsupportedContentType$|TestWebhookEbookReadyRejectsUnsupportedContentTypeBeforeBodyRead|TestWebhookEbookReadyInvalidSignatureRejectedBeforeFullPayloadUnmarshal' -count=1

echo "PASS: webhook auth flow guards are behavior-verified (fail-fast checks and verify-before-full-unmarshal)"
