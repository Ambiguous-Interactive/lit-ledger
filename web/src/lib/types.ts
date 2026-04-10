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
  createdAt: string;
  updatedAt: string;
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
