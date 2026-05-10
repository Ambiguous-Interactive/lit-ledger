# Skill: Dep Image Pinning

<!-- trigger: defaultCalibreImage, defaultOllamaImage, SUPERVISOR_IMAGE_CALIBRE, SUPERVISOR_IMAGE_OLLAMA, linuxserver/calibre, ollama/ollama, docker-compose.dependencies.yml, dep image bump, image tag bump, prePullImage, check-dep-images, image_tag_consistency, dep-image-pull workflow | Bumping any auto-host dep image tag MUST update every pinned location atomically AND prove the tag pulls from Docker Hub | Feature -->
<!-- Anchor count: SEVEN. The standalone ollama service block in docker-compose.yml is its own logical anchor independent of the supervisor env-default in the same file (operator can `docker compose up ollama` directly without the supervisor sidecar). The Dockerfile.supervisor ENV defaults are a seventh anchor: a bare `docker run` of the supervisor image without compose env-overrides falls back to those baked defaults, so a stale value here re-exposes the same outage surface. Mirror the contract test's enumeration in image_tag_consistency_contract_test.go. -->

**Trigger**: Bumping `defaultCalibreImage` / `defaultOllamaImage` in
`internal/supervisor/dockerspecs.go`; reviewing a dependabot PR under
`/docker`; investigating a `creating container "...": Error response
from daemon: No such image: <repo>:<tag>` failure.

**Audience**: Any contributor proposing a tag bump on the auto-host dep
images, plus the dependabot reviewer for the `chore(docker)` watcher.

---

## Why This Skill Exists

The May 2026 outage shipped `linuxserver/calibre:<old-tag>` and
`ollama/ollama:<old-tag>` pinned to versions that no longer existed on
Docker Hub at the time the supervisor tried to pull them — the
publishers had retired the specific tags between the original pin and
the next dep startup. The supervisor's `Ensure()` fell through to
`ContainerCreate`, which surfaced the daemon's terse `No such image`
error after every dep startup. The fix touched seven anchors across six
files at once; if any one of them had drifted, the outage would have
recurred for that deploy path. The literal old version strings are
intentionally NOT recorded here so a future contract scan that forbids
"old tag prefixes" in this skill cannot trip over its own historical
context.

This skill enforces the discipline that prevents recurrence.

---

## The Seven Pinned Anchors

Every dep image tag has SEVEN source-of-truth references that MUST stay
in lockstep. The contract test enumerates them; this list mirrors that
order. Anchor 4 lives in `docker-compose.yml` and bundles two
independent in-file targets (the supervisor env-default AND the
standalone `ollama` service block) — both reachable via separate
operator paths, both flagged separately by the contract test's typed
walk, both must move together on every bump.

1. **`internal/supervisor/dockerspecs.go`** — the `defaultCalibreImage` /
   `defaultOllamaImage` const decls. **This is the source of truth.**
   Every other location mirrors these literals.
2. **`internal/supervisor/dockerdriver.go`** — docstring tags in the
   `NewDockerDriver` doc block (operators reading the godoc see the
   defaults).
3. **`cmd/supervisor/main.go`** — package-level docstring tags (likewise).
4. **`docker/docker-compose.yml`** — env-default for the supervisor
   sidecar's `SUPERVISOR_IMAGE_CALIBRE` / `SUPERVISOR_IMAGE_OLLAMA` AND
   the standalone `ollama` service's `image:` key (the profile-gated
   manual-mode block — easy to miss, and counted as a separate logical
   target inside this fourth anchor file).
5. **`docker/docker-compose.dev-deps.yml`** — env-default for the same
   two env keys on the dev-mode supervisor.
6. **`docker/docker-compose.dependencies.yml`** — the `image:` keys for both `calibre`
   and `ollama` services (the manual `docker compose -f
docker/docker-compose.dependencies.yml up` deploy path's source of truth).
7. **`docker/Dockerfile.supervisor`** — the `ENV SUPERVISOR_IMAGE_CALIBRE` /
   `SUPERVISOR_IMAGE_OLLAMA` defaults baked into the supervisor image. A
   bare `docker run` of the image without compose env-overrides falls
   back to these defaults; a stale value here would silently re-expose
   the May 2026 outage surface for any operator running the image
   outside of compose.

Drift between any two of these is a forever-bug. The contract test
`internal/supervisor/image_tag_consistency_contract_test.go` walks all
seven anchors via go/parser AST + gopkg.in/yaml.v3 + a substring scan
of the Dockerfile and reports every file:line that disagrees with the
canonical pair.

---

## The Bump Checklist

When proposing a tag bump (whether by hand or accepting a dependabot PR):

1. **Probe Docker Hub first**. `make check-dep-images` hits
   `https://hub.docker.com/v2/repositories/<repo>/tags/<tag>/` for every
   `image:` key in `docker/docker-compose.dependencies.yml`. A 404 here is the answer
   to the eternal question "does this tag actually exist". If you are
   bumping locally, edit `dockerspecs.go` first, then `docker-compose.dependencies.yml`,
   then re-run `make check-dep-images` — the script reads
   `docker-compose.dependencies.yml`, so a stale-target bump fails loud.
2. **Bump the constants in `dockerspecs.go`**. This is the source of
   truth. The contract test pulls from these via go/parser const decl
   extraction, so an `iota`-style refactor that hides the literal would
   need contract-test updates too (do not).
3. **Re-run the contract test**:
   `go test -run TestImageTagConsistency -tags fts5 -count=1 ./internal/supervisor/...`
   The failure message lists every drifted `file:line`; bump each one to
   the canonical pair until the test passes.
4. **Update CHANGELOG.md**. A user-visible runtime config bump — every
   operator pulls a different image after this. Land under `Changed`
   per [Changelog Rules](../context.md#changelog-rules).

---

## Pre-Pull Preflight (`prePullImage`)

`internal/supervisor/dockerdriver.go::prePullImage` runs before
`ContainerCreate` on every fresh `Ensure()`. It calls `ImageInspect`
first (cache hit short-circuits to nil); on `cerrdefs.IsNotFound` it
calls `ImagePull` and drains the progress body so the daemon completes
the pull. Any other error becomes
`fmt.Errorf("supervisor: image %q not pullable: %w", image, err)` so
the operator sees the offending tag in the wrapped message instead of
the daemon's bare `No such image`.

The preflight does NOT retry. Transient pull failures are the
upper-level reconciler-backoff caller's problem; a 404 on the tag is
permanent and demands operator action.

The pre-pull is anonymous (no `RegistryAuth` on `image.PullOptions`).
This is fine for the public `linuxserver/calibre` and `ollama/ollama`
images, but if a private registry mirror is ever introduced,
`image.PullOptions.RegistryAuth` MUST be wired through (see
`internal/supervisor/dockerdriver.go::prePullImage`). Pulling against a
private registry without auth surfaces as
`supervisor: image %q not pullable: 401 unauthorized`, which is correct
but uninformative.

---

## The Nightly Workflow

`.github/workflows/dep-image-pull.yml` runs `bash scripts/check-dep-images.sh`
nightly at 04:00 UTC plus on every PR that touches `docker/**` or
`internal/supervisor/dockerspecs.go`. A red run here means a previously
pinned tag became unreachable (Docker Hub outage, deletion, or
namespace change). The fix is one of:

- Bump to a newer reachable tag (follow the bump checklist above).
- Wait for Docker Hub to recover (rerun the workflow).
- Open an issue if the tag is permanently gone (publisher deleted it).

The `chore(docker)` dependabot watcher (`.github/dependabot.yml`,
Wednesday cadence) proposes new tag bumps automatically; the workflow
proves they pull cleanly.

---

## Related Rules

- [**Rule 28**](../context.md#critical-rules-summary) in `.llm/context.md`
  codifies the contract-test invariant ("auto-host dep image tags MUST
  be byte-identical across all seven pinned locations").
- **Rule 17** governs the AST contract test's parser choice (go/parser
  not lexical brace scanning).
- **Rule 25** in the same file pins the bind-source env contract — the
  per-environment override (`SUPERVISOR_IMAGE_*`) flows through the
  same env-var plumbing.

---

## Common Mistakes

| Mistake                                                                                                 | Symptom                                                    | Catch                      |
| ------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------- | -------------------------- |
| Bump constants but forget docstring tags                                                                | godoc lies; new operator gets stale value from wizard hint | contract test              |
| Bump `dockerspecs.go` but forget `docker-compose.dependencies.yml`                                      | manual deploy path pulls old image, auto path pulls new    | contract test              |
| Bump `docker-compose.dependencies.yml` but forget the standalone `ollama` block in `docker-compose.yml` | profile=llm operators still on old tag                     | contract test (typed walk) |
| Pin a tag that does not exist on Docker Hub                                                             | `No such image: <tag>` at first dep startup                | `make check-dep-images`    |
| Skip CHANGELOG entry                                                                                    | operators upgrading do not see the bump                    | `make changelog-check`     |

---

## See Also

- [dependency-autohost](./dependency-autohost.md) — the broader
  Manager-contract layer this image-tag invariant slots into.
- [supervisor-rpc-contract](./supervisor-rpc-contract.md) — the RPC
  surface the supervisor exposes to lit-ledger.
- [supervisor-volume-hygiene](./supervisor-volume-hygiene.md) — diagnosing
  socket / volume drift (different failure mode, same surface).
