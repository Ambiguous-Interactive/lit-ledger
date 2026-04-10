# Session 021 — Phase 13 Tier 3: AWS SNS Mobile Push + Companion App Architecture

**Date**: 2026-04-07
**Phase**: 13 (Notifications & Companion App) — Tier 3
**Status**: Complete

---

## Summary

Implemented the AWS SNS mobile push notification backend (Phase 13 Tier 3) and documented the companion app architecture (Phase 13 Step 8). The SNS integration is fully config-gated and uses a minimal AWS SigV4 signing implementation to avoid adding the AWS SDK as a dependency.

---

## What Was Implemented

### AWS SNS Mobile Push (Tier 3)

#### Config (`internal/config/config.go`)

- Added 5 SNS fields: `SNSEnabled`, `SNSRegion`, `SNSTopicARN`, `SNSPlatformARNAndroid`, `SNSPlatformARNiOS`
- Loaded from env vars: `SNS_ENABLED`, `SNS_REGION`, `SNS_TOPIC_ARN`, `SNS_PLATFORM_ARN_ANDROID`, `SNS_PLATFORM_ARN_IOS`
- Validation: if `SNS_ENABLED=true`, `SNS_REGION` must be set

#### Database Migration (`internal/db/migrations/011_device_registrations.sql`)

- `device_registrations` table (STRICT mode)
- CHECK constraint: `platform IN ('android', 'ios')`
- UNIQUE index on `device_token`, regular index on `platform`

#### Model (`internal/models/device_registration.go`)

- `DeviceRegistration` struct with ID, DeviceToken, Platform, DeviceName, SNSEndpointARN, CreatedAt, UpdatedAt

#### Repository (`internal/db/device_registrations.go`)

- `DeviceRegistrationRepository` with full CRUD: Create, GetByID, GetByToken, List, ListByPlatform, Update, Delete, DeleteByToken
- Follows existing push_subscriptions.go patterns (Writer/Reader pools, sql.NullString, ErrNotFound, fmt.Errorf wrapping)

#### SNS Service (`internal/notifications/sns.go`)

- `SNSService` with lightweight AWS SigV4 HTTP client (zero external dependencies)
- `RegisterDevice` — Creates platform endpoint in SNS via CreatePlatformEndpoint API, stores endpoint ARN
- `DeleteDevice` — Deletes SNS endpoint and removes DB record
- `SendNotification` — Publishes to all registered devices with platform-specific payloads (GCM for Android, APNS + APNS_SANDBOX for iOS)
- `SendNotificationFromModel` — Converts Notification model to push payload
- AWS credentials from standard env vars: `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_SESSION_TOKEN`
- Response body reads bounded to 1 MB via `io.LimitReader`

#### API Handler (`internal/api/sns.go`)

- `POST /api/push/devices` — Register device (validates platform whitelist, token max 4096 chars)
- `GET /api/push/devices` — List devices (device tokens masked, SNS ARNs excluded)
- `DELETE /api/push/devices/:id` — Unregister device
- `POST /api/push/devices/test` — Send test push to all devices

#### Integration (`internal/services/notification_service.go`)

- Added optional `snsPush *SNSService` field
- Async SNS delivery in goroutine alongside existing web push (nil-safe)

#### Router (`internal/api/router.go`)

- Config-gated SNS initialization: routes only registered when `cfg.SNSEnabled` is true
- SNSService passed to NotificationService for automatic delivery

### Companion App Architecture Documentation

- Created `docs/companion-app-architecture.md`
- Covers: overview, architecture, push flow, feature set, trust boundaries, project structure, dependencies, setup steps
- Recommends self-hosted with invitation token as simplest distribution model

---

## Tests

### Repository Tests (`internal/db/device_registrations_test.go`)

13 test cases: Create, CreateDuplicateToken, GetByToken, GetByTokenNotFound, List, ListEmpty, ListByPlatform, Update, UpdateNotFound, Delete, DeleteNotFound, DeleteByToken, DeleteByTokenNotFound

### Service Tests (`internal/notifications/sns_test.go`)

6 test cases: NewSNSService disabled/enabled, payload mapping, message building, platform validation, missing ARN rejection

---

## Adversarial Review Results

### Round 1: 10 actionable findings

| #   | Severity | Issue                                | Resolution                                      |
| --- | -------- | ------------------------------------ | ----------------------------------------------- |
| 1   | MEDIUM   | Device token exposed in API response | Masked to last 4 chars via `maskDeviceToken()`  |
| 2   | MEDIUM   | Unbounded `io.ReadAll`               | Bounded with `io.LimitReader(resp.Body, 1<<20)` |
| 3   | MEDIUM   | `DeleteDevice` loads ALL devices     | Added `GetByID` method, used instead of `List`  |
| 4   | HIGH     | Handler naming mismatch              | Renamed handler to `DeleteDevice`               |
| 5   | LOW      | Dead code `UnregisterDevice`         | Removed entirely                                |
| 6   | LOW      | Missing `APNS_SANDBOX` key           | Added to message map                            |
| 7   | MEDIUM   | Test doesn't invoke claimed method   | Renamed to `TestSNSPushPayloadFromNotification` |
| 8   | LOW      | Missing `UpdateNotFound` test        | Added `TestDeviceRegistrationUpdateNotFound`    |
| 9   | LOW      | Misleading error count               | Track `attempted` counter separately            |
| 10  | MEDIUM   | No device token length validation    | Added 4096-char max check                       |

### Round 2: 0 actionable findings (all 10 verified fixed)

### Round 3: 0 actionable findings — CONSENSUS ACHIEVED

---

## Files Changed

### New Files

| File                                                  | Purpose                           |
| ----------------------------------------------------- | --------------------------------- |
| `internal/models/device_registration.go`              | DeviceRegistration domain model   |
| `internal/db/migrations/011_device_registrations.sql` | Device registrations table schema |
| `internal/db/device_registrations.go`                 | Repository with full CRUD         |
| `internal/db/device_registrations_test.go`            | 13 repository tests               |
| `internal/notifications/sns.go`                       | SNS service with SigV4 signing    |
| `internal/notifications/sns_test.go`                  | 6 service tests                   |
| `internal/api/sns.go`                                 | REST API handler (4 endpoints)    |
| `docs/companion-app-architecture.md`                  | Companion app architecture docs   |

### Modified Files

| File                                             | Change                                  |
| ------------------------------------------------ | --------------------------------------- |
| `internal/config/config.go`                      | Added 5 SNS config fields + env loading |
| `internal/services/notification_service.go`      | Added optional SNS push delivery        |
| `internal/services/notification_service_test.go` | Updated constructor call                |
| `internal/api/router.go`                         | Config-gated SNS route registration     |

---

## Design Decisions

| Decision             | Choice                       | Rationale                                                        |
| -------------------- | ---------------------------- | ---------------------------------------------------------------- |
| AWS SDK              | Not used — hand-rolled SigV4 | Keeps dependency count minimal; only 3 SNS actions needed        |
| Config gating        | Disabled by default          | SNS requires AWS infrastructure; must not affect default startup |
| Device token masking | Last 4 chars shown           | Prevents token theft while allowing device identification        |
| Response size limit  | 1 MB via LimitReader         | Prevents memory exhaustion from malicious/corrupted responses    |
| APNS_SANDBOX         | Included alongside APNS      | Supports iOS development builds without config changes           |
| Platform payloads    | GCM + APNS JSON format       | Each platform requires its own notification structure            |
