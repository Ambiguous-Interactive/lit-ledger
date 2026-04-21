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
  title: string;
  subtitle?: string;
  description?: string;
  pageCount?: number;
  language?: string;
  publicationDate?: string;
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
}

/**
 * MediaType enumerates how a book is embodied. Must mirror the
 * `models.MediaType*` constants in `internal/models/book.go` and the
 * CHECK list in `internal/db/migrations/020_book_media_type.sql`.
 * Adding a value here is a four-touchpoint change — see
 * `.llm/skills/media-type-coverage.md`.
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
 * `models.MediaType*` constants — see `.llm/skills/media-type-coverage.md`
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

export interface ThemeDefinition {
  name: string;
  colors: ThemeColors;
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

export interface SourceResult {
  source: string;
  metadata?: BookMetadata;
  rawData?: string;
  error?: string;
}

export interface EnrichmentResult {
  merged: BookMetadata;
  sources: SourceResult[];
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
  coverImagePath?: string;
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
  name: string;
  libraryPath: string;
  isActive: boolean;
  lastSyncAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface CalibreSyncLog {
  id: number;
  libraryId: number;
  status: string; // "running", "completed", "failed"
  booksAdded: number;
  booksUpdated: number;
  booksSkipped: number;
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

export interface CreateSourceConfigRequest {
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
