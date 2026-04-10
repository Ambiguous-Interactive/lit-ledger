import type {
  ListResponse,
  ItemResponse,
  AppConfig,
  Book,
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
  AwardSummary,
} from "./types";

const BASE_URL = "/api";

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
  const url = `${BASE_URL}${endpoint}`;
  const headers: Record<string, string> = {
    ...(options?.headers as Record<string, string>),
  };
  if (options?.body && !(options.body instanceof FormData)) {
    headers["Content-Type"] = "application/json";
  }
  const response = await fetch(url, {
    ...options,
    headers,
  });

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

  if (response.status === 204) {
    return undefined as T;
  }

  return response.json() as Promise<T>;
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
}): Promise<ListResponse<Book>> {
  return fetchApi<ListResponse<Book>>(`/books${buildQueryString(params)}`);
}

export function getBook(id: number): Promise<ItemResponse<Book>> {
  return fetchApi<ItemResponse<Book>>(`/books/${id}`);
}

export function createBook(
  data: CreateBookRequest,
): Promise<ItemResponse<Book>> {
  return fetchApi<ItemResponse<Book>>("/books", {
    method: "POST",
    body: JSON.stringify(data),
  });
}

export function updateBook(
  id: number,
  data: CreateBookRequest,
): Promise<ItemResponse<Book>> {
  return fetchApi<ItemResponse<Book>>(`/books/${id}`, {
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

export function healthCheck(): Promise<{ status: string }> {
  return fetchApi<{ status: string }>("/health");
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

// Import/Export

export function importCSV(
  file: File,
  mapping: Record<string, string>,
): Promise<ItemResponse<ImportHistory>> {
  const formData = new FormData();
  formData.append("file", file);
  formData.append("mapping", JSON.stringify(mapping));
  return fetchApi<ItemResponse<ImportHistory>>("/import/csv", {
    method: "POST",
    body: formData,
  });
}

export function importLibraryThing(
  file: File,
): Promise<ItemResponse<ImportHistory>> {
  const formData = new FormData();
  formData.append("file", file);
  return fetchApi<ItemResponse<ImportHistory>>("/import/librarything", {
    method: "POST",
    body: formData,
  });
}

export function importJSON(file: File): Promise<ItemResponse<ImportHistory>> {
  const formData = new FormData();
  formData.append("file", file);
  return fetchApi<ItemResponse<ImportHistory>>("/import/json", {
    method: "POST",
    body: formData,
  });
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

export function getRecentRecommendations(params?: {
  limit?: number;
  offset?: number;
}): Promise<ListResponse<Recommendation>> {
  return fetchApi<ListResponse<Recommendation>>(
    `/recommendations${buildQueryString(params)}`,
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

// Mega Library Backup

export function getMegaBackupStatus(): Promise<ItemResponse<MegaBackupStatus>> {
  return fetchApi<ItemResponse<MegaBackupStatus>>("/mega-backup/status");
}

export function getMegaBackupConfig(): Promise<ItemResponse<MegaBackupConfig>> {
  return fetchApi<ItemResponse<MegaBackupConfig>>("/mega-backup/config");
}

export function saveMegaBackupConfig(
  config: MegaBackupConfig,
): Promise<ItemResponse<MegaBackupConfig>> {
  return fetchApi<ItemResponse<MegaBackupConfig>>("/mega-backup/config", {
    method: "PUT",
    body: JSON.stringify(config),
  });
}

export function runMegaBackup(): Promise<ItemResponse<MegaBackupRecord>> {
  return fetchApi<ItemResponse<MegaBackupRecord>>("/mega-backup/run", {
    method: "POST",
  });
}

export function getMegaBackupHistory(params?: {
  limit?: number;
  offset?: number;
}): Promise<ListResponse<MegaBackupRecord>> {
  return fetchApi<ListResponse<MegaBackupRecord>>(
    `/mega-backup/history${buildQueryString(params)}`,
  );
}

export function getMegaBackupHistoryItem(
  id: number,
): Promise<ItemResponse<MegaBackupRecord>> {
  return fetchApi<ItemResponse<MegaBackupRecord>>(`/mega-backup/history/${id}`);
}

export function deleteMegaBackupHistory(id: number): Promise<void> {
  return fetchApi<void>(`/mega-backup/history/${id}`, { method: "DELETE" });
}

export function verifyMegaBackup(
  id: number,
): Promise<ItemResponse<MegaBackupVerifyResult>> {
  return fetchApi<ItemResponse<MegaBackupVerifyResult>>(
    `/mega-backup/verify/${id}`,
    {
      method: "POST",
    },
  );
}

export function restoreMegaBackup(
  req: MegaBackupRestoreRequest,
): Promise<ItemResponse<MegaBackupRestoreResult>> {
  return fetchApi<ItemResponse<MegaBackupRestoreResult>>(
    "/mega-backup/restore",
    {
      method: "POST",
      body: JSON.stringify(req),
    },
  );
}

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
