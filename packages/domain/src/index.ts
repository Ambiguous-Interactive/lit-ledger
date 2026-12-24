/**
 * Library-relative roles. Keep in lockstep with
 * docs/permissions/permission-matrix.yaml `roles:` (Phase 2 design).
 * `instance_admin` holds every library-scoped permission implicitly
 * across every library.
 */
export const LIBRARY_ROLES = [
  "instance_admin",
  "library_admin",
  "contributor",
  "reader",
  "revoked",
] as const;
export type LibraryRole = (typeof LIBRARY_ROLES)[number];
export type ActiveLibraryMembershipRole = Extract<
  LibraryRole,
  "library_admin" | "contributor" | "reader"
>;
export type LibraryMembershipRole = Exclude<LibraryRole, "instance_admin">;

/**
 * Permission vocabulary used by Phase 6 authz middleware + service
 * filters. Keep in lockstep with
 * docs/permissions/permission-matrix.yaml `permissions:`.
 */
export const LIBRARY_PERMISSIONS = [
  // Reading / browsing.
  "library.view_metadata",
  "library.search",
  "library.view_covers",
  "library.download_clean",
  // Contribution / mutation.
  "library.upload",
  "library.edit_metadata",
  "library.create_collection",
  // Membership management.
  "library.invite_member",
  "library.manage_members",
  // Operator / admin surfaces.
  "library.manage_source_configs",
  "library.manage_backups",
  "library.view_observability",
  "library.manage_loans",
  "library.manage_contacts",
  // Per-user (always scoped to the calling user).
  "user.manage_own_ratings",
  "user.manage_own_reviews",
  "user.manage_own_reading_status",
  "user.manage_own_recommendations",
  "user.manage_own_notifications",
  // Instance-wide.
  "instance.manage_settings",
  "instance.manage_dependencies",
  "instance.manage_observability",
  "instance.browse_filesystem",
  "instance.run_unsafe_admin",
] as const;
export type LibraryPermission = (typeof LIBRARY_PERMISSIONS)[number];

/**
 * Contact lifecycle states. Contacts are independent of users; the
 * states model the address-book → invited → user-linked progression.
 * Keep in lockstep with docs/permissions/permission-matrix.yaml
 * `contact_states:`.
 */
export const CONTACT_STATES = [
  "unlinked",
  "invited",
  "claimed",
  "merged",
  "revoked",
] as const;
export type ContactState = (typeof CONTACT_STATES)[number];

/**
 * Static classification value for every API route. Sourced from
 * docs/permissions/route-classification.yaml. Phase 6 middleware
 * keys off this taxonomy:
 *
 *   public          — pre-auth (health probes, OIDC start/callback).
 *   authenticated   — any signed-in user.
 *   library-scoped  — caller's library memberships gate the result.
 *   admin-scoped    — library_admin or instance_admin (per route).
 *   unsafe-admin    — gated by api.unsafeAdminMiddleware; off by default.
 */
export const ROUTE_CLASSIFICATIONS = [
  "public",
  "authenticated",
  "library-scoped",
  "admin-scoped",
  "unsafe-admin",
] as const;
export type RouteClassification = (typeof ROUTE_CLASSIFICATIONS)[number];

export const MEDIA_TYPES = ["unknown", "digital", "physical", "both"] as const;
export type MediaType = (typeof MEDIA_TYPES)[number];

export const UPLOAD_STATES = [
  "uploading",
  "uploaded",
  "scanning",
  "clean",
  "infected",
  "failed",
  "quarantined",
  "rejected",
] as const;
export type UploadState = (typeof UPLOAD_STATES)[number];

// The scan statuses that let a staged EPUB proceed to edition review:
// "clean" from a configured malware scanner, "unscanned" from a server
// running without one. "scanning" and a missing verdict keep waiting.
export const UPLOAD_SCANS_READY_FOR_REVIEW = ["clean", "unscanned"] as const;
export type UploadScanReadyForReview = (typeof UPLOAD_SCANS_READY_FOR_REVIEW)[number];
export const uploadScanReadyForReview = (
  scanStatus: string | undefined,
): scanStatus is UploadScanReadyForReview =>
  (UPLOAD_SCANS_READY_FOR_REVIEW as readonly string[]).includes(scanStatus ?? "");

export const READING_STATUSES = [
  "want_to_read",
  "reading",
  "read",
  "abandoned",
] as const;
export type ReadingStatusValue = (typeof READING_STATUSES)[number];

export const LIBRARY_SOURCE_TYPES = [
  "manual",
  "calibre",
  "librarything",
  "openlibrary",
  "google_books",
  "loc",
  "csv",
  "json",
] as const;
export type LibrarySourceType = (typeof LIBRARY_SOURCE_TYPES)[number];

export const IMPORT_EXPORT_STATES = [
  "pending",
  "processing",
  "running",
  "completed",
  "failed",
  "cancelled",
] as const;
export type ImportExportState = (typeof IMPORT_EXPORT_STATES)[number];

export const DEPENDENCY_MODES = ["auto", "external"] as const;
export type DependencyMode = (typeof DEPENDENCY_MODES)[number];

export const DEPENDENCY_HEALTH_STATES = [
  "disabled",
  "idle",
  "pulling",
  "starting",
  "running",
  "failed",
  "healthy",
  "unhealthy",
  "unknown",
] as const;
export type DependencyHealthState = (typeof DEPENDENCY_HEALTH_STATES)[number];

export interface ItemResponse<T> {
  data: T;
}

export interface StatusPayload {
  status: string;
}

export interface HealthPayload {
  status: "ok";
}

export type HealthResponse = ItemResponse<HealthPayload>;

export interface ServerInfoAuth {
  oidc: boolean;
  nativeRedirect: boolean;
  invitations: boolean;
}

export interface ServerInfoPayload {
  name: "lit-ledger";
  version: string;
  apiVersion: number;
  minClientApiVersion: number;
  features: string[];
  auth: ServerInfoAuth;
}

export type ServerInfoResponse = ItemResponse<ServerInfoPayload>;

export interface SubsystemStatus {
  available: boolean;
  reason?: string;
}

export interface DepStatusSummary {
  id: string;
  healthy: boolean;
  mode: DependencyMode;
  reason?: string;
}

export interface SystemStatusPayload {
  healthy: boolean;
  reasons?: string[];
  loans: SubsystemStatus;
  contacts: SubsystemStatus;
  calibre: SubsystemStatus;
  ebookSync: SubsystemStatus;
  deps: DepStatusSummary[];
}

export type SystemStatusResponse = ItemResponse<SystemStatusPayload>;

export type UserStatus = "active" | "disabled" | "deleted";

export interface AuthUserPayload {
  id: number;
  displayName: string;
  email?: string;
  avatarUrl?: string;
  avatarAssetRef?: string;
  status: UserStatus;
  createdAt: string;
  updatedAt: string;
}

export interface AuthSessionPayload {
  id: number;
  userId: number;
  expiresAt: string;
  revokedAt?: string;
  absoluteExpiresAt?: string;
  userAgent?: string;
  ipAddress?: string;
  createdAt: string;
  updatedAt: string;
}

export interface AuthPrincipalPayload {
  user: AuthUserPayload;
  session: AuthSessionPayload;
  instanceAdmin: boolean;
  libraryRoles: Record<string, ActiveLibraryMembershipRole>;
}

export type AuthMeResponse = ItemResponse<AuthPrincipalPayload>;

export interface BootstrapAdminRequest {
  displayName: string;
  email?: string;
}

export interface BootstrapAdminPayload extends AuthPrincipalPayload {
  sessionToken: string;
}

export type BootstrapAdminResponse = ItemResponse<BootstrapAdminPayload>;

export interface RecoverySessionPayload extends AuthPrincipalPayload {
  sessionToken: string;
}

export type RecoverySessionResponse = ItemResponse<RecoverySessionPayload>;

export type LogoutResponse = ItemResponse<StatusPayload>;

export interface AuthStatusPayload {
  bootstrapRequired: boolean;
  oidcEnabled: boolean;
}

export type AuthStatusResponse = ItemResponse<AuthStatusPayload>;

export interface OidcStartPayload {
  authorizationUrl: string;
  nativeHandoffVerifier?: string;
}

export type OidcStartResponse = ItemResponse<OidcStartPayload>;

export interface OidcInvitationStartRequest {
  invitationToken: string;
}

export interface NativeOidcStartRequest {
  redirectUri: string;
}

export interface OidcCallbackRequest {
  code: string;
  state: string;
  nativeHandoffVerifier?: string;
}

export interface OidcCallbackPayload extends AuthPrincipalPayload {
  sessionToken: string;
}

export type OidcCallbackResponse = ItemResponse<OidcCallbackPayload>;

export type InvitationRole = Exclude<LibraryRole, "revoked">;

export interface InvitationPayload {
  id: number;
  targetEmail?: string;
  requireOidc?: boolean;
  label?: string;
  libraryScope?: string;
  role: LibraryRole;
  expiresAt: string;
  redeemedAt?: string;
  redeemedByUserId?: number;
  revokedAt?: string;
  createdByUserId?: number;
  createdAt: string;
  updatedAt: string;
}

export type CreateInvitationRequest = {
  libraryScope?: string;
  role: InvitationRole;
  expiresAt?: string;
} & (
  | { targetEmail: string; label?: string }
  | { targetEmail?: string; label: string }
);

export interface CreateInvitationPayload extends InvitationPayload {
  invitationToken: string;
}

export type CreateInvitationResponse = ItemResponse<CreateInvitationPayload>;

export interface RedeemInvitationRequest {
  invitationToken: string;
  displayName?: string;
  email?: string;
}

export interface RedeemInvitationPayload {
  user: AuthUserPayload;
  session: AuthSessionPayload;
  instanceAdmin: boolean;
  libraryRoles: Record<string, ActiveLibraryMembershipRole>;
  sessionToken: string;
}

export type RedeemInvitationResponse = ItemResponse<RedeemInvitationPayload>;

export interface RefreshSessionPayload {
  user: AuthUserPayload;
  session: AuthSessionPayload;
  instanceAdmin: boolean;
  libraryRoles: Record<string, ActiveLibraryMembershipRole>;
  sessionToken: string;
}

export type RefreshSessionResponse = ItemResponse<RefreshSessionPayload>;

export interface ListMeta {
  total: number;
  limit: number;
  offset: number;
}

export interface ListInvitationsResponse {
  data: InvitationPayload[];
  meta: ListMeta;
}

export interface RevokeInvitationRequest {
  id: number;
}

export type RevokeInvitationResponse = ItemResponse<StatusPayload>;

export type AuditOutcome = "success" | "failure";

export interface AuditEventPayload {
  id: number;
  occurredAt: string;
  eventType: string;
  outcome: AuditOutcome;
  actorUserId?: number;
  actorSessionId?: number;
  targetUserId?: number;
  libraryId?: number;
  targetType: string;
  targetId: string;
  ipAddress?: string;
  userAgent?: string;
  metadata?: Record<string, string>;
}

export interface ListAuditEventsResponse {
  data: AuditEventPayload[];
  meta: ListMeta;
}

export interface LibraryPayload {
  id: number;
  name: string;
  description?: string;
  createdByUserId?: number;
  createdAt: string;
  updatedAt: string;
}

export interface ListLibrariesResponse {
  data: LibraryPayload[];
  meta: ListMeta;
}

export type LibraryResponse = ItemResponse<LibraryPayload>;

/**
 * Wire shape of one book on the catalog list and search surfaces
 * (`GET /api/books`, `GET /api/search`). Mirrors the server's
 * `bookListDTO`, which deliberately omits filesystem paths.
 */
export interface BookPayload {
  id: number;
  title: string;
  subtitle?: string;
  description?: string;
  pageCount?: number;
  language?: string;
  publicationDate?: string;
  summary?: string;
  rating?: number;
  publisherId?: number;
  seriesId?: number;
  seriesPosition?: number;
  source: string;
  mediaType: "unknown" | "digital" | "physical" | "both";
  createdAt: string;
  updatedAt: string;
  hasCover: boolean;
  coverImageUrl?: string;
  coverGeneration: number;
}

export interface ListBooksResponse {
  data: BookPayload[];
  meta: ListMeta;
}

/** Resolved publisher display object on the book detail surface. */
export interface BookPublisherSummary {
  id: number;
  name: string;
}

/** Resolved series display object on the book detail surface. */
export interface BookSeriesSummary {
  id: number;
  name: string;
  sortName?: string;
  position?: number;
}

/** One Calibre-observed file-format copy of a book on the detail surface. */
export interface BookFormatPayload {
  id: number;
  bookId: number;
  format: string;
  relativePath?: string;
  sizeBytes?: number;
  createdAt: string;
}

/** One cross-source edition row on the book detail surface. */
export interface EditionPayload {
  id: number;
  bookId: number;
  format: string;
  isPhysical: boolean;
  isbn?: string;
  pages?: number;
  dimensions?: string;
  weight?: string;
  notes?: string;
  sourceId?: string;
  externalId?: string;
  createdAt?: string;
}

/**
 * Wire shape of one book on the detail surface (`GET /api/books/{id}`).
 * Extends the list payload with the library id, the admin-only operator
 * cover path, and the resolved publisher / series / format / edition
 * surfaces. Mirrors the server's `bookDetailDTO`, which embeds the Book
 * model.
 */
export interface BookDetailPayload extends BookPayload {
  libraryId: number;
  /**
   * Admin-only: the Calibre-relative filesystem path of the local cover
   * file, consumed by the admin edit flow. The server includes this key
   * only when the caller is an instance admin or an admin of the book's
   * library; member-facing payloads omit it entirely.
   */
  coverImagePath?: string;
  publisher?: BookPublisherSummary;
  series?: BookSeriesSummary;
  formats?: BookFormatPayload[];
  editions?: EditionPayload[];
  calibreDownloadFormats?: string[];
}

export interface BookDetailResponse {
  data: BookDetailPayload;
}

export interface ReserveUploadSessionRequest {
  fileName: string;
  sizeBytes: number;
  sha256: string;
}

export interface UploadEPUBMetadata {
  title: string;
  creator?: string;
}

export type UploadEditionReview = { bookId: number } & (
  | { editionId: number; newEdition?: false }
  | { editionId?: never; newEdition: true }
);

export interface LibraryEPUBAsset {
  id: string;
  libraryId: number;
  editionId: number;
  format: "epub";
  sizeBytes: number;
  publishedAt: string;
}

export type LibraryEPUBAssetResponse = ItemResponse<LibraryEPUBAsset>;

export interface CalibreCopyEvidence {
  mappingId: number;
  calibreLibraryId: number;
  calibreBookId: number;
  libraryName: string;
  sourceUuid: string;
  title: string;
  publicationDate: string;
  isbns: string[];
  formats: string[];
  evidenceStatus: "verified" | "missing" | "changed";
  editionEvidence: "single" | "ambiguous" | "distinct" | "sameEdition";
}

export interface CalibreCopySplitEditionEffect {
  editionId: number;
  movedFormats: string[];
  retainedFormats: string[];
}

export interface CalibreCopySplitProposal {
  token: string;
  mappingId: number;
  editions: CalibreCopySplitEditionEffect[];
}

export interface CalibreCopySplitRequest {
  token: string;
}

export interface CalibreCopySplitResponse {
  data: { bookId: number };
}

export interface CalibreCopyRepairResponse {
  data: {
    bookId: number;
    copies: CalibreCopyEvidence[];
    proposal?: CalibreCopySplitProposal;
  };
}

export interface LibraryEPUBAssetsResponse {
  data: LibraryEPUBAsset[];
  meta: ListMeta;
}

export interface UploadSessionPayload {
  id: string;
  libraryId: number;
  fileName: string;
  sizeBytes: number;
  sha256: string;
  status: "uploading" | "uploaded" | "rejected" | "published";
  epubMetadata?: UploadEPUBMetadata;
  validationError?: "invalid_epub" | "content_mismatch";
  scanStatus?: "scanning" | "clean" | "unscanned" | "infected" | "failed";
  editionReview?: UploadEditionReview;
  publishedAt?: string;
  createdAt: string;
  updatedAt: string;
}

export type UploadSessionResponse = ItemResponse<UploadSessionPayload>;

export interface CreateLibraryRequest {
  name: string;
  description?: string;
}

export interface UpdateLibraryRequest extends CreateLibraryRequest {
  libraryId: number;
}

export interface LibraryMembershipPayload {
  libraryId: number;
  userId: number;
  role: LibraryMembershipRole;
  /** Admin who granted the current active role; revocations preserve this value. */
  grantedByUserId?: number;
  revokedAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface LibraryMembershipWithUserPayload extends LibraryMembershipPayload {
  userDisplayName: string;
  userEmail?: string;
  userStatus: UserStatus;
}

export interface ListLibraryMembershipsResponse {
  data: LibraryMembershipWithUserPayload[];
  meta: ListMeta;
}

export interface LibraryMembershipCandidatePayload {
  userId: number;
  userDisplayName: string;
  userEmail?: string;
}

export interface ListLibraryMembershipCandidatesResponse {
  data: LibraryMembershipCandidatePayload[];
  meta: ListMeta;
}

export interface UpsertLibraryMembershipRequest {
  libraryId: number;
  userId: number;
  role: LibraryMembershipRole;
}

export type UpsertLibraryMembershipResponse =
  ItemResponse<LibraryMembershipWithUserPayload>;

export interface CollectionPayload {
  id: number;
  libraryId: number;
  name: string;
  description?: string;
  createdByUserId?: number;
  createdAt: string;
  updatedAt: string;
}

export interface ListCollectionsResponse {
  data: CollectionPayload[];
  meta: ListMeta;
}

export type CollectionResponse = ItemResponse<CollectionPayload>;

export interface CreateCollectionRequest {
  libraryId: number;
  name: string;
  description?: string;
}

export interface UpdateCollectionRequest {
  collectionId: number;
  name: string;
  description?: string;
}

export interface CollectionBookPayload {
  collectionId: number;
  bookId: number;
  addedByUserId?: number;
  createdAt: string;
}

export interface ListCollectionBooksResponse {
  data: CollectionBookPayload[];
  meta: ListMeta;
}

export type CollectionBookResponse = ItemResponse<CollectionBookPayload>;

export interface UpsertCollectionBookRequest {
  collectionId: number;
  bookId: number;
}

export interface NotificationPreferencesPayload {
  emailEnabled: boolean;
  pushEnabled: boolean;
  recommendationsEnabled: boolean;
}

export interface ReadingPreferencesPayload {
  theme: "system" | "light" | "dark";
  defaultBookView: "grid" | "list";
}

export interface UserPreferencesPayload {
  notificationPreferences: NotificationPreferencesPayload;
  readingPreferences: ReadingPreferencesPayload;
  // null means preferences not yet customized; service defaults are in effect.
  createdAt: string | null;
  updatedAt: string | null;
}

export interface ProfilePayload {
  user: AuthUserPayload;
  preferences: UserPreferencesPayload;
}

export type ProfileResponse = ItemResponse<ProfilePayload>;

export interface UpdateProfileRequest {
  displayName?: string;
  notificationPreferences?: NotificationPreferencesPayload;
  readingPreferences?: ReadingPreferencesPayload;
}

export interface UserRatingExport {
  id: number;
  bookId: number;
  rating: number;
  createdAt: string;
  updatedAt: string;
}

export interface UserReviewExport {
  id: number;
  bookId: number;
  reviewText: string;
  containsSpoilers: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface ReadingStatusExport {
  id: number;
  bookId: number;
  status: string;
  startedAt?: string;
  finishedAt?: string;
  updatedAt: string;
}

export interface ReadingStatusPayload {
  id: number;
  bookId: number;
  status: ReadingStatusValue;
  startedAt?: string;
  finishedAt?: string;
  updatedAt: string;
}

export type ReadingStatusResponse = ItemResponse<ReadingStatusPayload>;

export interface SetReadingStatusRequest {
  status: ReadingStatusValue;
}

export interface ReadingProgressPayload {
  id: number;
  bookId: number;
  assetId?: string;
  locator?: string;
  percentage: number;
  device: string;
  deviceId: string;
  updatedAt: string;
}

export type ReadingProgressResponse = ItemResponse<ReadingProgressPayload>;

export interface SetReadingProgressRequest {
  /** Required fraction through the work, from 0 (just opened) to 1 (finished). */
  percentage: number;
  /** The 36-character published asset identifier the position was recorded against. */
  assetId?: string;
  /** The client's private position string inside that asset version. */
  locator?: string;
  /** Reporting client label; defaults to "unknown". */
  device?: string;
  /** Reporting client device identifier; defaults to "unknown". */
  deviceId?: string;
}

export type ContentReportStatus = "open" | "dismissed";

export interface ContentReportPayload {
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

export interface ContentReportViewPayload extends ContentReportPayload {
  /** The reported book's title; null when the report targets a member. */
  bookTitle: string | null;
  /** The reported user's display name; null when the report targets a book. */
  reportedUserName: string | null;
}

export type ContentReportResponse = ItemResponse<ContentReportPayload>;

export interface ContentReportListResponse {
  data: ContentReportViewPayload[];
  meta: ListMeta;
}

export interface CreateBookReportRequest {
  /** The reporter's free-text explanation for the admins (1-2000 characters). */
  reason: string;
}

export interface CreateMemberReportRequest {
  libraryId: number;
  /** The reported user; they must hold an active membership in the library. */
  userId: number;
  /** The reporter's free-text explanation for the admins (1-2000 characters). */
  reason: string;
}

export interface DismissReportRequest {
  /** Optional operator note recorded with the dismissal (at most 2000 characters). */
  note?: string;
}

export interface ProfileExportPayload {
  exportedAt: string;
  profile: ProfilePayload;
  ratings: UserRatingExport[];
  reviews: UserReviewExport[];
  readingStatus: ReadingStatusExport[];
  koReaderPositions?: KOReaderPositionExport[];
  uploadSessions: UploadSessionPayload[];
}

export interface KOReaderPositionExport {
  assetId: string;
  libraryId: number;
  locator: string;
  percentage: number;
  device: string;
  deviceId: string;
  updatedAt: string;
}

export type ProfileExportResponse = ItemResponse<ProfileExportPayload>;

export type DeactivateAccountResponse = ItemResponse<StatusPayload>;

export interface KOReaderPosition {
  document: string;
  progress: string;
  percentage: number;
  device: string;
  device_id: string;
}

export interface IssueOPDSCredentialRequest {
  libraryId: number;
  label: string;
  progressSync?: boolean;
}

export interface OPDSCredential {
  id: string;
  libraryId: number;
  label: string;
  createdAt: string;
  progressSync?: boolean;
}

export interface IssuedOPDSCredential extends OPDSCredential {
  username: string;
  token: string;
  catalogUrl?: string;
}

export interface IssuedOPDSCredentialResponse {
  data: IssuedOPDSCredential;
}

export interface OPDSCredentialsResponse {
  data: OPDSCredential[];
  meta: ListMeta;
}
