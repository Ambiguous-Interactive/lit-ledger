#!/usr/bin/env bash
# Run the S3 storage provider contract suite against a real S3 server.
#
# Starts MinIO backed by KES with a filesystem keystore, both built from
# source at pinned versions: MinIO stopped publishing binaries and images in
# 2025, and `go install` of the release tag is the vendor's own install path.
# KES is required because MinIO rejects explicit SSE-S3 writes unless a KMS is
# attached, and the provider under test writes SSE-S3 headers on every object,
# as the AWS production backend must. The KES filesystem keystore is the
# vendor-recommended setup for exactly this kind of test rig.
#
# Everything binds to loopback with fixture credentials, so nothing here is a
# secret. The suite exercises the provider through storage.New, including the
# prefix-scoping and server-side-encryption integration assertions.
#
# Used by the `storage-s3` CI job; safe to run locally, where it leaves the
# rig directory behind for reuse when S3_RIG_KEEP is set.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

# The pinned sources the rig builds. Bump both together with the cache key in
# the `storage-s3` CI job (it hashes this script).
MINIO_RELEASE='RELEASE.2025-10-15T17-29-55Z'
KES_REVISION='63649d0ea9be882887631cf315c4655f3c090d8f'

# Fixture credentials for the loopback-only rig; never a production secret.
MINIO_ROOT_USER='litledger'
MINIO_ROOT_PASSWORD='litledger-contract-secret'
KES_ADDR='127.0.0.1:7373'
S3_ADDR='127.0.0.1:9000'

RIG_BASE="${S3_RIG_DIR:-/tmp/lit-ledger-s3-rig}"
RIG="$RIG_BASE/run"
BIN="$RIG_BASE/bin"
DATA="$RIG_BASE/data"
KEYS="$RIG_BASE/kes-keys"

# The pinned MinIO and KES declare their own Go toolchains, which can differ
# from the repository's; auto lets the go command fetch the right ones.
export GOTOOLCHAIN=auto
mkdir -p "$BIN"

install_if_missing() {
	local binary="$1" module="$2"
	if [[ ! -x "$BIN/$binary" ]]; then
		echo "Building $binary from $module (first run only)"
		GOBIN="$BIN" go install "$module"
	fi
}

install_if_missing minio "github.com/minio/minio@$MINIO_RELEASE"
install_if_missing kes "github.com/minio/kes/cmd/kes@$KES_REVISION"

if [[ -z "${S3_RIG_KEEP:-}" ]]; then
	rm -rf "$RIG" "$DATA" "$KEYS"
fi
mkdir -p "$RIG" "$DATA" "$KEYS"

kes_server_pid=''
minio_server_pid=''
# shellcheck disable=SC2317,SC2329  # reached only through the EXIT trap below
cleanup() {
	for pid in "$minio_server_pid" "$kes_server_pid"; do
		if [[ -n "$pid" ]]; then
			kill "$pid" 2>/dev/null || true
		fi
	done
}
trap cleanup EXIT

# KES: the MinIO client pair is generated first and its identity is made the
# KES admin, so MinIO may create and use its default key without a policy.
(
	cd "$RIG"
	"$BIN/kes" identity new kes-server --dns localhost --ip 127.0.0.1 \
		--key kes-server.key --cert kes-server.crt >/dev/null
	"$BIN/kes" identity new minio-client --key minio.key --cert minio.crt >/dev/null
	minio_identity="$("$BIN/kes" identity of minio.crt)"

	cat > kes.yml <<EOF
version: v1

address: $KES_ADDR

admin:
  identity: $minio_identity

tls:
  key:  $RIG/kes-server.key
  cert: $RIG/kes-server.crt

keystore:
  fs:
    path: $KEYS

keys:
  - name: minio-default-key
EOF
)

"$BIN/kes" server --addr "$KES_ADDR" --config "$RIG/kes.yml" >"$RIG/kes.log" 2>&1 &
kes_server_pid=$!

# KES requires a client certificate on every endpoint, so the readiness probe
# presents the MinIO client pair.
kes_ready=''
for _ in $(seq 1 60); do
	if curl -kfsS --cert "$RIG/minio.crt" --key "$RIG/minio.key" \
		"https://$KES_ADDR/v1/ready" >/dev/null 2>&1; then
		kes_ready=yes
		break
	fi
	sleep 0.5
done
if [[ -z "$kes_ready" ]]; then
	echo "KES did not become ready; log follows:" >&2
	cat "$RIG/kes.log" >&2
	exit 1
fi

# MinIO: wired to KES so explicit SSE-S3 writes are accepted.
MINIO_ROOT_USER="$MINIO_ROOT_USER" \
	MINIO_ROOT_PASSWORD="$MINIO_ROOT_PASSWORD" \
	MINIO_KMS_KES_ENDPOINT="https://$KES_ADDR" \
	MINIO_KMS_KES_KEY_NAME='minio-default-key' \
	MINIO_KMS_KES_KEY_FILE="$RIG/minio.key" \
	MINIO_KMS_KES_CERT_FILE="$RIG/minio.crt" \
	MINIO_KMS_KES_CAPATH="$RIG/kes-server.crt" \
	"$BIN/minio" server "$DATA" --address "$S3_ADDR" --console-address 127.0.0.1:9001 \
	>"$RIG/minio.log" 2>&1 &
minio_server_pid=$!

minio_ready=''
for _ in $(seq 1 60); do
	if curl -fsS "http://$S3_ADDR/minio/health/live" >/dev/null 2>&1; then
		minio_ready=yes
		break
	fi
	sleep 0.5
done
if [[ -z "$minio_ready" ]]; then
	echo "MinIO did not become ready; log follows:" >&2
	cat "$RIG/minio.log" >&2
	exit 1
fi

# The provider reads credentials only through the SDK default chain, so the
# fixture identity is handed over as environment variables, the same way an
# instance or task role would supply real ones.
cd "$REPO_ROOT"
export LIT_LEDGER_TEST_S3_ENDPOINT="http://$S3_ADDR"
export LIT_LEDGER_TEST_S3_REGION='us-east-1'
export LIT_LEDGER_TEST_S3_BUCKET='lit-ledger-contract'
export AWS_ACCESS_KEY_ID="$MINIO_ROOT_USER"
export AWS_SECRET_ACCESS_KEY="$MINIO_ROOT_PASSWORD"
go test -tags fts5 -count=1 ./internal/storage
