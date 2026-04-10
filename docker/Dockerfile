# Stage 1: Build frontend assets
FROM node:22-alpine AS frontend-builder

WORKDIR /app/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: Build Go backend with embedded frontend
FROM golang:1.24-alpine AS backend-builder

RUN apk add --no-cache gcc musl-dev sqlite-dev

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend-builder /app/web/dist ./web/dist

ENV CGO_ENABLED=1
RUN go build -tags fts5 -ldflags="-s -w" -o /app/bin/lit-ledger ./cmd/server

# Stage 3: Minimal runtime image
FROM alpine:3.21

RUN apk add --no-cache ca-certificates sqlite-libs

RUN addgroup -S appgroup && adduser -S appuser -G appgroup

COPY --from=backend-builder /app/bin/lit-ledger /usr/local/bin/lit-ledger

WORKDIR /app
# This ownership applies to image-local paths; bind mounts can override these
# permissions at runtime, so startup performs writable-path diagnostics.
RUN mkdir -p /app/data && chown appuser:appgroup /app/data

ENV DATA_DIR=/app/data DB_PATH=/app/data/lit-ledger.db

USER appuser

EXPOSE 8080

ENTRYPOINT ["lit-ledger"]
