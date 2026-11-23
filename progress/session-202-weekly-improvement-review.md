# Session 202 · Weekly improvement review

The existing browser gate passed an empty book-detail page. Replacing the mock with the shared visual fixture and asserting route readiness exposed a 4.4:1 Delete-button contrast failure. The approved foreground adjustment passed the same browser check. The weekly capture now records both fixture-backed journeys and a locally bootstrapped SQLite persistence task.

The PR workflow reuses the organization's pinned advisory reviewer. The weekly pilot defaults to Terra and keeps model calls, browser execution and issue-writing credentials in separate jobs. The calibration corpus tests six defects against six matched controls and supports blinded, repeated comparison with Luna. The first incomplete persistence run exercised failure evidence and trace retention.

Hosted model calibration requires the organization API secret, human grades and two weekly reports before a maintainer can enable issue publication. Configuration and reproduction steps are in [automated reviews](../docs/automated-reviews.md).

## Superseding CI pushes

Workflow concurrency already requested cancellation. GitHub kept jobs with `always()` running, including the Windows ARM64 reliability job. Prerequisite diagnostics and report uploads now check `!cancelled()` so a new push can stop superseded work. Prerequisite failures still produce diagnostics, and the required `CI Success` job still evaluates every dependency.
