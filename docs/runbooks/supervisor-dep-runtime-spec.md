# Runbook: Supervisor-managed dep runtime spec incompatible

## Symptom

A dependency reports unhealthy in `/api/deps` and the remediation banner points
at a runtime-spec incompatibility.

Typical `health.reason` fragments:

```text
runtime spec incompatible
read-only file system
/run/s6/basedir/bin/init: Permission denied
```

## Root cause

The supervisor starts third-party images with a hardened Docker spec. Some
images are not compatible with a fully read-only root filesystem or with
`noexec` runtime mounts, even when they are otherwise well-behaved.

The hardening profile is intentionally per-dep, not global. Calibre is the
current exception: the pinned LinuxServer image needs a writable root, a
read-write `/config` bind, `seccomp=unconfined`, and exposes its documented
HTTPS GUI/health surface on `https://...:8181/`. Ollama can stay stricter.

When that happens, the container usually fails immediately during its own init
sequence and Docker keeps restarting it.

## Fix

1. Inspect the latest dep diagnostics:

```bash
bash scripts/dev-deps-doctor.sh
```

2. Confirm the container logs mention a runtime-spec issue instead of a bad
   host bind or missing supervisor.
3. Relax the dep's Docker spec in `internal/supervisor/dockerspecs.go` only as
   far as required for compatibility. Document the exception inline and keep
   `docker/docker-compose.dependencies.yml` aligned with the resulting runtime
   semantics.
4. Add or update coverage proving the exact pinned image/spec pair is stable on
   cold start and restart. A hardening exception without tests is incomplete.
5. If the fix changes runtime paths or storage semantics, treat that as a
   migration: update `scripts/dep-state-init.sh`, the operator runbook, and the
   compose/spec contract coverage together instead of patching only one layer.

## Verification

After the spec change, a clean bring-up should leave the dep running and
healthy instead of restarting:

```bash
scripts/dev.sh --with-deps
curl http://localhost:8080/api/deps
curl -kfsS https://127.0.0.1:${SUPERVISOR_CALIBRE_HOST_PORT:-8181}/ >/dev/null
```
