# Runbook: Supervisor-managed dep restart loop

## Symptom

A dependency reports unhealthy in `/api/deps` and the remediation banner points
at a restart loop.

Typical `health.reason` fragments:

```text
restart loop
state=restarting
restart count=
```

## Root cause

Docker is repeatedly restarting the managed container because the workload exits
before it becomes healthy. The restart loop is a symptom, not the root cause.

Common underlying causes are:

- runtime-spec incompatibility
- unwritable persistent data directory
- bad healthcheck or bootstrap failure
- failed pre-start migration/import after a storage-path cutover

## Fix

1. Gather the latest diagnostics:

```bash
bash scripts/dev-deps-doctor.sh
```

2. Read the container log tail and the last healthcheck entries from the doctor
   output.
3. If the dep container never became inspectable, check the matching
   `dep-state-init` container logs for migration/import ambiguity refusal or a
   removed runtime env var before retrying the dep itself.
4. Fix the underlying startup problem instead of repeatedly forcing restarts.

## Verification

The container should transition from `restarting` to `running` and eventually
`healthy`, and the doctor output should stop reporting restart-loop symptoms.
