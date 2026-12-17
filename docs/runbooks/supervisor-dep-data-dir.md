# Runbook: Supervisor-managed dep data directory not writable

## Symptom

A dependency reports unhealthy in `/api/deps` and the remediation banner points
at an unwritable data directory.

Typical `health.reason` fragments:

```text
data dir is not writable
open /config/.something: permission denied
open /root/.ollama/id_ed25519: permission denied
```

## Root cause

The supervisor gives each dep a persistent writable state path, but the dep
cannot create or update required files there.

- Calibre writes through `/config`, backed by
  `SUPERVISOR_CALIBRE_CONFIG_HOST_PATH` and normally rooted at
  `data/calibre-config`. The default library now lives under
  `data/calibre-config/Calibre Library`.
- Ollama writes through `/root/.ollama`, backed by either
  `SUPERVISOR_OLLAMA_DATA_HOST_PATH` in `bind` mode or the named volume
  `ollama-data` in `volume` mode.

This is different from the host-bind-missing failure: the bind mount resolves,
but the workload cannot write through it.

Before the dep container is created, `scripts/dep-state-init.sh` also performs
the Calibre cutover and Ollama legacy import. If both the legacy and new
locations contain data, it refuses the migration/import as ambiguous instead of
guessing which copy wins.

In managed native-dev only, the launcher may attempt one bounded ownership
auto-heal before surfacing this runbook. That repair is deliberately narrow:

- it applies only to the repo-backed dep-state allowlist
  `data/calibre-config`, `data/calibre-config/Calibre Library`, and
  `.dev/state/ollama`
- it may repair ownership directly from the host shell or, if that is not
  viable, via a short-lived Docker helper against the same allowlisted path
- it does not mutate arbitrary operator-provided bind paths, legacy paths, or
  named volumes such as `ollama-data`

Production and standalone flows are non-mutating here by policy: they must
surface the failure reason and remediation, not silently `chown` host paths or
named volumes owned by the operator.

## Fix

1. Inspect the dep diagnostics:

```bash
bash scripts/dev-deps-doctor.sh
```

2. Check ownership and mode on the exact host path the doctor reported. For
   default repo-backed paths that is usually one of these:

```bash
stat -c '%n %F %U:%G %a' \
  data/calibre-config \
  "data/calibre-config/Calibre Library" \
  .dev/state/ollama
```

If you override `SUPERVISOR_CALIBRE_CONFIG_HOST_PATH` or
`SUPERVISOR_OLLAMA_DATA_HOST_PATH`, run the same `stat` command against those
configured host paths instead of the repo defaults above.

3. If startup failed before the dep container existed, inspect the init helper
   logs and resolve any ambiguity refusal before retrying:

```bash
docker logs lit-ledger-dep-state-init-dev 2>/dev/null || docker logs lit-ledger-dep-state-init
```

Keep only one authoritative copy if both `data/calibre-libraries` and
`data/calibre-config`, or both `data/ollama` and the new Ollama target,
contain data. The helper writes `.lit-ledger-calibre-migration.json` and
`.lit-ledger-ollama-import.json` markers after a successful one-time move or
import.

4. If the path is on the native-dev allowlist and the failure happened before
   any `dep-state-autoheal-failed` diagnosis, retry once through the launcher
   to let the bounded auto-heal attempt run. A successful auto-heal should
   leave the dep healthy without any persistent policy change.
5. If the doctor already reports `dep-state-autoheal-failed`, do not keep
   retrying the same broken state without intervening. The one bounded
   auto-heal attempt for that launch has already been spent; repair ownership
   intentionally on the reported host path and then retry. Paths outside the
   native-dev allowlist also require explicit operator repair from the start.
   In production/standalone, this is always an operator action.
6. If the permission error comes from a spec-level mount mismatch, fix the
   supervisor spec and add test coverage for the cold-start path.

Expected failure/remediation behavior after the plan lands:

- native-dev must name the concrete failing path and whether bounded auto-heal
  was still eligible or had already been exhausted
- native-dev may suggest re-running the launcher only before that single
  allowlisted auto-heal attempt has been spent
- production/standalone must point at this runbook or the exact host path/volume
  to repair, without implying the app will mutate it automatically

## Verification

The dep should be able to create its bootstrap files on an empty data
directory and remain healthy after restart. For production volume-mode Ollama,
verify the named volume exists and remains the default instead of reintroducing
repo-tracked runtime cache paths:

```bash
docker volume inspect ollama-data >/dev/null
```
