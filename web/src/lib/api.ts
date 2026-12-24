import type {
  ListResponse,
  ItemResponse,
  AppConfig,
  Book,
  BookDetail,
  Author,
  Contact,
  Loan,
  Category,
  Tag,
  CreateBookRequest,
  CreateAuthorRequest,
  CreateContactRequest,
  CreateLoanRequest,
  CreateCategoryRequest,
  CreateTagRequest,
  BookRelationships,
  SetBookRelationshipsRequest,
  EnrichmentResult,
  MetadataSource,
  BackupRecord,
  CalibreLibrary,
  CalibreSyncLog,
  CreateCalibreLibraryRequest,
  UpdateCalibreLibraryRequest,
  CalibreOverlapRow,
  BookPresenceTimeline,
  BookVersion,
  CalibreSchedule,
  CreateCalibreScheduleRequest,
  UpdateCalibreScheduleRequest,
  ScheduleKind,
  ImportHistory,
  Recommendation,
  LLMStatus,
  LLMEnhancementResult,
  WizardState,
  EbookSyncConfig,
  EbookSyncEvent,
  CreateSyncConfigRequest,
  UpdateSyncConfigRequest,
  MegaBackupRecord,
  MegaBackupConfig,
  MegaBackupVerifyResult,
  MegaBackupRestoreRequest,
  MegaBackupRestoreResult,
  MegaBackupStatus,
  Notification,
  UserRating,
  UserReview,
  ReadingStatus,
  PersonalRecommendation,
  SetRatingRequest,
  SetReviewRequest,
  SetReadingStatusRequest,
  RecommendToContactRequest,
  ReadingStatusCounts,
  PushSubscription,
  EngineResult,
  RecommendationProvider,
  RecommendationResult,
  AwardSummary,
  Source,
  SourceCount,
  MediaType,
  MediaTypeCounts,
  SourceConnectorDescriptor,
  SourceConfig,
  SourceConfigSchedule,
  SourceSyncReport,
  SourceTestResult,
  CreateSourceConfigRequest,
  UpdateSourceConfigRequest,
  DepStatus,
  EnsureResponse,
  SystemStatus,
  EnrichmentJob,
  EnrichmentJobBook,
  EnrichmentFilter,
  ContentReport,
  ContentReportView,
} from "./types";
import {
  type ApiClientOptions,
  applyCalibreCopySplit as applyContractCalibreCopySplit,
  createBookReport as createContractBookReport,
  createMemberReport as createContractMemberReport,
  dismissReport as dismissContractReport,
  getHealth as getContractHealth,
  inspectCalibreCopyRepair as inspectContractCalibreCopyRepair,
  listReports as listContractReports,
  getSystemStatus as getContractSystemStatus,
} from "@lit-ledger/api-client";
import type {
  CalibreCopyRepairResponse,
  CalibreCopySplitResponse,
  LibraryMembershipCandidatePayload,
  LibraryMembershipWithUserPayload,
  LibraryEPUBAssetsResponse,
  LibraryPayload,
  UpsertLibraryMembershipRequest,
} from "@lit-ledger/domain";
import { getAuthSession, refreshAuthTokenOnce } from "./auth-token";
import { hasHeader, headersToPlainObject, setHeader } from "./headers";

import { currentSessionToken, fetchSessionRequest } from "./session-request";

const BASE_URL = "/api";
const RENEWAL_WAIT_MS = 20_000;

function buildQueryString(
  params?: Record<string, string | number | undefined>,
): string {
  if (!params) return "";
  const entries = Object.entries(params).filter(
    (entry): entry is [string, string | number] => entry[1] !== undefined,
  );
  if (entries.length === 0) return "";
  const searchParams = new URLSearchParams(
    entries.map(([key, value]) => [key, String(value)]),
  );
  return `?${searchParams.toString()}`;
}

export async function fetchApi<T>(
  endpoint: string,
  options?: RequestInit,
): Promise<T> {
  const response = await fetchApiResponse(endpoint, options, {
    boundHeaders: isReadRequest(options),
  });
  if (response.status === 204) {
    return undefined as T;
  }
  return response.json() as Promise<T>;
}

function isReadRequest(options?: RequestInit): boolean {
  const method = options?.method?.toUpperCase() ?? "GET";
  return method === "GET" || method === "HEAD";
}

/**
 * Authenticated fetch that hands back the raw `Response`.
 *
 * Same bearer-session interceptor and error contract as {@link fetchApi}, but
 * without the JSON decode, so binary callers can read the body themselves.
 * Media surfaces (`/books/{id}/cover`, `/books/{id}/formats/{fmt}/download`,
 * `/backups/{id}/download`) MUST come through here rather than being handed to
 * the browser as an `<img src>` / `<a href>`: those requests are issued by the
 * browser itself and cannot carry an `Authorization` header, so every one of
 * them 401s. See `authed-media.ts`.
 */
export async function fetchApiResponse(
  endpoint: string,
  options?: RequestInit,
  transportOptions?: { boundHeaders?: boolean },
): Promise<Response> {
  const response = await fetchApiRaw(endpoint, options, transportOptions);

  if (!response.ok) {
    let message = `${response.status} ${response.statusText}`;
    try {
      const body = await response.json();
      if (body?.error?.message) {
        message = `${response.status}: ${body.error.message}`;
      }
    } catch {
      // response body was not JSON, use default message
    }
    throw new Error(message);
  }

  return response;
}

// Let a caller return its original 401 while a shared renewal remains pending.
function waitForAuthRefresh(signal?: AbortSignal): Promise<boolean> {
  return new Promise((resolve, reject) => {
    const cleanup = () => {
      clearTimeout(timer);
      signal?.removeEventListener("abort", cancel);
    };
    const cancel = () => {
      cleanup();
      reject(signal?.reason);
    };
    const timer = setTimeout(() => {
      cleanup();
      resolve(false);
    }, RENEWAL_WAIT_MS);
    signal?.addEventListener("abort", cancel);
    void refreshAuthTokenOnce().then(
      () => {
        cleanup();
        resolve(true);
      },
      (error: unknown) => {
        cleanup();
        reject(error);
      },
    );
  });
}

/** Send a data request with same-login renewal and leave response handling to the caller. */
export async function fetchApiRaw(
  endpoint: string,
  options?: RequestInit,
  transportOptions?: { boundHeaders?: boolean },
): Promise<Response> {
  const url = `${BASE_URL}${endpoint}`;
  const headers = headersToPlainObject(options?.headers);
  if (
    options?.body &&
    !(options.body instanceof FormData) &&
    !hasHeader(headers, "Content-Type")
  ) {
    setHeader(headers, "Content-Type", "application/json");
  }

  const init = { ...options, headers };
  const session = hasHeader(headers, "Authorization") ? null : getAuthSession();
  if (!session) return fetch(url, init);

  const { token, response } = await fetchSessionRequest(
    session,
    url,
    init,
    transportOptions,
  );
  if (response.status !== 401) return response;

  init.signal?.throwIfAborted();
  const current = currentSessionToken(session);
  if (
    current === token &&
    !(await waitForAuthRefresh(init.signal ?? undefined))
  ) {
    return response;
  }
  init.signal?.throwIfAborted();

  const renewed = currentSessionToken(session);
  if (!renewed || renewed === token) return response;
  return (await fetchSessionRequest(session, url, init, transportOptions))
    .response;
}

// Libraries and memberships

export function getLibraries(params?: {
  limit?: number;
  offset?: number;
}): Promise<ListResponse<LibraryPayload>> {
  return fetchApi<ListResponse<LibraryPayload>>(
    `/libraries${buildQueryString(params)}`,
  );
}

export function getLibraryMemberships(params: {
  libraryId: number;
}): Promise<ListResponse<LibraryMembershipWithUserPayload>> {
  return fetchApi<ListResponse<LibraryMembershipWithUserPayload>>(
    `/library-memberships${buildQueryString({ libraryId: params.libraryId })}`,
  );
}

export function getLibraryMembershipCandidates(params: {
  libraryId: number;
  query: string;
  limit?: number;
  offset?: number;
}): Promise<ListResponse<LibraryMembershipCandidatePayload>> {
  return fetchApi<ListResponse<LibraryMembershipCandidatePayload>>(
    `/library-membership-candidates${buildQueryString({
      libraryId: params.libraryId,
      query: params.query,
      limit: params.limit,
      offset: params.offset,
    })}`,
  );
}

export function upsertLibraryMembership(
  data: UpsertLibraryMembershipRequest,
): Promise<ItemResponse<LibraryMembershipWithUserPayload>> {
  return fetchApi<ItemResponse<LibraryMembershipWithUserPayload>>(
    "/library-memberships",
    {
      method: "PUT",
      body: JSON.stringify(data),
    },
  );
}

// Books

export function getBooks(params?: {
  limit?: number;
  offset?: number;
  category?: number;
  tag?: number;
  language?: string;
  sort?: string;
  readingStatus?: string;
  /**
   * Multi-select source filter. Serialized as repeated `?source=` query
   * parameters (one per selection) to match the URL-bar form emitted by
   * `Library.tsx`. The backend accepts both repeated and comma-form, but
   * keeping a single canonical serialization avoids drift between the
   * address bar and the network fetch.
   */
  sources?: string[];
  /**
   * Multi-select media-type filter. Serialized as repeated
   * `?mediaType=` query parameters; backend accepts both repeated and
   * comma-form symmetrically with `?source=`.
   */
  mediaTypes?: MediaType[];
}): Promise<ListResponse<Book>> {
  if (!params) {
    return fetchApi<ListResponse<Book>>(`/books`);
  }
  const { sources, mediaTypes, ...rest } = params;
  const qs = buildQueryString(rest);
  const searchParams = new URLSearchParams();
  if (sources && sources.length > 0) {
    for (const source of sources) {
      searchParams.append("source", source);
    }
  }
  if (mediaTypes && mediaTypes.length > 0) {
    for (const mt of mediaTypes) {
      searchParams.append("mediaType", mt);
    }
  }
  const extraQuery = searchParams.toString();
  const query = [qs.replace(/^\?/, ""), extraQuery].filter(Boolean).join("&");
  return fetchApi<ListResponse<Book>>(`/books${query ? `?${query}` : ""}`);
}

/**
 * Per-media-type book counts. Backend always returns zero-baselined
 * values for all four MediaType values plus a totalBooks grand total.
 * Drives the Dashboard "By media type" stat strip.
 */
export function getMediaTypeCounts(): Promise<MediaTypeCounts> {
  return fetchApi<MediaTypeCounts>("/books/media-type-counts");
}

/**
 * Fetches the registered media-source registry. The response is the
 * canonical ordered list used to drive badges, filters, and stats.
 */
export function getSources(): Promise<ListResponse<Source>> {
  return fetchApi<ListResponse<Source>>("/sources");
}

/**
 * Per-source book counts. Backend always includes every registered
 * source (zero counts included) plus an `other` bucket when rows carry
 * drift ids.
 */
export function getBookSourceCounts(): Promise<
  ListResponse<SourceCount> & { totalBooks: number; sum: number }
> {
  return fetchApi<
    ListResponse<SourceCount> & { totalBooks: number; sum: number }
  >("/books/source-counts");
}

export function getBook(
  id: number,
  signal?: AbortSignal,
): Promise<ItemResponse<BookDetail>> {
  return fetchApi<ItemResponse<BookDetail>>(
    `/books/${id}`,
    signal && { signal },
  );
}

export function getBookEPUBAssets(
  bookId: number,
  signal?: AbortSignal,
): Promise<LibraryEPUBAssetsResponse> {
  return fetchApi(`/book-epub-assets${buildQueryString({ bookId })}`, {
    signal,
  });
}

export function sessionAPIOptions(signal: AbortSignal): ApiClientOptions {
  return {
    fetch: (url, init) => {
      if (typeof url !== "string" || !url.startsWith(`${BASE_URL}/`)) {
        throw new Error("Expected a same-origin API route");
      }
      signal.throwIfAborted();
      return fetchApiRaw(
        url.slice(BASE_URL.length),
        { ...init, signal },
        {
          boundHeaders: isReadRequest(init),
        },
      );
    },
  };
}

export function createBook(
  data: CreateBookRequest,
): Promise<ItemResponse<Book>> {
  return fetchApi<ItemResponse<Book>>("/books", {
    method: "POST",
    body: JSON.stringify(data),
  });
}

/**
 * Updates a book and returns the full BookDetail DTO (publisher, series,
 * formats, editions, hasCover) so React Query mutations populate the
 * cache with the same shape as `getBook`. Until the Fix-3 cover-routing
 * change the backend returned a bare `models.Book`; the cache shape
 * difference caused stale `hasCover` / `formats` after mutations.
 */
export function updateBook(
  id: number,
  data: CreateBookRequest,
): Promise<ItemResponse<BookDetail>> {
  return fetchApi<ItemResponse<BookDetail>>(`/books/${id}`, {
    method: "PUT",
    body: JSON.stringify(data),
  });
}

export function deleteBook(id: number): Promise<void> {
  return fetchApi<void>(`/books/${id}`, { method: "DELETE" });
}

// Book Relationships

export function getBookRelationships(
  bookId: number,
): Promise<BookRelationships> {
  return fetchApi<BookRelationships>(`/books/${bookId}/relationships`);
}

export function setBookRelationships(
  bookId: number,
  data: SetBookRelationshipsRequest,
): Promise<BookRelationships> {
  return fetchApi<BookRelationships>(`/books/${bookId}/relationships`, {
    method: "PUT",
    body: JSON.stringify(data),
  });
}

// Authors

export function getAuthors(params?: {
  limit?: number;
  offset?: number;
}): Promise<ListResponse<Author>> {
  return fetchApi<ListResponse<Author>>(`/authors${buildQueryString(params)}`);
}

export function getAuthor(id: number): Promise<ItemResponse<Author>> {
  return fetchApi<ItemResponse<Author>>(`/authors/${id}`);
}

export function createAuthor(
  data: CreateAuthorRequest,
): Promise<ItemResponse<Author>> {
  return fetchApi<ItemResponse<Author>>("/authors", {
    method: "POST",
    body: JSON.stringify(data),
  });
}

export function updateAuthor(
  id: number,
  data: CreateAuthorRequest,
): Promise<ItemResponse<Author>> {
  return fetchApi<ItemResponse<Author>>(`/authors/${id}`, {
    method: "PUT",
    body: JSON.stringify(data),
  });
}

export function deleteAuthor(id: number): Promise<void> {
  return fetchApi<void>(`/authors/${id}`, { method: "DELETE" });
}

// Contacts

export function getContacts(params?: {
  limit?: number;
  offset?: number;
}): Promise<ListResponse<Contact>> {
  return fetchApi<ListResponse<Contact>>(
    `/contacts${buildQueryString(params)}`,
  );
}

export function getContact(id: number): Promise<ItemResponse<Contact>> {
  return fetchApi<ItemResponse<Contact>>(`/contacts/${id}`);
}

export function createContact(
  data: CreateContactRequest,
): Promise<ItemResponse<Contact>> {
  return fetchApi<ItemResponse<Contact>>("/contacts", {
    method: "POST",
    body: JSON.stringify(data),
  });
}

export function updateContact(
  id: number,
  data: CreateContactRequest,
): Promise<ItemResponse<Contact>> {
  return fetchApi<ItemResponse<Contact>>(`/contacts/${id}`, {
    method: "PUT",
    body: JSON.stringify(data),
  });
}

export function deleteContact(id: number): Promise<void> {
  return fetchApi<void>(`/contacts/${id}`, { method: "DELETE" });
}

export function getContactLoans(id: number): Promise<ListResponse<Loan>> {
  return fetchApi<ListResponse<Loan>>(`/contacts/${id}/loans`);
}

export function getBookLoans(id: number): Promise<ListResponse<Loan>> {
  return fetchApi<ListResponse<Loan>>(`/books/${id}/loans`);
}

// Loans

export function getLoans(params?: {
  limit?: number;
  offset?: number;
}): Promise<ListResponse<Loan>> {
  return fetchApi<ListResponse<Loan>>(`/loans${buildQueryString(params)}`);
}

export function getLoan(id: number): Promise<ItemResponse<Loan>> {
  return fetchApi<ItemResponse<Loan>>(`/loans/${id}`);
}

export function createLoan(
  data: CreateLoanRequest,
): Promise<ItemResponse<Loan>> {
  return fetchApi<ItemResponse<Loan>>("/loans", {
    method: "POST",
    body: JSON.stringify(data),
  });
}

export function returnLoan(id: number): Promise<ItemResponse<Loan>> {
  return fetchApi<ItemResponse<Loan>>(`/loans/${id}/return`, {
    method: "POST",
  });
}

// Categories

export function getCategories(): Promise<ListResponse<Category>> {
  return fetchApi<ListResponse<Category>>("/categories");
}

export function createCategory(
  data: CreateCategoryRequest,
): Promise<ItemResponse<Category>> {
  return fetchApi<ItemResponse<Category>>("/categories", {
    method: "POST",
    body: JSON.stringify(data),
  });
}

export function deleteCategory(id: number): Promise<void> {
  return fetchApi<void>(`/categories/${id}`, { method: "DELETE" });
}

// Tags

export function getTags(): Promise<ListResponse<Tag>> {
  return fetchApi<ListResponse<Tag>>("/tags");
}

export function createTag(data: CreateTagRequest): Promise<ItemResponse<Tag>> {
  return fetchApi<ItemResponse<Tag>>("/tags", {
    method: "POST",
    body: JSON.stringify(data),
  });
}

export function updateTag(
  id: number,
  data: CreateTagRequest,
): Promise<ItemResponse<Tag>> {
  return fetchApi<ItemResponse<Tag>>(`/tags/${id}`, {
    method: "PUT",
    body: JSON.stringify(data),
  });
}

export function deleteTag(id: number): Promise<void> {
  return fetchApi<void>(`/tags/${id}`, { method: "DELETE" });
}

// Search

export function search(
  q: string,
  params?: { limit?: number; offset?: number },
): Promise<ListResponse<Book>> {
  return fetchApi<ListResponse<Book>>(
    `/search${buildQueryString({ q, ...params })}`,
  );
}

// Metadata Enrichment

export function enrichBook(
  bookId: number,
): Promise<ItemResponse<EnrichmentResult>> {
  return fetchApi<ItemResponse<EnrichmentResult>>(`/books/${bookId}/enrich`, {
    method: "POST",
  });
}

export function getBookMetadataSources(
  bookId: number,
): Promise<ListResponse<MetadataSource>> {
  return fetchApi<ListResponse<MetadataSource>>(
    `/books/${bookId}/metadata-sources`,
  );
}

export function searchMetadata(params: {
  isbn?: string;
  title?: string;
  author?: string;
}): Promise<ItemResponse<EnrichmentResult>> {
  return fetchApi<ItemResponse<EnrichmentResult>>(
    `/metadata/search${buildQueryString(params)}`,
  );
}

// Config

export function getConfig(key: string): Promise<ItemResponse<AppConfig>> {
  return fetchApi<ItemResponse<AppConfig>>(
    `/config/${encodeURIComponent(key)}`,
  );
}

export function setConfig(
  key: string,
  value: string,
): Promise<ItemResponse<AppConfig>> {
  return fetchApi<ItemResponse<AppConfig>>(
    `/config/${encodeURIComponent(key)}`,
    {
      method: "PUT",
      body: JSON.stringify({ value }),
    },
  );
}

export function listConfig(): Promise<ListResponse<AppConfig>> {
  return fetchApi<ListResponse<AppConfig>>("/config");
}

export function deleteConfig(key: string): Promise<void> {
  return fetchApi<void>(`/config/${encodeURIComponent(key)}`, {
    method: "DELETE",
  });
}

// ---------------------------------------------------------------------------
// Config reset (Phase 7 + Phase 6 backend)
// ---------------------------------------------------------------------------
//
// `resetConfig` reverts a list of `app_config` keys to the registry default.
// Pass `keys: undefined` (or omit) to reset every Resetable=true setting
// in one shot. `includeSecrets=true` opts in to wiping `KindSecret` keys
// alongside the public ones — preserved by default per the plan
// (Reset-to-Defaults, Phase 7 §2).
//
// The handler returns the post-reset list of `AppConfig` rows so callers
// can hydrate the Settings page without a follow-up `listConfig()`.

export interface ResetConfigRequest {
  keys?: string[];
  includeSecrets?: boolean;
}

export function resetConfig(
  keys?: string[],
  includeSecrets?: boolean,
): Promise<ListResponse<AppConfig>> {
  const body: ResetConfigRequest = {};
  if (keys !== undefined) body.keys = keys;
  if (includeSecrets !== undefined) body.includeSecrets = includeSecrets;
  return fetchApi<ListResponse<AppConfig>>("/config/reset", {
    method: "POST",
    body: JSON.stringify(body),
  });
}

// resetConfigKey posts to the per-key reset endpoint. The credential
// opt-in is carried via the `?includeSecrets=true` query parameter to
// match the backend's `c.QueryParam("includeSecrets")` read in
// `internal/api/config_reset.go`'s `ResetKey`. The wire format is
// query-param ONLY — the body is empty. Locked in by
// `TestConfigResetKey_CredentialWithIncludeSecretsTrueResets` and
// `TestConfigResetKey_CredentialWithoutOptInReturns400` on the Go side
// and the `resetConfigKey` cases in
// `web/src/lib/__tests__/api.test.ts` on the TS side.
export function resetConfigKey(
  key: string,
  includeSecrets?: boolean,
): Promise<ItemResponse<AppConfig>> {
  const path = `/config/${encodeURIComponent(key)}/reset`;
  const url = includeSecrets === true ? `${path}?includeSecrets=true` : path;
  return fetchApi<ItemResponse<AppConfig>>(url, {
    method: "POST",
  });
}

// ---------------------------------------------------------------------------
// Dependency status (Phase 7 + Phase 6 backend)
// ---------------------------------------------------------------------------
//
// `getDependencies` returns one `DepStatus` per registered `deps.Manager`,
// surfacing the configured-vs-effective mode, the live health snapshot,
// and the resolved endpoint URL. The Settings "Dependencies" section and
// the SetupWizard pre-flight both consume this list; see Phase 7 §7-8.

export function getDependencies(): Promise<ListResponse<DepStatus>> {
  return fetchApi<ListResponse<DepStatus>>("/deps");
}

export function getDependency(id: string): Promise<ItemResponse<DepStatus>> {
  return fetchApi<ItemResponse<DepStatus>>(`/deps/${encodeURIComponent(id)}`);
}

/**
 * Internal helper for the deps lifecycle POST endpoints. Both
 * `ensureDep` and `restartDep` share the same envelope contract:
 *
 *   - 200 → `{data: {phase}}`; return the inner `EnsureResponse`.
 *   - 4xx / 5xx → backend wraps the failure as either an `ErrorResponse`
 *     (401, 404, 503) or as `ItemResponse<EnsureResponse>` carrying a
 *     populated `reason` (409 disabled, 502 supervisor failure). The
 *     standard `fetchApi` wrapper only inspects `error.message`, so we
 *     read the body ourselves here and prefer `data.reason` when
 *     present — that's the operator-actionable string the UI surfaces
 *     inline next to the failing button.
 *
 * On non-2xx the helper throws an `Error` whose `message` is the most
 * specific available failure string. Callers wrap this in `useMutation`
 * and surface the message via the mutation's `error` field.
 */
async function postDepLifecycle(
  id: string,
  segment: "ensure" | "restart",
): Promise<EnsureResponse> {
  const response = await fetchApiRaw(
    `/deps/${encodeURIComponent(id)}/${segment}`,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
    },
  );
  let body: unknown = null;
  try {
    body = await response.json();
  } catch {
    // body was empty / not JSON; fall through to a status-line error
  }
  if (!response.ok) {
    let message = `${response.status} ${response.statusText}`;
    if (body && typeof body === "object") {
      const candidate = body as {
        error?: { message?: string };
        data?: { reason?: string };
      };
      if (candidate.data?.reason) {
        message = candidate.data.reason;
      } else if (candidate.error?.message) {
        message = candidate.error.message;
      }
    }
    throw new Error(message);
  }
  if (!body || typeof body !== "object" || !("data" in body)) {
    throw new Error("malformed response: missing data envelope");
  }
  return (body as ItemResponse<EnsureResponse>).data;
}

/**
 * Triggers `POST /api/deps/:id/ensure` — the operator-facing path that
 * bypasses the reconciler's exponential backoff and synchronously runs
 * EnsureRunning on the supervisor. Returns the terminal `EnsureResponse`
 * (`phase: "starting"` on success); throws on non-2xx with the most
 * specific reason string available.
 */
export function ensureDep(id: string): Promise<EnsureResponse> {
  return postDepLifecycle(id, "ensure");
}

/**
 * Triggers `POST /api/deps/:id/restart` — stops the manager (best
 * effort) and re-runs EnsureRunning. Same response shape as
 * `ensureDep`.
 */
export function restartDep(id: string): Promise<EnsureResponse> {
  return postDepLifecycle(id, "restart");
}

export async function getSystemStatus(): Promise<SystemStatus> {
  const response = await getContractSystemStatus();
  return response.data;
}

// Backups

export function createBackup(): Promise<ItemResponse<BackupRecord>> {
  return fetchApi<ItemResponse<BackupRecord>>("/backups", {
    method: "POST",
  });
}

export function getBackups(params?: {
  limit?: number;
  offset?: number;
}): Promise<ListResponse<BackupRecord>> {
  return fetchApi<ListResponse<BackupRecord>>(
    `/backups${buildQueryString(params)}`,
  );
}

export function getBackup(id: number): Promise<ItemResponse<BackupRecord>> {
  return fetchApi<ItemResponse<BackupRecord>>(`/backups/${id}`);
}

export function deleteBackup(id: number): Promise<void> {
  return fetchApi<void>(`/backups/${id}`, { method: "DELETE" });
}

export function verifyBackup(id: number): Promise<ItemResponse<BackupRecord>> {
  return fetchApi<ItemResponse<BackupRecord>>(`/backups/${id}/verify`, {
    method: "POST",
  });
}

export function downloadBackupUrl(id: number): string {
  return `${BASE_URL}/backups/${id}/download`;
}

// Health

export async function healthCheck(): Promise<{ status: "ok" }> {
  const response = await getContractHealth();
  return response.data;
}

// Calibre Integration

export function getCalibreLibraries(): Promise<ListResponse<CalibreLibrary>> {
  return fetchApi<ListResponse<CalibreLibrary>>("/calibre/libraries");
}

export function getCalibreLibrary(
  id: number,
): Promise<ItemResponse<CalibreLibrary>> {
  return fetchApi<ItemResponse<CalibreLibrary>>(`/calibre/libraries/${id}`);
}

export function createCalibreLibrary(
  data: CreateCalibreLibraryRequest,
): Promise<ItemResponse<CalibreLibrary>> {
  return fetchApi<ItemResponse<CalibreLibrary>>("/calibre/libraries", {
    method: "POST",
    body: JSON.stringify(data),
  });
}

export function updateCalibreLibrary(
  id: number,
  data: UpdateCalibreLibraryRequest,
): Promise<ItemResponse<CalibreLibrary>> {
  return fetchApi<ItemResponse<CalibreLibrary>>(`/calibre/libraries/${id}`, {
    method: "PUT",
    body: JSON.stringify(data),
  });
}

export function deleteCalibreLibrary(id: number): Promise<void> {
  return fetchApi<void>(`/calibre/libraries/${id}`, { method: "DELETE" });
}

export function triggerCalibreSync(
  id: number,
): Promise<ItemResponse<CalibreSyncLog>> {
  return fetchApi<ItemResponse<CalibreSyncLog>>(
    `/calibre/libraries/${id}/sync`,
    {
      method: "POST",
    },
  );
}

export function getCalibreSyncHistory(
  id: number,
  params?: {
    limit?: number;
    offset?: number;
  },
): Promise<ListResponse<CalibreSyncLog>> {
  return fetchApi<ListResponse<CalibreSyncLog>>(
    `/calibre/libraries/${id}/sync/history${buildQueryString(params)}`,
  );
}

// Calibre: cross-library overlap + per-book presence/versions (Phase 6).

export async function listCalibreOverlap(): Promise<CalibreOverlapRow[]> {
  const res =
    await fetchApi<ListResponse<CalibreOverlapRow>>("/calibre/overlap");
  return res.data;
}

export function inspectCalibreCopyRepair(
  bookId: number,
  signal: AbortSignal,
  mappingId?: number,
): Promise<CalibreCopyRepairResponse> {
  return inspectContractCalibreCopyRepair(
    { bookId, mappingId },
    sessionAPIOptions(signal),
  );
}

export function applyCalibreCopySplit(
  bookId: number,
  mappingId: number,
  token: string,
  signal: AbortSignal,
): Promise<CalibreCopySplitResponse> {
  return applyContractCalibreCopySplit(
    { token },
    { bookId, mappingId },
    sessionAPIOptions(signal),
  );
}

export async function getCalibreBookPresence(
  bookId: number,
): Promise<BookPresenceTimeline> {
  const res = await fetchApi<ItemResponse<BookPresenceTimeline>>(
    `/calibre/books/${bookId}/presence`,
  );
  return res.data;
}

export async function getCalibreBookVersions(
  bookId: number,
): Promise<BookVersion[]> {
  const res = await fetchApi<ListResponse<BookVersion>>(
    `/calibre/books/${bookId}/versions`,
  );
  return res.data;
}

// Calibre schedules (sync + backup, per library).

export async function listCalibreSchedules(
  libraryId: number,
): Promise<CalibreSchedule[]> {
  const res = await fetchApi<ListResponse<CalibreSchedule>>(
    `/calibre/libraries/${libraryId}/schedules`,
  );
  return res.data;
}

export async function createCalibreSchedule(
  libraryId: number,
  payload: CreateCalibreScheduleRequest,
): Promise<CalibreSchedule> {
  const res = await fetchApi<ItemResponse<CalibreSchedule>>(
    `/calibre/libraries/${libraryId}/schedules`,
    {
      method: "POST",
      body: JSON.stringify(payload),
    },
  );
  return res.data;
}

export async function updateCalibreSchedule(
  libraryId: number,
  kind: ScheduleKind,
  payload: UpdateCalibreScheduleRequest,
): Promise<CalibreSchedule> {
  const res = await fetchApi<ItemResponse<CalibreSchedule>>(
    `/calibre/libraries/${libraryId}/schedules/${kind}`,
    {
      method: "PUT",
      body: JSON.stringify(payload),
    },
  );
  return res.data;
}

export async function deleteCalibreSchedule(
  libraryId: number,
  scheduleId: number,
): Promise<void> {
  await fetchApi<void>(
    `/calibre/libraries/${libraryId}/schedules/${scheduleId}`,
    { method: "DELETE" },
  );
}

// Import/Export

interface ImportOptions {
  libraryId?: number;
}

function importEndpoint(path: string, options?: ImportOptions): string {
  if (options?.libraryId == null) {
    return path;
  }
  return `${path}?libraryId=${encodeURIComponent(String(options.libraryId))}`;
}

export function importCSV(
  file: File,
  mapping: Record<string, string>,
  options?: ImportOptions,
): Promise<ItemResponse<ImportHistory>> {
  const formData = new FormData();
  formData.append("file", file);
  formData.append("mapping", JSON.stringify(mapping));
  return fetchApi<ItemResponse<ImportHistory>>(
    importEndpoint("/import/csv", options),
    {
      method: "POST",
      body: formData,
    },
  );
}

export function importLibraryThing(
  file: File,
  options?: ImportOptions,
): Promise<ItemResponse<ImportHistory>> {
  const formData = new FormData();
  formData.append("file", file);
  return fetchApi<ItemResponse<ImportHistory>>(
    importEndpoint("/import/librarything", options),
    {
      method: "POST",
      body: formData,
    },
  );
}

export function importJSON(
  file: File,
  options?: ImportOptions,
): Promise<ItemResponse<ImportHistory>> {
  const formData = new FormData();
  formData.append("file", file);
  return fetchApi<ItemResponse<ImportHistory>>(
    importEndpoint("/import/json", options),
    {
      method: "POST",
      body: formData,
    },
  );
}

export function getImportHistory(params?: {
  limit?: number;
  offset?: number;
}): Promise<ListResponse<ImportHistory>> {
  return fetchApi<ListResponse<ImportHistory>>(
    `/import/history${buildQueryString(params)}`,
  );
}

export function getImportHistoryItem(
  id: number,
): Promise<ItemResponse<ImportHistory>> {
  return fetchApi<ItemResponse<ImportHistory>>(`/import/history/${id}`);
}

export function deleteImportHistory(id: number): Promise<void> {
  return fetchApi<void>(`/import/history/${id}`, { method: "DELETE" });
}

export function exportJsonUrl(): string {
  return `${BASE_URL}/export/json`;
}

export function exportCsvUrl(): string {
  return `${BASE_URL}/export/csv`;
}

// LLM Recommendations

export function getLLMStatus(): Promise<ItemResponse<LLMStatus>> {
  return fetchApi<ItemResponse<LLMStatus>>("/llm/status");
}

export function getLLMStats(): Promise<
  ItemResponse<{ embeddedBooks: number; model: string }>
> {
  return fetchApi<ItemResponse<{ embeddedBooks: number; model: string }>>(
    "/llm/stats",
  );
}

export function embedAllBooks(): Promise<
  ItemResponse<{ status: string; embedded: number }>
> {
  return fetchApi<ItemResponse<{ status: string; embedded: number }>>(
    "/llm/embed-all",
    {
      method: "POST",
    },
  );
}

export function getRecommendations(
  bookId: number,
  params?: { include_dismissed?: string },
): Promise<ItemResponse<Recommendation[]>> {
  return fetchApi<ItemResponse<Recommendation[]>>(
    `/books/${bookId}/recommendations${buildQueryString(params)}`,
  );
}

export function generateRecommendations(
  bookId: number,
): Promise<ItemResponse<Recommendation[]>> {
  return fetchApi<ItemResponse<Recommendation[]>>(
    `/books/${bookId}/recommendations`,
    { method: "POST" },
  );
}

export function findSimilarBooks(
  bookId: number,
): Promise<ItemResponse<Recommendation[]>> {
  return fetchApi<ItemResponse<Recommendation[]>>(`/books/${bookId}/similar`, {
    method: "POST",
  });
}

export function embedBook(
  bookId: number,
): Promise<ItemResponse<{ status: string }>> {
  return fetchApi<ItemResponse<{ status: string }>>(`/books/${bookId}/embed`, {
    method: "POST",
  });
}

export function enhanceBookLLM(
  bookId: number,
): Promise<ItemResponse<LLMEnhancementResult>> {
  return fetchApi<ItemResponse<LLMEnhancementResult>>(
    `/books/${bookId}/enhance-llm`,
    { method: "POST" },
  );
}

export function dismissRecommendation(id: number): Promise<void> {
  return fetchApi<void>(`/recommendations/${id}/dismiss`, {
    method: "POST",
  });
}

// Multi-source recommendation engine

export function discoverRecommendations(
  bookId: number,
  params?: { source?: string; limit?: number },
): Promise<ItemResponse<EngineResult[]>> {
  return fetchApi<ItemResponse<EngineResult[]>>(
    `/books/${bookId}/discover${buildQueryString(params)}`,
  );
}

export function discoverAwards(params?: {
  limit?: number;
}): Promise<ItemResponse<EngineResult[]>> {
  return fetchApi<ItemResponse<EngineResult[]>>(
    `/discover/awards${buildQueryString(params)}`,
  );
}

export function listAwardLists(): Promise<ItemResponse<AwardSummary[]>> {
  return fetchApi<ItemResponse<AwardSummary[]>>("/discover/awards/lists");
}

// Recent recommendations are persisted per engine; the `engine` param
// filters the history list to a single provider. Passing `all` (or
// omitting the param) returns the cross-engine history.
export function getRecentRecommendations(params?: {
  limit?: number;
  offset?: number;
  engine?: string;
}): Promise<ListResponse<Recommendation>> {
  return fetchApi<ListResponse<Recommendation>>(
    `/recommendations${buildQueryString(params)}`,
  );
}

// Recommendation provider registry. Returns one entry per registered
// engine; the frontend uses the list to render the engine switcher above
// the recommendations grid.
export function getRecommendationProviders(): Promise<
  ListResponse<RecommendationProvider>
> {
  return fetchApi<ListResponse<RecommendationProvider>>(
    "/recommendations/providers",
  );
}

// Live per-book recommendations from a specific engine. Passing engine="all"
// (or omitting the parameter) fans the request out to every provider and
// returns the merged, score-sorted union.
export function getBookRecommendationsByEngine(
  bookId: number,
  engine: string,
  params?: { limit?: number },
): Promise<ListResponse<RecommendationResult>> {
  return fetchApi<ListResponse<RecommendationResult>>(
    `/books/${bookId}/recommendations${buildQueryString({
      engine,
      ...params,
    })}`,
  );
}

// Wizard

export function getWizardState(): Promise<ItemResponse<WizardState>> {
  return fetchApi<ItemResponse<WizardState>>("/wizard");
}

export function updateWizardStep(
  step: string,
  stepData: Record<string, unknown>,
): Promise<ItemResponse<WizardState>> {
  return fetchApi<ItemResponse<WizardState>>(`/wizard/${step}`, {
    method: "PUT",
    body: JSON.stringify({ stepData }),
  });
}

// Ebook Sync

export function getSyncConfigs(): Promise<ListResponse<EbookSyncConfig>> {
  return fetchApi<ListResponse<EbookSyncConfig>>("/sync/configs");
}

export function createSyncConfig(
  data: CreateSyncConfigRequest,
): Promise<ItemResponse<EbookSyncConfig>> {
  return fetchApi<ItemResponse<EbookSyncConfig>>("/sync/configs", {
    method: "POST",
    body: JSON.stringify(data),
  });
}

export function updateSyncConfig(
  id: number,
  data: UpdateSyncConfigRequest,
): Promise<ItemResponse<EbookSyncConfig>> {
  return fetchApi<ItemResponse<EbookSyncConfig>>(`/sync/configs/${id}`, {
    method: "PUT",
    body: JSON.stringify(data),
  });
}

export function deleteSyncConfig(id: number): Promise<void> {
  return fetchApi<void>(`/sync/configs/${id}`, { method: "DELETE" });
}

export function startSyncWatcher(
  id: number,
): Promise<ItemResponse<EbookSyncConfig>> {
  return fetchApi<ItemResponse<EbookSyncConfig>>(`/sync/configs/${id}/start`, {
    method: "POST",
  });
}

export function stopSyncWatcher(
  id: number,
): Promise<ItemResponse<EbookSyncConfig>> {
  return fetchApi<ItemResponse<EbookSyncConfig>>(`/sync/configs/${id}/stop`, {
    method: "POST",
  });
}

export function getSyncEvents(params?: {
  limit?: number;
  offset?: number;
  config_id?: number;
}): Promise<ListResponse<EbookSyncEvent>> {
  return fetchApi<ListResponse<EbookSyncEvent>>(
    `/sync/events${buildQueryString(params)}`,
  );
}

// Calibre Library Backup
//
// The full-library backup feature is Calibre-specific and is served under
// the `/api/backup/calibre/*` prefix. The older `/api/mega-backup/*` prefix
// is still honored by the backend (with a Deprecation: true header) for one
// release; the client ships only the new URLs — do NOT emit dual calls.

export function getCalibreBackupStatus(): Promise<
  ItemResponse<MegaBackupStatus>
> {
  return fetchApi<ItemResponse<MegaBackupStatus>>("/backup/calibre/status");
}

export function getCalibreBackupConfig(): Promise<
  ItemResponse<MegaBackupConfig>
> {
  return fetchApi<ItemResponse<MegaBackupConfig>>("/backup/calibre/config");
}

export function saveCalibreBackupConfig(
  config: MegaBackupConfig,
): Promise<ItemResponse<MegaBackupConfig>> {
  return fetchApi<ItemResponse<MegaBackupConfig>>("/backup/calibre/config", {
    method: "PUT",
    body: JSON.stringify(config),
  });
}

export function runCalibreBackup(): Promise<ItemResponse<MegaBackupRecord>> {
  return fetchApi<ItemResponse<MegaBackupRecord>>("/backup/calibre/run", {
    method: "POST",
  });
}

export function getCalibreBackupHistory(params?: {
  limit?: number;
  offset?: number;
}): Promise<ListResponse<MegaBackupRecord>> {
  return fetchApi<ListResponse<MegaBackupRecord>>(
    `/backup/calibre/history${buildQueryString(params)}`,
  );
}

export function getCalibreBackupHistoryItem(
  id: number,
): Promise<ItemResponse<MegaBackupRecord>> {
  return fetchApi<ItemResponse<MegaBackupRecord>>(
    `/backup/calibre/history/${id}`,
  );
}

export function deleteCalibreBackupHistory(id: number): Promise<void> {
  return fetchApi<void>(`/backup/calibre/history/${id}`, { method: "DELETE" });
}

export function verifyCalibreBackup(
  id: number,
): Promise<ItemResponse<MegaBackupVerifyResult>> {
  return fetchApi<ItemResponse<MegaBackupVerifyResult>>(
    `/backup/calibre/verify/${id}`,
    {
      method: "POST",
    },
  );
}

export function restoreCalibreBackup(
  req: MegaBackupRestoreRequest,
): Promise<ItemResponse<MegaBackupRestoreResult>> {
  return fetchApi<ItemResponse<MegaBackupRestoreResult>>(
    "/backup/calibre/restore",
    {
      method: "POST",
      body: JSON.stringify(req),
    },
  );
}

// Deprecated aliases ------------------------------------------------------
// Kept for one release so in-flight call sites don't break. Remove after
// downstream consumers migrate to the `Calibre*` names above.

/** @deprecated Use getCalibreBackupStatus. */
export const getMegaBackupStatus = getCalibreBackupStatus;
/** @deprecated Use getCalibreBackupConfig. */
export const getMegaBackupConfig = getCalibreBackupConfig;
/** @deprecated Use saveCalibreBackupConfig. */
export const saveMegaBackupConfig = saveCalibreBackupConfig;
/** @deprecated Use runCalibreBackup. */
export const runMegaBackup = runCalibreBackup;
/** @deprecated Use getCalibreBackupHistory. */
export const getMegaBackupHistory = getCalibreBackupHistory;
/** @deprecated Use getCalibreBackupHistoryItem. */
export const getMegaBackupHistoryItem = getCalibreBackupHistoryItem;
/** @deprecated Use deleteCalibreBackupHistory. */
export const deleteMegaBackupHistory = deleteCalibreBackupHistory;
/** @deprecated Use verifyCalibreBackup. */
export const verifyMegaBackup = verifyCalibreBackup;
/** @deprecated Use restoreCalibreBackup. */
export const restoreMegaBackup = restoreCalibreBackup;

// Notifications

export function getNotifications(params?: {
  limit?: number;
  offset?: number;
  unread?: string;
}): Promise<ListResponse<Notification>> {
  return fetchApi<ListResponse<Notification>>(
    `/notifications${buildQueryString(params)}`,
  );
}

export function getNotification(
  id: number,
): Promise<ItemResponse<Notification>> {
  return fetchApi<ItemResponse<Notification>>(`/notifications/${id}`);
}

export async function getUnreadCount(): Promise<{ count: number }> {
  const res = await fetchApi<ItemResponse<{ count: number }>>(
    "/notifications/unread-count",
  );
  return res.data;
}

export function markNotificationRead(id: number): Promise<void> {
  return fetchApi<void>(`/notifications/${id}/read`, { method: "PUT" });
}

export function markAllNotificationsRead(): Promise<void> {
  return fetchApi<void>("/notifications/read-all", { method: "PUT" });
}

export function deleteNotification(id: number): Promise<void> {
  return fetchApi<void>(`/notifications/${id}`, { method: "DELETE" });
}

// User ratings

export async function getRating(bookId: number): Promise<UserRating | null> {
  try {
    const res = await fetchApi<ItemResponse<UserRating>>(
      `/books/${bookId}/rating`,
    );
    return res.data;
  } catch (err: unknown) {
    if (err instanceof Error && err.message.startsWith("404")) {
      return null;
    }
    throw err;
  }
}

export async function setRating(
  bookId: number,
  rating: number,
): Promise<UserRating> {
  const res = await fetchApi<ItemResponse<UserRating>>(
    `/books/${bookId}/rating`,
    {
      method: "PUT",
      body: JSON.stringify({ rating } satisfies SetRatingRequest),
    },
  );
  return res.data;
}

export async function deleteRating(bookId: number): Promise<void> {
  await fetchApi(`/books/${bookId}/rating`, { method: "DELETE" });
}

export async function listRatings(params?: {
  limit?: number;
  offset?: number;
}): Promise<ListResponse<UserRating>> {
  return fetchApi<ListResponse<UserRating>>(
    `/ratings${buildQueryString(params)}`,
  );
}

// User reviews

export async function getReview(bookId: number): Promise<UserReview | null> {
  try {
    const res = await fetchApi<ItemResponse<UserReview>>(
      `/books/${bookId}/review`,
    );
    return res.data;
  } catch (err: unknown) {
    if (err instanceof Error && err.message.startsWith("404")) {
      return null;
    }
    throw err;
  }
}

export async function setReview(
  bookId: number,
  reviewText: string,
  containsSpoilers: boolean,
): Promise<UserReview> {
  const res = await fetchApi<ItemResponse<UserReview>>(
    `/books/${bookId}/review`,
    {
      method: "PUT",
      body: JSON.stringify({
        reviewText,
        containsSpoilers,
      } satisfies SetReviewRequest),
    },
  );
  return res.data;
}

export async function deleteReview(bookId: number): Promise<void> {
  await fetchApi(`/books/${bookId}/review`, { method: "DELETE" });
}

export async function listReviews(params?: {
  limit?: number;
  offset?: number;
}): Promise<ListResponse<UserReview>> {
  return fetchApi<ListResponse<UserReview>>(
    `/reviews${buildQueryString(params)}`,
  );
}

// Reading status

export async function getReadingStatus(
  bookId: number,
): Promise<ReadingStatus | null> {
  try {
    const res = await fetchApi<ItemResponse<ReadingStatus>>(
      `/books/${bookId}/reading-status`,
    );
    return res.data;
  } catch (err: unknown) {
    if (err instanceof Error && err.message.startsWith("404")) {
      return null;
    }
    throw err;
  }
}

export async function setReadingStatus(
  bookId: number,
  status: SetReadingStatusRequest["status"],
): Promise<ReadingStatus> {
  const res = await fetchApi<ItemResponse<ReadingStatus>>(
    `/books/${bookId}/reading-status`,
    {
      method: "PUT",
      body: JSON.stringify({ status } satisfies SetReadingStatusRequest),
    },
  );
  return res.data;
}

export async function deleteReadingStatus(bookId: number): Promise<void> {
  await fetchApi(`/books/${bookId}/reading-status`, { method: "DELETE" });
}

export async function listReadingStatuses(params?: {
  limit?: number;
  offset?: number;
  status?: string;
}): Promise<ListResponse<ReadingStatus>> {
  return fetchApi<ListResponse<ReadingStatus>>(
    `/reading-status${buildQueryString(params)}`,
  );
}

export async function getReadingStatusCounts(): Promise<ReadingStatusCounts> {
  return fetchApi<ReadingStatusCounts>("/reading-status/counts");
}

// Personal recommendations

export async function recommendToContact(
  bookId: number,
  contactId: number,
  note?: string,
): Promise<PersonalRecommendation> {
  const res = await fetchApi<ItemResponse<PersonalRecommendation>>(
    `/books/${bookId}/recommend`,
    {
      method: "POST",
      body: JSON.stringify({
        contactId,
        note,
      } satisfies RecommendToContactRequest),
    },
  );
  return res.data;
}

export async function getPersonalRecommendation(
  id: number,
): Promise<PersonalRecommendation> {
  const res = await fetchApi<ItemResponse<PersonalRecommendation>>(
    `/personal-recommendations/${id}`,
  );
  return res.data;
}

export async function listBookRecommendations(
  bookId: number,
): Promise<PersonalRecommendation[]> {
  const res = await fetchApi<ListResponse<PersonalRecommendation>>(
    `/books/${bookId}/personal-recommendations`,
  );
  return res.data;
}

export async function listContactRecommendations(
  contactId: number,
): Promise<PersonalRecommendation[]> {
  const res = await fetchApi<ListResponse<PersonalRecommendation>>(
    `/contacts/${contactId}/personal-recommendations`,
  );
  return res.data;
}

export async function deletePersonalRecommendation(id: number): Promise<void> {
  await fetchApi(`/personal-recommendations/${id}`, { method: "DELETE" });
}

// ---------------------------------------------------------------------------
// Push Notifications
// ---------------------------------------------------------------------------

export async function getVAPIDPublicKey(): Promise<{ publicKey: string }> {
  const res =
    await fetchApi<ItemResponse<{ publicKey: string }>>("/push/vapid-key");
  return res.data;
}

export function subscribePush(subscription: {
  endpoint: string;
  keyP256dh: string;
  keyAuth: string;
}): Promise<{ id: number }> {
  return fetchApi<ItemResponse<{ id: number }>>("/push/subscribe", {
    method: "POST",
    body: JSON.stringify(subscription),
  }).then((res) => res.data);
}

export function unsubscribePush(endpoint: string): Promise<void> {
  return fetchApi<void>("/push/unsubscribe", {
    method: "POST",
    body: JSON.stringify({ endpoint }),
  });
}

export function getPushSubscriptions(): Promise<
  ListResponse<PushSubscription>
> {
  return fetchApi<ListResponse<PushSubscription>>("/push/subscriptions");
}

export function testPush(): Promise<{ status: string }> {
  return fetchApi<ItemResponse<{ status: string }>>("/push/test", {
    method: "POST",
  }).then((res) => res.data);
}

// ---------------------------------------------------------------------------
// Source Connectors
// ---------------------------------------------------------------------------

export function getSourceConnectors(): Promise<
  ListResponse<SourceConnectorDescriptor>
> {
  return fetchApi<ListResponse<SourceConnectorDescriptor>>(
    "/source-connectors",
  );
}

export function getSourceConfigs(): Promise<ListResponse<SourceConfig>> {
  return fetchApi<ListResponse<SourceConfig>>("/source-configs");
}

export function getSourceConfig(
  id: number,
): Promise<ItemResponse<SourceConfig>> {
  return fetchApi<ItemResponse<SourceConfig>>(`/source-configs/${id}`);
}

export function createSourceConfig(
  req: CreateSourceConfigRequest,
): Promise<ItemResponse<SourceConfig>> {
  return fetchApi<ItemResponse<SourceConfig>>("/source-configs", {
    method: "POST",
    body: JSON.stringify(req),
  });
}

export function updateSourceConfig(
  id: number,
  req: UpdateSourceConfigRequest,
): Promise<ItemResponse<SourceConfig>> {
  return fetchApi<ItemResponse<SourceConfig>>(`/source-configs/${id}`, {
    method: "PUT",
    body: JSON.stringify(req),
  });
}

export function deleteSourceConfig(id: number): Promise<void> {
  return fetchApi<void>(`/source-configs/${id}`, { method: "DELETE" });
}

export function testSourceConfig(
  id: number,
): Promise<ItemResponse<SourceTestResult>> {
  return fetchApi<ItemResponse<SourceTestResult>>(
    `/source-configs/${id}/test`,
    { method: "POST" },
  );
}

export function syncSourceConfig(
  id: number,
): Promise<ItemResponse<SourceSyncReport>> {
  return fetchApi<ItemResponse<SourceSyncReport>>(
    `/source-configs/${id}/sync`,
    { method: "POST" },
  );
}

export function importToSourceConfig(
  id: number,
  file: File,
): Promise<ItemResponse<SourceSyncReport>> {
  const form = new FormData();
  form.append("file", file);
  return fetchApi<ItemResponse<SourceSyncReport>>(
    `/source-configs/${id}/import`,
    { method: "POST", body: form },
  );
}

export function setSourceSchedule(
  id: number,
  cron: string,
): Promise<ItemResponse<SourceConfigSchedule>> {
  return fetchApi<ItemResponse<SourceConfigSchedule>>(
    `/source-configs/${id}/schedule`,
    { method: "PUT", body: JSON.stringify({ cron }) },
  );
}

export function clearSourceSchedule(id: number): Promise<void> {
  return fetchApi<void>(`/source-configs/${id}/schedule`, {
    method: "DELETE",
  });
}

// Bulk metadata enrichment jobs ------------------------------------------

export interface EnrichmentJobDetail {
  job: EnrichmentJob;
  books: ListResponse<EnrichmentJobBook>;
}

export interface EnqueueEnrichmentJobResponse {
  jobId: number;
  /** Echoed back when the caller supplied a per-job override OR when the
   * server resolved a non-default value from the per-process settings. */
  confidenceFloor?: number;
  mergeStrategy?: "blank-wins" | "confident-overwrite";
}

/** Optional per-job overrides for the bulk enrichment apply policy.
 * Both fields are optional — omitting either tells the server to fall
 * back to the per-process settings. */
export interface EnrichmentJobOverrides {
  confidenceFloor?: number;
  mergeStrategy?: "blank-wins" | "confident-overwrite";
}

export interface EnrichmentJobTargetOptions {
  libraryId?: number;
}

export interface EnrichmentJobRequestOptions
  extends EnrichmentJobTargetOptions, EnrichmentJobOverrides {}

export interface PreviewEnrichmentJobResponse {
  count: number;
}

/**
 * Enqueue a bulk enrichment job. Returns 202 Accepted with the new job id
 * on success. The caller MUST handle the 409 Conflict response — the
 * fetchApi wrapper throws an Error whose message starts with "409:" and
 * whose embedded JSON body carries the existing job's id.
 */
export function enqueueEnrichmentJob(
  filter: EnrichmentFilter,
  options: EnrichmentJobRequestOptions = {},
): Promise<ItemResponse<EnqueueEnrichmentJobResponse>> {
  const body: Record<string, unknown> = { filter };
  if (options.libraryId !== undefined) {
    body.libraryId = options.libraryId;
  }
  if (options.confidenceFloor !== undefined) {
    body.confidenceFloor = options.confidenceFloor;
  }
  if (options.mergeStrategy !== undefined) {
    body.mergeStrategy = options.mergeStrategy;
  }
  return fetchApi<ItemResponse<EnqueueEnrichmentJobResponse>>(
    "/enrichment/jobs",
    { method: "POST", body: JSON.stringify(body) },
  );
}

/**
 * Preview the count of books matched by a filter without enqueuing.
 * Callers should debounce filter changes before re-firing so the dialog stays
 * responsive and does not churn through redundant DB reads.
 */
export function previewEnrichmentJob(
  filter: EnrichmentFilter,
  options: EnrichmentJobTargetOptions = {},
): Promise<ItemResponse<PreviewEnrichmentJobResponse>> {
  const body: Record<string, unknown> = { filter };
  if (options.libraryId !== undefined) {
    body.libraryId = options.libraryId;
  }
  return fetchApi<ItemResponse<PreviewEnrichmentJobResponse>>(
    "/enrichment/jobs/preview",
    { method: "POST", body: JSON.stringify(body) },
  );
}

/**
 * Fetch the active (queued or running) job, or null when none exists.
 * Polled every ~2s by the Library page header to gate the "Enrich" button.
 */
export function getActiveEnrichmentJob(): Promise<
  ItemResponse<EnrichmentJob | null>
> {
  return fetchApi<ItemResponse<EnrichmentJob | null>>(
    "/enrichment/jobs/active",
  );
}

/**
 * List recent enrichment jobs in created_at DESC order.
 */
export function listEnrichmentJobs(params?: {
  limit?: number;
  offset?: number;
}): Promise<ListResponse<EnrichmentJob>> {
  return fetchApi<ListResponse<EnrichmentJob>>(
    `/enrichment/jobs${buildQueryString(params)}`,
  );
}

/**
 * Fetch one job by id along with a paginated page of per-book outcomes.
 */
export function getEnrichmentJob(
  id: number,
  params?: { limit?: number; offset?: number },
): Promise<ItemResponse<EnrichmentJobDetail>> {
  return fetchApi<ItemResponse<EnrichmentJobDetail>>(
    `/enrichment/jobs/${id}${buildQueryString(params)}`,
  );
}

/**
 * Cancel an active job. The worker observes the cancellation between
 * books, typically within one book's enrichment time.
 */
export function cancelEnrichmentJob(id: number): Promise<void> {
  return fetchApi<void>(`/enrichment/jobs/${id}/cancel`, {
    method: "POST",
  });
}

// Content reports (member-filed; reviewed by library admins)
//
// These route through the generated contract client so request shapes stay
// pinned to docs/openapi.yaml, while auth, token renewal and the
// `{status}: {message}` error contract come from fetchApiRaw via
// sessionAPIOptions — the same envelope the fetchApi-based wrappers give
// their callers.

/** Lists the library's OPEN reports, newest first, one page at a time. */
export function listReports(
  params: { libraryId: number; limit?: number; offset?: number },
  signal: AbortSignal,
): Promise<ListResponse<ContentReportView>> {
  return listContractReports(
    {
      libraryId: params.libraryId,
      limit: params.limit,
      offset: params.offset,
    },
    sessionAPIOptions(signal),
  );
}

/** Files a member report against one book on behalf of the caller. */
export function createBookReport(
  bookId: number,
  data: { reason: string },
  signal: AbortSignal,
): Promise<ItemResponse<ContentReport>> {
  return createContractBookReport(
    bookId,
    { reason: data.reason },
    sessionAPIOptions(signal),
  );
}

/** Files a member report against one library member on behalf of the caller. */
export function createMemberReport(
  data: { libraryId: number; userId: number; reason: string },
  signal: AbortSignal,
): Promise<ItemResponse<ContentReport>> {
  return createContractMemberReport(data, sessionAPIOptions(signal));
}

/** Dismisses one open report, recording the optional operator note. */
export function dismissReport(
  id: number,
  data: { note?: string },
  signal: AbortSignal,
): Promise<ItemResponse<ContentReport>> {
  return dismissContractReport(
    id,
    { note: data.note },
    sessionAPIOptions(signal),
  );
}
