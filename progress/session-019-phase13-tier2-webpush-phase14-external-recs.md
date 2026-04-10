# Session 019 — Phase 13 Tier 2: Web Push Notifications & Phase 14 Steps 1-3: External Recommendation Engine

**Date**: 2026-04-07
**Status**: Complete

---

## Overview

This session implemented two features:

1. **Phase 13 Tier 2: Web Push Notifications** — VAPID key management, push subscription CRUD, encrypted web push delivery via `webpush-go`, browser service worker, and frontend push permission/subscription UI.
2. **Phase 14 Steps 1-3: External Recommendation Engine** — TasteDive API client, embedded award list data (Hugo, Nebula, Pulitzer, National Book Award, Booker), and a multi-source engine orchestrator with deduplication, scoring, caching, and API endpoints.

---

## Phase 13 Tier 2: Web Push Notifications

### New Files

| File                                                | Purpose                                                                                  |
| --------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| `internal/db/migrations/010_push_subscriptions.sql` | `push_subscriptions` table (endpoint, p256dh key, auth key, user agent)                  |
| `internal/models/push_subscription.go`              | `PushSubscription` domain model                                                          |
| `internal/db/push_subscriptions.go`                 | Repository: Create, GetByEndpoint, List, Delete, DeleteByEndpoint                        |
| `internal/db/push_subscriptions_test.go`            | 10 test functions covering all repository operations                                     |
| `internal/notifications/webpush.go`                 | VAPID key generation/storage, subscription management, web push sending via `webpush-go` |
| `internal/api/push.go`                              | REST endpoints: VAPID key, subscribe, unsubscribe, list subscriptions, test push         |
| `web/public/sw.js`                                  | Service worker handling push events, notification clicks, skipWaiting                    |
| `web/src/components/PushNotificationSettings.tsx`   | Frontend component: enable/disable push, subscription status, test button                |

### Modified Files

| File                                        | Change                                                                                    |
| ------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `internal/services/notification_service.go` | Constructor injection of optional `WebPushService`; async web push on notification create |
| `internal/api/router.go`                    | Added push routes, reordered initialization for dependency injection                      |
| `internal/db/migrate_test.go`               | Updated migration count from 9 to 10                                                      |
| `web/src/lib/types.ts`                      | Added `PushSubscription` interface                                                        |
| `web/src/lib/api.ts`                        | Added 5 push notification API functions                                                   |
| `go.mod` / `go.sum`                         | Added `webpush-go` v1.4.0 dependency                                                      |

### API Endpoints

| Method | Path                      | Purpose                                   |
| ------ | ------------------------- | ----------------------------------------- |
| `GET`  | `/api/push/vapid-key`     | Get public VAPID key for frontend         |
| `POST` | `/api/push/subscribe`     | Register browser push subscription        |
| `POST` | `/api/push/unsubscribe`   | Remove push subscription by endpoint      |
| `GET`  | `/api/push/subscriptions` | List subscriptions (keys redacted)        |
| `POST` | `/api/push/test`          | Send test notification to all subscribers |

### Key Design Decisions

- VAPID keys generated on first use and persisted in `app_config` table
- Mutex-protected key generation prevents TOCTOU race conditions
- Stale subscriptions (404/410 from push service) auto-cleaned
- Endpoint URL validation enforces HTTPS only (prevents SSRF)
- Subscription list redacts cryptographic keys for security

---

## Phase 14 Steps 1-3: External Recommendation Engine

### New Files

| File                                      | Purpose                                                      |
| ----------------------------------------- | ------------------------------------------------------------ |
| `internal/recommendations/tastedive.go`   | TasteDive API client with rate-limit awareness               |
| `internal/recommendations/awards.go`      | 5 award lists (50 books total) with round-robin interleaving |
| `internal/recommendations/engine.go`      | Multi-source orchestrator with dedup, scoring, caching       |
| `internal/recommendations/awards_test.go` | 4 tests: data integrity, search, owned exclusion, limits     |
| `internal/recommendations/engine_test.go` | 2 tests: dedup logic and owned-book exclusion                |
| `internal/api/recommendation_engine.go`   | REST handler for engine endpoints                            |

### Modified Files

| File                     | Change                                         |
| ------------------------ | ---------------------------------------------- |
| `internal/api/router.go` | Added recommendation engine routes and imports |

### API Endpoints

| Method | Path                             | Purpose                                 |
| ------ | -------------------------------- | --------------------------------------- |
| `GET`  | `/api/books/:id/discover`        | Multi-source recommendations for a book |
| `GET`  | `/api/books/:id/discover/cached` | Cached recommendations for a book       |
| `GET`  | `/api/discover/awards`           | Award-winning books not in library      |
| `GET`  | `/api/discover/awards/lists`     | Available award list summaries          |

### Award Lists Included

| Award                         | Count | Years     |
| ----------------------------- | ----- | --------- |
| Hugo Award (Best Novel)       | 10    | 2015-2024 |
| Nebula Award (Best Novel)     | 10    | 2015-2024 |
| Pulitzer Prize (Fiction)      | 10    | 2015-2024 |
| National Book Award (Fiction) | 10    | 2015-2024 |
| Booker Prize                  | 10    | 2015-2024 |

### Key Design Decisions

- Engine deduplicates by normalized title, keeping highest-scored entry
- Owned books automatically excluded from recommendations
- Award recommendations interleaved round-robin across lists for diversity
- TasteDive responses size-limited (5 MB) to prevent memory exhaustion
- Pagination in `getOwnedTitles` handles libraries of any size
- Results cached in `recommendation_cache` table via existing repository

---

## Adversarial Review Summary

- **Round 1**: 17 actionable findings, 7 informational
- **Remediation**: All 17 actionable findings fixed
- **Recheck 1**: 0 actionable findings
- **Recheck 2**: 0 actionable findings
- **Consensus**: Achieved after 2 consecutive clean rechecks

### Key Remediations

1. VAPID key generation race condition fixed with sync.Mutex
2. Error handling in EnsureVAPIDKeys now distinguishes ErrNotFound from transient DB errors
3. Constructor injection replaced SetWebPush to eliminate data race
4. HTTPS-only endpoint validation prevents SSRF
5. Subscription list redacts cryptographic keys
6. TasteDive type filter made case-insensitive
7. Response body size-limited for external API calls
8. Award recommendations interleaved for diversity
9. Dedup function keeps highest-scored entry
10. Service worker includes skipWaiting for immediate activation

---

## Test Results

- All Go tests pass (`go test -tags fts5 ./internal/db/... ./internal/recommendations/...`)
- Build succeeds (`go build -tags fts5 ./...`)
- Formatting clean (`gofmt -l .` and `goimports -l .` return no output)
