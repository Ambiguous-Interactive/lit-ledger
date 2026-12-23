---
name: "dep-image-pinning-preflight"
description: "The supervisor prePullImage pre-pull preflight (ImageInspect then ImagePull with drained progress, wrapped not-pullable errors, no retry, anonymous pull) and the nightly dep-image-pull workflow that proves pinned tags stay reachable"
metadata:
  trigger: "prePullImage, ImageInspect, ImagePull, not pullable, RegistryAuth, check-dep-images, dep-image-pull.yml, Docker Hub 404, No such image, dependabot chore(docker)"
  category: "feature"
---

# Skill: Dep Image Pinning — Preflight & Nightly Workflow

Parent skill: [dep-image-pinning](../dep-image-pinning/SKILL.md)

**Trigger**: Debugging a pull failure at dep startup, touching
`prePullImage`, or triaging a red `dep-image-pull` workflow run.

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

- Bump to a newer reachable tag (follow the parent skill's bump checklist).
- Wait for Docker Hub to recover (rerun the workflow).
- Open an issue if the tag is permanently gone (publisher deleted it).

The `chore(docker)` dependabot watcher (`.github/dependabot.yml`,
Wednesday cadence) proposes new tag bumps automatically; the workflow
proves they pull cleanly.
