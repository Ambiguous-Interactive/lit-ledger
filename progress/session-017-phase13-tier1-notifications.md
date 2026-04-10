# Session 017 — Phase 13 Tier 1: In-App Notifications

**Date**: 2026-04-07
**Status**: Complete
**Adversarial rounds**: 1 remediation round, 2 consecutive clean rechecks (consensus)

---

## Summary

Implemented the Phase 13 Tier 1 in-app notification system end-to-end: database schema, backend service with SSE real-time delivery, REST API, and frontend NotificationCenter component.

## What Was Built

### Database Layer

- **Migration `008_notifications.sql`**: `notifications` table (STRICT mode) with columns: id, type (CHECK constraint: success/error/warning/info), title, body, category, is_read, metadata, created_at. Indexes on `(is_read, created_at DESC)` and `(category)`.
- **`internal/db/notifications.go`**: `NotificationRepository` with full CRUD: Create, GetByID, List (paginated, optional unread-only filter), UnreadCount, MarkAsRead, MarkAllAsRead, Delete, DeleteOlderThan.
- **`internal/db/notifications_test.go`**: Comprehensive table-driven tests covering all repository methods, edge cases (not found, empty results, pagination beyond range), and cleanup operations.

### Service Layer

- **`internal/services/notification_service.go`**: `NotificationService` with:
  - Input validation (title required, type must be valid, category must be in allowed set of 9 categories)
  - SSE client subscription management (thread-safe via `sync.RWMutex` + `atomic.Int64`)
  - Non-blocking broadcast to all connected SSE clients (buffered channels, skip slow clients)
  - Pass-through methods for all repository operations
- **`internal/services/notification_service_test.go`**: Tests for validation (empty title, invalid type, invalid category), create + broadcast, subscribe/unsubscribe lifecycle, multi-client broadcast, slow client non-blocking behavior.

### API Layer

- **`internal/api/notifications.go`**: `NotificationHandler` with 7 endpoints:
  - `GET /api/notifications` — Paginated list with optional `?unread=true` filter
  - `GET /api/notifications/stream` — SSE endpoint with 30s keepalive
  - `GET /api/notifications/unread-count` — Returns `{"count": N}`
  - `GET /api/notifications/:id` — Single notification
  - `PUT /api/notifications/:id/read` — Mark one as read
  - `PUT /api/notifications/read-all` — Mark all as read
  - `DELETE /api/notifications/:id` — Delete notification
- **`internal/api/router.go`**: Route registration with static routes before `:id` wildcard.

### Frontend

- **`web/src/lib/types.ts`**: Added `Notification` interface matching backend JSON response.
- **`web/src/lib/api.ts`**: Added 6 API functions (getNotifications, getNotification, getUnreadCount, markNotificationRead, markAllNotificationsRead, deleteNotification).
- **`web/src/components/NotificationCenter.tsx`**: Bell icon button with:
  - Unread count badge (hidden at 0, "99+" overflow)
  - Dropdown panel with notification list
  - SSE connection via EventSource for real-time updates
  - Loading skeletons, empty state
  - Per-notification: colored type dot, title, body (line-clamped), relative timestamps
  - Actions: mark individual as read, mark all as read, delete
  - Accessibility: aria-label, Escape key to close, click-outside to close
- **`web/src/components/Layout.tsx`**: Integrated NotificationCenter in header.

## Adversarial Review

### Round 1 — Initial Review

6 actionable findings:
1. **Atomic alignment risk** — `nextClientID int64` field position could cause panic on 32-bit; fixed by using `atomic.Int64` type
2. **Category not validated** — Added `validCategories` map with 9 allowed categories
3. **DeleteOlderThan unreachable** — Exposed through service layer
4. **Unused push_subscriptions table** — Removed from migration (deferred to Tier 2)
5. **No Escape key handling** — Added keydown listener for Escape
6. **Goroutine t.Errorf safety** — Changed to channel-based error reporting

### Round 2 — First Recheck

0 actionable findings. 1 informational finding (ValidationError field casing inconsistency) — fixed for polish.

### Round 3 — Final Validation

0 actionable findings. Consensus achieved.

## Quality Gates

- `gofmt` / `goimports`: Pass
- `go vet ./...`: Pass
- `go build ./...`: Pass
- `go test -tags fts5 -race ./internal/db/... ./internal/services/...`: Pass
- `npx tsc --noEmit`: Pass
- `npx prettier --write`: Pass

## Files Changed

| File | Action |
|------|--------|
| `internal/db/migrations/008_notifications.sql` | Created |
| `internal/models/notification.go` | Created |
| `internal/db/notifications.go` | Created |
| `internal/db/notifications_test.go` | Created |
| `internal/services/notification_service.go` | Created |
| `internal/services/notification_service_test.go` | Created |
| `internal/api/notifications.go` | Created |
| `internal/api/router.go` | Modified |
| `internal/db/migrate_test.go` | Modified |
| `web/src/lib/types.ts` | Modified |
| `web/src/lib/api.ts` | Modified |
| `web/src/components/NotificationCenter.tsx` | Created |
| `web/src/components/Layout.tsx` | Modified |

## Remaining Work (Phase 13 Tiers 2-4)

- **Tier 2**: Web Push notifications (VAPID keys, service worker, webpush-go, push_subscriptions table)
- **Tier 3**: Mobile push via AWS SNS (optional, config-driven)
- **Tier 4**: Companion mobile app (React Native/Expo, separate repo)
- Frontend notification preferences in Settings page
- Wire existing services to emit notifications on events (book saved, import complete, loan overdue, etc.)
