# Stage 1: Build frontend assets
FROM node:22-alpine AS frontend-builder

WORKDIR /app/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build Go backend with embedded frontend
FROM golang:1.26-alpine AS backend-builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend-builder /app/web/dist ./web/dist

ENV CGO_ENABLED=0
RUN go build -tags fts5 -ldflags="-s -w" -o /app/bin/lit-ledger ./cmd/server

# Stage 3: Minimal runtime image
FROM alpine:3.21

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

RUN apk add --no-cache ca-certificates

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
