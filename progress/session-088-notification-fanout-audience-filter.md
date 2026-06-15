# Session 088 — Notification Fan-Out Audience Filter

## Summary

Completed the remaining Phase 6 notification fan-out item. Persisted
notifications created through `NotificationService.Create` now use the same
audience boundary as the read/list/notification-stream paths:

- SYSTEM notifications (`library_id IS NULL`) fan out only to active
  instance admins.
- Library-scoped notifications fan out only to active instance admins plus
  active, non-revoked members of the target library.
- Push/SNS preferences and disabled-user status are enforced during recipient
  enumeration.
- `/api/events` filters notification frames that name a notification resource
  before writing SSE bytes; the check re-reads current DB state so a live stream
  cannot keep seeing notification ids after account disablement, admin removal,
  or membership revocation.

This retires the old "no production notification producers while fan-out is
unsafe" tripwire and replaces it with positive contracts pinning the filtered
fan-out seams.

## PLAN items advanced / completed

Phase 6 — Library Membership Authorization:

- [x] Membership-filter the notification Create-time fan-out (Web Push, SNS,
      and `/api/events`) before wiring production notification producers.

Only one PLAN item was fully implemented in this session.

## What changed

### Data layer

- Added `notificationDeliveryAudiencePredicate` as the shared SQL audience rule
  for push delivery.
- Added `PushSubscriptionRepository.ListPushEnabledForNotification`.
- Added `DeviceRegistrationRepository.ListPushEnabledForNotification`.
- Added `NotificationRepository.EventVisibleToUser`, a delivery-time
  `/api/events` probe that requires active user status plus current
  instance-admin or library-membership visibility.
- Centralized repeated push/device push-enabled SQL prefixes to satisfy the
  duplicate-SQL contract.

### Delivery layer

- `WebPushService.SendNotificationFromModel` now uses
  `ListPushEnabledForNotification` and keeps broad `SendNotification` only for
  explicit operator/test-push flows.
- `SNSService.SendNotificationFromModel` now uses
  `ListPushEnabledForNotification` and likewise leaves broad `SendNotification`
  for test-push flows.
- `NotificationService.Create` snapshots the persisted notification, including
  a deep copy of `LibraryID`, before legacy SSE and async Web Push/SNS fan-out
  so caller mutation after `Create` returns cannot redirect delivery.

### Realtime

- `EventsHandler` accepts the notification service from router wiring and
  filters every `TopicNotifications` event that carries a `notification`
  resource. Resource-less notification invalidation events remain global.
- Missing notification-service wiring, missing principals, malformed resource
  ids, invisible resources, disabled users, and revoked grants all fail closed.
- The generic event envelope contract now uses a resource-less synthetic
  notification event, matching the allowed global invalidation shape.

### Docs

- `PLAN.md` marks the Phase 6 fan-out item complete and removes stale deferred
  library-admin wording.
- `docs/permissions/route-classification.yaml` documents the implemented
  `/api/events` notification-resource filter.
- `CHANGELOG.md` records the user-visible security hardening.

## Sub-agent adversarial review loop

- Explorer pass mapped the existing notification fan-out surfaces and confirmed
  the initial implementation direction.
- Round 1 security review found a high-severity stale-principal leak:
  `/api/events` originally checked notification-created frames against the
  connection-time `AuthPrincipal`, so a stream could outlive user disablement or
  admin removal. Fixed by adding the DB-backed delivery-time
  `EventVisibleToUser` probe and regression tests for revoked admin and
  disabled member streams.
- Round 1 correctness review found two more issues:
  - lifecycle notification events with resource ids (`updated` / `deleted`)
    were still globally visible on `/api/events`; fixed by filtering every
    notification event that names a notification resource.
  - async Web Push/SNS goroutines captured a mutable notification pointer; fixed
    by snapshotting fan-out models before goroutine launch.
- Added replacement source contracts so future changes cannot bypass the
  audience-scoped repo methods or pass mutable caller-owned notification models
  into async fan-out.

## Verification

- Red/green:
  - Initial focused tests failed on missing audience-scoped repository methods
    and missing `/api/events` notification-service wiring.
  - After implementation, focused tests passed.
- `go test -tags fts5 ./internal/db ./internal/api ./internal/services ./internal/notifications ./internal/contracts` — PASS.
- `go vet -tags fts5 ./internal/db ./internal/api ./internal/services ./internal/notifications ./internal/contracts` — PASS.
- `make lint-plan-checkboxes` — PASS.
- `make changelog-check` — PASS.
- `node scripts/check-permission-matrix.mjs` — PASS.
- `git diff --check` — PASS.

## Notes

- Full `go build -tags fts5 ./...` was started before the reviewer fixes, but
  it was stopped because another long `go test ./...` process in the workspace
  was running concurrently and the targeted package build/test coverage had
  already found the relevant failures. The final verification used the affected
  package test and vet set listed above.
