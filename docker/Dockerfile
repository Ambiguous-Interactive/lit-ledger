# Stage 1: Build frontend assets
FROM node:26-alpine AS frontend-builder

WORKDIR /app
COPY package.json package-lock.json ./
COPY web/package.json ./web/package.json
COPY packages/domain/package.json ./packages/domain/package.json
COPY packages/api-client/package.json ./packages/api-client/package.json
COPY apps/mobile/package.json ./apps/mobile/package.json
RUN npm_package="$(node -p 'require("./package.json").packageManager')" \
    && npm install --global --no-audit --no-fund "$npm_package" \
    && test "$(npm --version)" = "${npm_package#npm@}"
RUN npm ci --include-workspace-root --workspace web --workspace @lit-ledger/domain --workspace @lit-ledger/api-client
COPY scripts/tsc.mjs ./scripts/tsc.mjs
COPY packages/ ./packages/
RUN npm run build:packages
COPY web/ ./web/
RUN npm run build --workspace web

# Stage 2: Build Go backend with embedded frontend
# Pinned to 1.27.5 (matches `toolchain go1.27.5` in go.mod) so the runtime
# image is built with the patched stdlib. Bump in lockstep with go.mod's
# toolchain directive, docker/Dockerfile.supervisor and
# docker/Dockerfile.oidc-test-issuer.
FROM golang:1.27.5-alpine AS backend-builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend-builder /app/web/dist ./web/dist

# LIT_LEDGER_VERSION is the release tag the release workflow passes as a
# build argument and the backend build links into /api/server-info's version.
# No default: an unset arg expands empty, so -X stamps "" and buildVersion
# falls through to the VCS-stamped module version ("dev" only when the build
# carries no VCS info) instead of masking real metadata with a literal "dev".
# Declared inside this stage: ARGs are stage-scoped.
ARG LIT_LEDGER_VERSION
# ENV is the only line Docker substitutes the tag into, and it yields a value,
# not command text. The RUN line never carries the tag itself: it lands in a
# file the shell reads back inside double quotes, so a tag holding shell
# metacharacters stays data and cannot inject commands.
ENV LIT_LEDGER_VERSION=${LIT_LEDGER_VERSION}

ENV CGO_ENABLED=0
# go splits -ldflags on its own quoting rules, so a tag holding quote or shell
# characters cannot survive the flag expansion; only the conservative ref
# charset A-Za-z0-9._+/- (slash for namespaced tags) is linked, and a
# pathological tag fails the release build fast instead of producing a broken
# image.
RUN printf '%s' "$LIT_LEDGER_VERSION" > /app/.build-version \
    && case "$LIT_LEDGER_VERSION" in *[!A-Za-z0-9._+/-]*) echo "LIT_LEDGER_VERSION contains unsupported characters (allowed: A-Z a-z 0-9 . _ + / -)" >&2; exit 1 ;; esac \
    && go build -tags fts5 -ldflags="-s -w -X github.com/Ambiguous-Interactive/lit-ledger/internal/api.stampedVersion=$(cat /app/.build-version)" -o /app/bin/lit-ledger ./cmd/server

# Stage 3: Minimal runtime image
FROM alpine:3.25

# RUNTIME_GID is the explicit gid of the shared 'runtime' group used by both
# this image and lit-ledger-supervisor. The supervisor sidecar chowns the
# socket directory /run/lit-ledger to supervisor:runtime mode 0o770; the main
# image's appuser must be a member of the SAME numeric gid to enter the
# directory and dial the socket. Build both images with the same value:
#   docker build --build-arg RUNTIME_GID=1100 ...
# Default 1100 sits well above typical system gids (<1000) and below the 60000
# cap, and stays clear of the docker convention (999). Enforced by
# scripts/lint-runtime-gid-shared.sh.
ARG RUNTIME_GID=1100

# curl is required at runtime for two operator-facing flows:
#   - the supervisor connect probe in scripts/supervisor-doctor.sh, which
#     dials /run/lit-ledger/supervisor.sock with `curl --unix-socket` to
#     prove reachability (stat alone does not, see the doctor's header
#     comment), and
#   - the docker-compose integration test
#     (internal/supervisor/compose_socket_integration_test.go) which uses
#     the same curl binary to exercise the supervisor /health endpoint.
# The alpine package is ~1MB; the cost is small relative to the operator
# debugging value.
RUN apk add --no-cache ca-certificates curl

# Order matters: create appgroup/appuser first (legacy primary group), THEN
# create the explicit-gid 'runtime' group, THEN add appuser to it as a
# supplementary membership. This keeps appuser's primary gid stable while
# granting access to the shared supervisor socket directory.
RUN addgroup -S appgroup \
    && adduser -S appuser -G appgroup \
    && addgroup -g "${RUNTIME_GID}" runtime \
    && addgroup appuser runtime

COPY --from=backend-builder /app/bin/lit-ledger /usr/local/bin/lit-ledger

WORKDIR /app
# This ownership applies to image-local paths; bind mounts can override these
# permissions at runtime, so startup performs writable-path diagnostics.
RUN mkdir -p /app/data && chown appuser:appgroup /app/data

ENV DATA_DIR=/app/data DB_PATH=/app/data/lit-ledger.db

USER appuser

EXPOSE 8080

ENTRYPOINT ["lit-ledger"]
