// Response envelopes

export interface ListResponse<T> {
  data: T[];
  meta: {
    total: number;
    limit: number;
    offset: number;
  };
}

export interface ItemResponse<T> {
  data: T;
}

export interface ErrorDetail {
  code: number;
  message: string;
}

export interface ErrorResponse {
  error: ErrorDetail;
}

// Core models

export interface Book {
  id: number;
  libraryId: number;
  title: string;
  subtitle?: string;
  description?: string;
  pageCount?: number;
  language?: string;
  publicationDate?: string;
  /**
   * Admin-only on the detail surface: the Calibre-relative filesystem path
   * of the local cover file, consumed by the BookForm edit pre-fill. The
   * server includes this key only for instance admins / the book's library
   * admins; member-facing payloads omit it. Rendering falls back to
   * `coverImageUrl` / `hasCover` + the cover endpoint.
   */
  coverImagePath?: string;
  /**
   * Short blurb distinct from `description`. Populated from Calibre's
   * `#summary` column and the LibraryThing `<summary>` tag in Wave 3+; Wave 2
   * ships the schema + DTO plumbing only.
   */
  summary?: string;
  /** User rating on a 0.0–5.0 scale. Unrated is omitted (or null) by the
   *  server; 0.0 is a legitimate distinct value. */
  rating?: number | null;
  /** Remote cover URL (e.g. LibraryThing); complements `coverImagePath`. */
  coverImageUrl?: string;
  /**
   * Derived on the server: `true` iff `coverImagePath` or `coverImageUrl`
   * is non-empty. The library grid uses this as a cheap gate to decide
   * whether to request `/api/books/{id}/cover` or render the placeholder
   * directly, avoiding a 404 round-trip per coverless tile. Always present
   * on list + detail responses; pre-server-upgrade clients may see it
   * absent, hence the `?`.
   */
  hasCover?: boolean;
  /** FK into the publishers table. Present only when the book has a publisher. */
  publisherId?: number;
  /** FK into the series table. Present only when the book belongs to a series. */
  seriesId?: number;
  /** Float position within the series. Nullable because a series can be
   *  unordered, or the book may be a prequel at position 0. */
  seriesPosition?: number;
  source: string;
  /**
   * Media-type axis describing how the book is embodied — digital ebook
   * file(s), a physical copy, both, or indeterminate. Always present on
   * wire responses after PR-3; pre-upgrade clients may see it absent,
   * hence the `?`.
   */
  mediaType?: MediaType;
  createdAt: string;
  updatedAt: string;
  /**
   * Additive cache-bust counter the backend bumps on every metadata
   * enrichment apply, including no-op merges where no other field
   * changed. The cover URL helper bakes this into `?v=${updatedAt}.${gen}`
   * so the browser refetches the cover image even when the row's
   * persisted columns are otherwise unchanged. Optional for backward
   * compat with pre-migration-026 wire responses; readers MUST treat
   * undefined as 0.
   */
  coverGeneration?: number;
}

/**
 * MediaType enumerates how a book is embodied. Must mirror the
 * `models.MediaType*` constants in `internal/models/book.go` and the
 * CHECK list in `internal/db/migrations/020_book_media_type.sql`.
 * Adding a value here is a four-touchpoint change — see
 * `.llm/skills/media-type-coverage/SKILL.md`.
 */
export type MediaType = "digital" | "physical" | "both" | "unknown";

/**
 * CANONICAL_MEDIA_TYPES is the frontend-side enumeration used by
 * FilterPanel, Dashboard, MediaTypeBadge, and the coverage test to
 * iterate every value exactly once. Order is UI-rank (digital ⇒
 * physical ⇒ both ⇒ unknown) so the Dashboard strip renders
 * deterministically.
 *
 * `as const` freezes both the tuple shape and the literal string
 * types, so consumers iterating the array get `MediaType` (not
 * `string`) and TypeScript refuses to allow in-place mutation at the
 * call site. Must stay byte-for-byte mirrored against the Go
 * `models.MediaType*` constants — see `.llm/skills/media-type-coverage/SKILL.md`
 * and the cross-file lint in `scripts/lint-media-type-coverage.sh`.
 */
export const CANONICAL_MEDIA_TYPES = [
  "digital",
  "physical",
  "both",
  "unknown",
] as const satisfies readonly MediaType[];

/**
 * MediaTypeCounts mirrors the body of `GET /api/books/media-type-counts`.
 * Every MediaType key is always present (zero-baseline); `totalBooks` is
 * the grand total across all types so the UI can reconcile drift.
 */
export interface MediaTypeCounts {
  digital: number;
  physical: number;
  both: number;
  unknown: number;
  totalBooks: number;
}

/**
 * BookFormat is one file-format copy of a book (epub, pdf, mobi, ...)
 * surfaced via `GET /api/books/{id}/formats` and the `formats` key of the
 * book-detail DTO. `relativePath` and `sizeBytes` are omitted when the
 * underlying source did not supply them.
 */
export interface BookFormat {
  id: number;
  bookId: number;
  format: string;
  relativePath?: string;
  sizeBytes?: number;
  createdAt: string;
}

/**
 * Edition is a single source-aware observation of a book — added by PR-4
 * Workstream 4c. The same Book row can carry multiple editions (e.g. a
 * Calibre ebook plus a LibraryThing paperback of the same work).
 * `isPhysical` drives the "Available as" strip and feeds the `both`
 * media_type classification on the backend.
 */
export interface Edition {
  id: number;
  bookId: number;
  sourceId: string;
  isPhysical: boolean;
  format?: string;
  externalId?: string;
  createdAt?: string;
}

/**
 * BookDetail is the payload of `GET /api/books/{id}` — the Book model plus
 * resolved publisher / series display objects. The nested objects are omitted
 * entirely (rather than sent as null) when the corresponding FK is unset or
 * the referenced row has been deleted.
 */
export interface BookDetail extends Book {
  publisher?: {
    id: number;
    name: string;
  };
  series?: {
    id: number;
    name: string;
    sortName?: string;
    position?: number;
  };
  /** Observed file formats. Omitted from the wire response when empty. */
  formats?: BookFormat[];
  /**
   * Cross-source editions. Omitted from the wire response when empty.
   * List endpoint does NOT include this key — edition rendering is a
   * detail-page affordance only.
   */
  editions?: Edition[];
  calibreDownloadFormats?: string[];
}

// Media-source registry ----------------------------------------------------

/**
 * Source mirrors `internal/sources.Source`. Fetched via `GET /api/sources`
 * and used as the single source of truth for UI badges, filters, and
 * dashboard stats.
 */
export interface Source {
  id: string;
  displayName: string;
  icon: string;
  routeSlug: string;
  surfaced: boolean;
}

/**
 * SourceCount is one row of the `GET /api/books/source-counts` response.
 */
export interface SourceCount {
  source: string;
  count: number;
}

export interface Author {
  id: number;
  name: string;
  sortName?: string;
  bio?: string;
  externalIds?: string;
}

export interface Contact {
  id: number;
  name: string;
  email?: string;
  phone?: string;
  address?: string;
  notes?: string;
  createdAt: string;
}

export interface Loan {
  id: number;
  bookInstanceId: number;
  contactId: number;
  type: string;
  dateOut: string;
  expectedReturnDate?: string | null;
  actualReturnDate?: string | null;
  notes?: string;
  createdAt: string;
}

export interface Category {
  id: number;
  name: string;
  parentId?: number | null;
  slug: string;
}

export interface Tag {
  id: number;
  name: string;
  color?: string;
}

// App config

export interface AppConfig {
  key: string;
  value: string;
}

export interface ThemeColors {
  primary: string;
  primaryForeground: string;
  secondary: string;
  secondaryForeground: string;
  accent: string;
  accentForeground: string;
  background: string;
  foreground: string;
  muted: string;
  mutedForeground: string;
  card: string;
  cardForeground: string;
  border: string;
  input: string;
  ring: string;
  destructive: string;
  destructiveForeground: string;
  sidebar: string;
  sidebarForeground: string;
  popover: string;
  popoverForeground: string;
  success: string;
  successForeground: string;
  warning: string;
  warningForeground: string;
  sidebarBorder: string;
  sidebarAccent: string;
  sidebarAccentForeground: string;
}

// Per-theme typography, radius, and heading treatment. Optional on a
// ThemeDefinition: warm/paper/dusk share the global serif/sans/mono stacks and
// radius scale, so they omit it. The dispatch theme overrides them (Geist,
// tighter radii, lowercase headings), and applyTheme() resets to the defaults
// whenever a definition omits an appearance, so switching away from dispatch
// restores the standard look.
export interface ThemeAppearance {
  fontSans: string;
  fontSerif: string;
  fontMono: string;
  radii: {
    xs: string;
    sm: string;
    md: string;
    lg: string;
    xl: string;
  };
  headingTransform: "none" | "lowercase";
  headingWeight: string;
  chart: readonly [string, string, string, string, string, string];
}

export interface ThemeDefinition {
  name: string;
  colors: ThemeColors;
  appearance?: ThemeAppearance;
}

// Filter types

export interface BookFilters {
  category?: number;
  tag?: number;
  language?: string;
  sort?: string;
  readingStatus?: string;
  /** Multi-select source filter (list of registry source ids). */
  sources?: string[];
  /**
   * Multi-select media-type filter. Values MUST be drawn from the
   * MediaType union; the API rejects any other string with a
   * ValidationError.
   */
  mediaTypes?: MediaType[];
}

// Metadata enrichment types

export interface BookMetadata {
  title?: string;
  subtitle?: string;
  description?: string;
  authors?: string[];
  publishers?: string[];
  publicationDate?: string;
  language?: string;
  pageCount?: number;
  categories?: string[];
  coverUrl?: string;
  isbn10?: string;
  isbn13?: string;
  lccn?: string;
  oclc?: string;
  openLibraryId?: string;
  googleId?: string;
}

/**
 * Candidate mirrors `internal/metadata.Candidate`. One ranked
 * top-K result from a single source's title search (or a one-element
 * slice from an ISBN lookup). `confidence` is in [0,1]; `reason`
 * names the variant that produced the hit and is one of the
 * `Reason*` constants exported from the Go side ("original",
 * "stripped-decoration", "stripped-subtitle", "no-author", "isbn").
 */
export interface Candidate {
  metadata: BookMetadata;
  confidence: number;
  reason?: string;
}

export interface SourceResult {
  source: string;
  metadata?: BookMetadata;
  /**
   * Ranked top-K candidates from this source. Mirrors the Go
   * `SourceResult.Candidates`. `metadata` is a convenience mirror of
   * `candidates[0].metadata` for callers that only want the top-1.
   */
  candidates?: Candidate[];
  rawData?: string;
  error?: string;
}

export interface EnrichmentResult {
  merged: BookMetadata;
  sources: SourceResult[];
  /**
   * Confidence of the winning candidate when the backend could merge a
   * result. The bulk-apply path compares it with the per-job confidence floor.
   */
  topConfidence?: number;
  /**
   * Source names whose candidate values appear in `merged`, in
   * first-appearance order (top winner first). Mirrors the Go
   * `EnrichmentResult.ContributingSources`.
   */
  contributingSources?: string[];
  /**
   * Maps a `BookMetadata` JSON tag (`title`, `coverUrl`, `authors`,
   * etc.) to the confidence of the candidate whose value landed in
   * that field of `merged`. The bulk-apply `confident-overwrite`
   * gate consults this to decide whether to replace a curated value.
   */
  contributingByField?: Record<string, number>;
}

export interface MetadataSource {
  id: number;
  bookId: number;
  source: string;
  externalId?: string;
  fetchedAt: string;
  rawData?: string;
}

// Request types for creating/updating

export interface CreateBookRequest {
  title: string;
  subtitle?: string;
  description?: string;
  pageCount?: number;
  language?: string;
  publicationDate?: string;
  /**
   * Local Calibre-relative cover path. The backend cover handler resolves
   * this against the active Calibre library root. URL-shaped values must
   * NOT be written here — use `coverImageUrl` instead. The
   * `routeCoverValue` helper in `web/src/lib/cover-routing.ts` does this
   * split and is the canonical way to set either field from a single
   * user-picked value (see the EnrichmentPanel apply path). Pass `null`
   * to explicitly clear; omit (`undefined`) to leave the existing column
   * untouched on the backend.
   */
  coverImagePath?: string | null;
  /**
   * Remote http(s) cover URL the backend redirects to. URL-shaped values
   * picked by enrichment land here. Pass `null` to clear; omit to leave
   * untouched. See `coverImagePath` for the routing helper.
   */
  coverImageUrl?: string | null;
}

export interface CreateAuthorRequest {
  name: string;
  sortName?: string;
  bio?: string;
  externalIds?: string;
}

export interface CreateContactRequest {
  name: string;
  email?: string;
  phone?: string;
  address?: string;
  notes?: string;
}

export interface CreateLoanRequest {
  bookInstanceId: number;
  contactId: number;
  type: string;
  expectedReturnDate?: string;
  notes?: string;
}

export interface CreateCategoryRequest {
  name: string;
  parentId?: number | null;
  slug: string;
}

export interface CreateTagRequest {
  name: string;
  color?: string;
}

// Book relationship types

export interface BookRelationships {
  authors: { bookId: number; authorId: number; role: string }[];
  categoryIds: number[];
  tagIds: number[];
}

export interface SetBookRelationshipsRequest {
  authorIds: number[];
  categoryIds: number[];
  tagIds: number[];
}

// Backup types

export interface BackupRecord {
  id: number;
  filename: string;
  sizeBytes: number;
  type: string;
  status: string;
  startedAt: string;
  completedAt?: string;
  errorMessage?: string;
  notes?: string;
}

// Calibre integration types

export interface CalibreLibrary {
  id: number;
  ownerLibraryId: number;
  name: string;
  libraryPath: string;
  isActive: boolean;
  lastSyncAt?: string;
  currentTitleConflicts?: CalibreTitleConflict[];
  currentFieldConflicts?: CalibreFieldConflict[];
  createdAt: string;
  updatedAt: string;
}

interface CalibreTitleConflict {
  calibreBookId: number;
  bookId: number;
  sourceTitle: string;
  catalogTitle: string;
  sourceIdentityChanged?: boolean;
}

interface CalibreFieldConflict {
  calibreBookId: number;
  bookId: number;
  field: string;
  sourceValue: string;
  catalogValue: string;
}

export interface CalibreSyncLog {
  id: number;
  libraryId: number;
  status: string; // "running", "completed", "failed"
  booksAdded: number;
  booksUpdated: number;
  booksSkipped: number;
  titleConflicts?: CalibreTitleConflict[];
  fieldConflicts?: CalibreFieldConflict[];
  errorMessage?: string;
  startedAt: string;
  completedAt?: string;
}

export interface CreateCalibreLibraryRequest {
  name: string;
  libraryPath: string;
}

export interface UpdateCalibreLibraryRequest {
  name: string;
  libraryPath: string;
  isActive?: boolean;
}

// Phase 6: overlap / presence / versions / schedules

export interface CalibreOverlapRow {
  bookId: number;
  libraryIds: number[];
  libraryCount: number;
}

export interface CalibreBookPresence {
  id: number;
  syncLogId: number;
  libraryId: number;
  calibreBookId: number;
  bookId?: number | null;
  fileHash?: string | null;
  /** ISO 8601 timestamp — the backend marshals UnixTime as string. */
  observedAt: string;
}

export interface CalibreBookTombstone {
  id: number;
  libraryId: number;
  calibreBookId: number;
  bookId?: number | null;
  lastHash?: string | null;
  firstSeenAt: string;
  lastSeenAt: string;
  removedAt?: string | null;
}

export interface BookPresenceTimeline {
  bookId: number;
  observations: CalibreBookPresence[];
  tombstones: CalibreBookTombstone[];
}

export interface BookVersion {
  hash: string;
  firstSeenAt: string;
  lastSeenAt: string;
  libraryIds: number[];
}

export type ScheduleKind = "sync" | "backup";
export type ScheduleStatus = "success" | "failure" | "skipped" | "running";

export interface CalibreSchedule {
  id: number;
  libraryId: number;
  kind: ScheduleKind;
  cron?: string | null;
  intervalSeconds?: number | null;
  enabled: boolean;
  nextRunAt?: string | null;
  lastRunAt?: string | null;
  lastStatus?: ScheduleStatus | null;
  lastError?: string | null;
  createdAt: string;
  updatedAt: string;
}

export interface CreateCalibreScheduleRequest {
  kind: ScheduleKind;
  cron?: string | null;
  intervalSeconds?: number | null;
  enabled: boolean;
}

export interface UpdateCalibreScheduleRequest {
  cron?: string | null;
  intervalSeconds?: number | null;
  enabled: boolean;
}

// Import/Export types

export interface ImportHistory {
  id: number;
  libraryId: number;
  source: string;
  filename?: string;
  recordCount?: number;
  importedAt: string;
  status: string;
  errors?: string;
}

// LLM Recommendation types

export interface Recommendation {
  id: number;
  bookId: number;
  title: string;
  author?: string;
  reason?: string;
  confidence: number;
  source: string; // "embedding" or "llm"
  generatedAt: string;
  dismissed: boolean;
}

export interface LLMStatus {
  available: boolean;
  url: string;
  models?: string[];
  activeModel: string;
  embedModel: string;
  error?: string;
}

export interface LLMEnhancementResult {
  description?: string;
  tags?: string[];
  categories?: string[];
  summary?: string;
}

// Wizard types

export interface WizardState {
  currentStep: string;
  completed: boolean;
  stepData: Record<string, unknown>;
}

// Ebook Sync types

export interface EbookSyncConfig {
  id: number;
  libraryId: number;
  name: string;
  method: string; // 'folder_watch' | 'webhook'
  folderPath?: string;
  filePatterns: string;
  webhookSecret?: string;
  webhookSecretConfigured?: boolean;
  isActive: boolean;
  isRunning: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface EbookSyncEvent {
  id: number;
  libraryId: number;
  configId?: number;
  source: string;
  filePath?: string;
  fileName: string;
  format: string;
  status: string; // 'pending' | 'processing' | 'completed' | 'failed'
  bookId?: number;
  errorMessage?: string;
  createdAt: string;
  completedAt?: string;
}

export interface CreateSyncConfigRequest {
  libraryId?: number;
  name: string;
  method: string;
  folderPath?: string;
  filePatterns?: string;
  webhookSecret?: string;
}

export interface UpdateSyncConfigRequest {
  name: string;
  method: string;
  folderPath?: string;
  filePatterns?: string;
  webhookSecret?: string;
  isActive?: boolean;
}

export interface WebhookPayload {
  title: string;
  author?: string;
  format: string;
  filePath?: string;
  metadata?: Record<string, string>;
}

// Mega Library Backup types

export interface MegaBackupRecord {
  id: number;
  sourcePath: string;
  destinationPath: string;
  backupType: string;
  status: string; // 'pending' | 'running' | 'completed' | 'failed'
  totalFiles: number;
  totalSize: number;
  filesCopied: number;
  bytesCopied: number;
  filesSkipped: number;
  metadataDbBackedUp: boolean;
  verificationStatus?: string;
  verificationDetails?: string;
  errorMessage?: string;
  startedAt: string;
  completedAt?: string;
  durationMs: number;
}

export interface MegaBackupConfig {
  enabled: boolean;
  sourcePath: string;
  destinationPath: string;
  frequency: string; // 'manual' | 'hourly' | 'daily' | 'weekly'
  time: string;
  dayOfWeek: string;
  verifyAfterBackup: boolean;
  verifyFileHashes: boolean;
  hashSamplePercentage: number;
  retentionCount: number;
  retentionDays: number;
  compression: boolean;
  notifyOnSuccess: boolean;
  notifyOnFailure: boolean;
  maxBandwidthMbps: number;
}

export interface MegaBackupVerifyResult {
  status: string;
  metadataDbOk: boolean;
  fileCountMatch: boolean;
  fileSizeMatch: boolean;
  hashChecksRun: number;
  hashChecksPassed: number;
  details: string;
}

export interface MegaBackupRestoreRequest {
  backupId: number;
  targetPath: string;
  dryRun: boolean;
  restoreDb: boolean;
  pathPattern?: string;
}

export interface MegaBackupRestoreResult {
  dryRun: boolean;
  filesRestored: number;
  bytesRestored: number;
  dbRestored: boolean;
  errors?: string[];
}

export interface MegaBackupStatus {
  config: MegaBackupConfig;
  lastBackup?: MegaBackupRecord;
}

// Notification types

export interface Notification {
  id: number;
  type: "success" | "error" | "warning" | "info";
  title: string;
  body?: string;
  category: string;
  isRead: boolean;
  // null/undefined = SYSTEM notification (instance-admin-only); a number scopes
  // the notification to that library's active members.
  libraryId?: number | null;
  metadata?: string;
  createdAt: string;
}

// User content types (Phase 14)

export interface UserRating {
  id: number;
  bookId: number;
  rating: number; // 1-5
  createdAt: string;
  updatedAt: string;
}

export interface UserReview {
  id: number;
  bookId: number;
  reviewText: string;
  containsSpoilers: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface ReadingStatus {
  id: number;
  bookId: number;
  status: "want_to_read" | "reading" | "read" | "abandoned";
  startedAt?: string;
  finishedAt?: string;
  updatedAt: string;
}

export interface PersonalRecommendation {
  id: number;
  bookId: number;
  contactId: number;
  note?: string;
  createdAt: string;
}

export interface SetRatingRequest {
  rating: number;
}

export interface SetReviewRequest {
  reviewText: string;
  containsSpoilers: boolean;
}

export interface SetReadingStatusRequest {
  status: "want_to_read" | "reading" | "read" | "abandoned";
}

export interface RecommendToContactRequest {
  contactId: number;
  note?: string;
}

export type ReadingStatusCounts = Record<string, number>;

// Recommendation engine types

export interface EngineResult {
  title: string;
  author?: string;
  source: string;
  score: number;
  reason?: string;
}

export interface AwardSummary {
  name: string;
  description: string;
  bookCount: number;
}

// Recommendation providers (engine registry). The backend exposes these
// via GET /api/recommendations/providers; the frontend uses them to render
// the engine switcher on the Recommendations page. A provider with
// available=false is still shown as a disabled tab so the user can tell
// the engine exists but is not ready (e.g. Ollama offline, API key
// missing).
export interface RecommendationProvider {
  id: string;
  displayName: string;
  available: boolean;
  capabilities: string[];
}

// Live recommendation result returned by a Provider's Suggest call. This
// is different from the persisted `Recommendation` type (which is what
// the LLM pipeline stores in the DB) because other providers may not
// persist anything at all — the shape here mirrors the Go-side
// `recommendations.Result` struct.
export interface RecommendationResult {
  bookId: number;
  externalId?: string;
  title: string;
  authors?: string[];
  score: number;
  reason?: string;
  source: string;
}

// ---------------------------------------------------------------------------
// Push Subscriptions
// ---------------------------------------------------------------------------

export interface PushSubscription {
  id: number;
  endpoint: string;
  keyP256dh: string;
  keyAuth: string;
  userAgent?: string;
  createdAt: string;
}

// ---------------------------------------------------------------------------
// Source Connectors (commit 3 of the sources overhaul)
// ---------------------------------------------------------------------------

export type SourceCapability =
  | "one_shot_import"
  | "continuous_sync"
  | "test_connection"
  | "multiple_accounts";

export interface SourceConnectorDescriptor {
  id: string;
  displayName: string;
  icon: string;
  capabilities: SourceCapability[];
  settingsSchema: Record<string, unknown>;
}

export interface SourceConfig {
  id: number;
  libraryId: number;
  sourceId: string;
  label: string;
  settings: Record<string, unknown>;
  enabled: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface SourceConfigSchedule {
  configId: number;
  cron: string;
  lastRun?: string | null;
  nextRun?: string | null;
}

export interface SourceSyncReport {
  added: number;
  updated: number;
  removed: number;
  skipped: number;
  errors?: string[];
  /**
   * Elapsed wall-clock duration of the import/sync, in nanoseconds.
   * Matches the backend's `connector.SyncReport.Duration`
   * (`json:"durationNanos"`) tag. Divide by 1e6 for milliseconds, 1e9 for
   * seconds.
   */
  durationNanos: number;
}

export interface SourceTestResult {
  ok: boolean;
  message?: string;
}

// ---------------------------------------------------------------------------
// Dependency status (Phase 7 frontend, mirrors the Go `deps.DepStatus` body
// returned by `GET /api/deps`).
// ---------------------------------------------------------------------------
//
// The `mode` field reflects the configured choice; `health.reportedMode` and
// `health.effectiveMode` may diverge when `auto` falls back to `external`
// because the supervisor is unreachable. The Settings UI surfaces both
// values so log/banner copy never silently lies (per Phase 3 design notes).
export type DependencyMode = "auto" | "external";

/**
 * DependencyPhase mirrors the Go `deps.Phase` constants. The reconciler
 * (introduced alongside the Wave 2 deps lifecycle work) drives this value
 * through a state machine surfaced on `DependencyHealth.phase`. The zero
 * value (empty string or undefined) is interpreted as `idle` for UI
 * purposes — older clients pre-reconciler simply will not see this key
 * on the wire and should fall back to the binary `healthy` flag.
 */
export type DependencyPhase =
  "disabled" | "idle" | "pulling" | "starting" | "running" | "failed";

export interface DependencyHealth {
  /** What the user configured. */
  reportedMode: DependencyMode;
  /** What the runtime is actually using right now (may differ if the
   *  supervisor is unreachable and `auto` fell back to `external`). */
  effectiveMode: DependencyMode;
  healthy: boolean;
  /** Free-form English string for unhealthy states; empty when healthy. */
  reason?: string;
  /**
   * Lifecycle phase reported by the deps reconciler. Absent from
   * pre-Wave-2 servers; renderers MUST treat undefined / "" as `idle`.
   * Drives the phase pill in <DependencyStatusCard>.
   */
  phase?: DependencyPhase;
  /**
   * Wall-clock time the most recent EnsureRunning attempt was kicked off,
   * RFC3339 (Go time.Time JSON encoding). Optional — only populated while
   * the reconciler has driven at least one attempt for this dep.
   */
  attemptStartedAt?: string;
}

/**
 * EnsureResponse mirrors the Go `api.EnsureResponse` body returned by
 * `POST /api/deps/:id/ensure` and `POST /api/deps/:id/restart`. Wrapped
 * in `ItemResponse<EnsureResponse>` on the wire. `reason` is populated
 * for non-2xx status responses (and for 200 responses it is omitted).
 */
export interface EnsureResponse {
  phase: DependencyPhase;
  reason?: string;
}

export interface DependencyEndpoint {
  url: string;
  /** Whether the endpoint is currently reachable. UI uses this to decide
   *  whether to surface the URL or the remediation banner. */
  ready: boolean;
  /** Optional explanation for `ready=false`. */
  reason?: string;
}

/**
 * Structured remediation hint attached to a `DepStatus` when the backend
 * recognises a known failure mode it can suggest a one-line fix for.
 *
 * `kind` is a stable discriminator -- the UI keys its rendering off this
 * value so new remediations can be added without breaking older clients.
 * Recognised kinds today:
 *   - `"dev-no-supervisor"`: auto-mode dep failed because the supervisor
 *     sidecar is not running (surfaced when `health.reason` mentions
 *     `dial unix`); the backend ships a copy-able `command`.
 *   - `"host-bind-missing"`: the supervisor passed a bind source the host
 *     docker daemon could not resolve (surfaced when `health.reason`
 *     mentions `bind source path does not exist`); the backend ships a
 *     `doc` link because the fix requires editing compose config rather
 *     than running a shell one-liner.
 *   - `"dep-runtime-spec-incompatible"`: the dependency image is not
 *     compatible with the current supervisor runtime profile; the backend
 *     ships a runbook URL.
 *   - `"dep-data-dir-unwritable"`: the dependency could not write required
 *     bootstrap state into its persistent data directory; the backend ships
 *     a runbook URL.
 *   - `"dep-restart-loop"`: the dependency is stuck in a restart loop and
 *     the backend ships a runbook URL for diagnostics.
 *
 * `command` is the suggested shell command operators can copy verbatim;
 * `doc` is the URL of a runbook or help page for kinds whose remediation
 * is config-side rather than command-line.
 */
export interface DependencyRemediation {
  kind:
    | "dev-no-supervisor"
    | "host-bind-missing"
    | "dep-runtime-spec-incompatible"
    | "dep-data-dir-unwritable"
    | "dep-restart-loop"
    | (string & {});
  command?: string;
  doc?: string;
}

export interface DepStatus {
  id: string;
  enabledKey: string;
  modeKey: string;
  mode: DependencyMode;
  health: DependencyHealth;
  endpoint: DependencyEndpoint;
  /** Optional actionable remediation surfaced when the backend recognises
   *  a known failure shape. Absent when no hint applies (the wire payload
   *  uses `omitempty`). */
  remediation?: DependencyRemediation;
}

// ---------------------------------------------------------------------------
// System status (Phase 7 frontend, mirrors `GET /api/system/status`).
// ---------------------------------------------------------------------------

export type SystemStatus = import("@lit-ledger/domain").SystemStatusPayload;

export interface CreateSourceConfigRequest {
  libraryId?: number;
  sourceId: string;
  label: string;
  settings?: Record<string, unknown>;
  enabled?: boolean;
}

export interface UpdateSourceConfigRequest {
  label?: string;
  settings?: Record<string, unknown>;
  enabled?: boolean;
}

// Bulk metadata enrichment jobs ------------------------------------------

/**
 * EnrichmentJobStatus mirrors `models.EnrichmentJobStatus` in
 * `internal/models/enrichment_job.go`. The persistent job worker uses the
 * 'queued' / 'running' states transiently; 'completed', 'failed', and
 * 'cancelled' are terminal.
 */
export type EnrichmentJobStatus =
  "queued" | "running" | "completed" | "failed" | "cancelled";

/**
 * EnrichmentJobBookStatus mirrors `models.EnrichmentJobBookStatus` — the
 * per-book outcome surfaced in the progress modal's per-book table.
 */
export type EnrichmentJobBookStatus =
  "pending" | "succeeded" | "failed" | "skipped";

/**
 * EnrichmentMissingField is the set of per-field "is empty" tokens accepted
 * by EnrichmentFilter.missing. Mirrors the `models.EnrichmentMissing*`
 * constants. Adding a value is a four-touchpoint change (model + SQL filter
 * + this union + the missing-field skill).
 */
export type EnrichmentMissingField =
  "cover" | "description" | "pageCount" | "publicationDate";

/**
 * EnrichmentFilter is the wire payload for POST /api/enrichment/jobs and
 * /api/enrichment/jobs/preview.
 *
 * `bookIds` short-circuits the filter: when non-empty, the worker enriches
 * exactly those books and ignores every other field. Otherwise the named
 * fields compose with AND semantics across dimensions and OR semantics
 * across `missing[]` entries.
 */
export interface EnrichmentFilter {
  bookIds?: number[];
  mediaType?: MediaType;
  source?: string;
  authorContains?: string;
  titleContains?: string;
  missing?: EnrichmentMissingField[];
}

/**
 * EnrichmentJob is the persistent job state surfaced by every enrichment
 * endpoint. `progress` is in [0,1] and is recomputed on every read from
 * `processedBooks` / `totalBooks`.
 */
export interface EnrichmentJob {
  id: number;
  libraryId: number;
  status: EnrichmentJobStatus;
  filter: EnrichmentFilter;
  totalBooks: number;
  processedBooks: number;
  succeededBooks: number;
  failedBooks: number;
  createdAt: string;
  startedAt?: string;
  finishedAt?: string;
  lastError?: string;
  progress: number;
}

/**
 * EnrichmentJobBook is one per-book outcome row from
 * GET /api/enrichment/jobs/:id (under the paginated `books` envelope).
 */
export interface EnrichmentJobBook {
  jobId: number;
  bookId: number;
  status: EnrichmentJobBookStatus;
  error?: string;
  processedAt?: string;
}

/**
 * ContentReportStatus is the review state of a member-filed report. Only
 * open reports appear in the admin queue; dismissal preserves the row.
 */
export type ContentReportStatus = "open" | "dismissed";

/**
 * ContentReport is one member-filed report targeting a book or a member.
 * Exactly one of `bookId` / `reportedUserId` is set: book reports carry a
 * null `reportedUserId`, member reports a null `bookId`.
 */
export interface ContentReport {
  id: number;
  libraryId: number;
  /** The reported book; null when the report targets a member. */
  bookId?: number | null;
  /** The reported user; null when the report targets a book. */
  reportedUserId?: number | null;
  reporterUserId: number;
  reason: string;
  status: ContentReportStatus;
  dismissedByUserId?: number | null;
  dismissalNote?: string | null;
  createdAt: string;
  updatedAt: string;
}

/**
 * ContentReportView is the admin-queue projection of a report with the
 * reported book's title and reported user's display name joined in.
 */
export interface ContentReportView extends ContentReport {
  /** The reported book's title; null when the report targets a member. */
  bookTitle: string | null;
  /** The reported user's display name; null when the report targets a book. */
  reportedUserName: string | null;
}
