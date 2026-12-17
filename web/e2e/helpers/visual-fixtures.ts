import type { Page, Route } from "@playwright/test";
import { builtInThemes } from "@/lib/themes";
import type { ThemeDefinition } from "@/lib/types";
import { seedAuthenticatedSession } from "./auth";

export const visualThemes = builtInThemes.map((theme) => ({
  name: theme.name,
  definition: theme,
  expected: {
    background: theme.colors.background,
    foreground: theme.colors.foreground,
    primary: theme.colors.primary,
    fontSans:
      theme.appearance?.fontSans ??
      '"Plus Jakarta Sans", ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, "Noto Sans", sans-serif',
  },
}));

const BOOK_ID = 42;
export const VISUAL_LATENCY_ROUTE =
  "/api/libraries/household-collection/very-long-route-name-for-mobile-wrapping/contracts";

interface VisualApiStubs {
  unexpectedApiRequests: string[];
}

function listResponse<T>(data: T[], total = data.length) {
  return {
    data,
    meta: { total, limit: Math.max(total, data.length), offset: 0 },
  };
}

function itemResponse<T>(data: T) {
  return { data };
}

function book(id: number, title: string) {
  return {
    id,
    libraryId: 1,
    title,
    subtitle: "Visual route contract fixture",
    source: "manual",
    mediaType: "digital",
    language: "en",
    pageCount: 240,
    description: "A deterministic book used by the visual e2e contract.",
    createdAt: "2026-04-27T00:00:00Z",
    updatedAt: "2026-04-28T00:00:00Z",
  };
}

function routeJSON(route: Route, body: unknown, status = 200): Promise<void> {
  return route.fulfill({
    status,
    contentType: "application/json",
    body: JSON.stringify(body),
  });
}

function configValue(key: string, theme: ThemeDefinition): string {
  if (key === "wizard_completed" || key === "library_seeded") {
    return "true";
  }
  if (key === "theme") {
    return JSON.stringify(theme);
  }
  if (key === "data_directory") {
    return "/var/lib/lit-ledger";
  }
  if (key === "calibre_enabled") {
    return "false";
  }
  return "";
}

export async function stubVisualRouteApi(
  page: Page,
  theme: ThemeDefinition,
  access?: Parameters<typeof seedAuthenticatedSession>[1],
): Promise<VisualApiStubs> {
  const unexpectedApiRequests: string[] = [];

  await page.route("**/api/**", async (route: Route) => {
    const request = route.request();
    const url = new URL(request.url());
    unexpectedApiRequests.push(
      `${request.method()} ${url.pathname}${url.search}`,
    );
    await routeJSON(
      route,
      {
        error: "Unexpected API request in visual route contract",
        request: `${request.method()} ${url.pathname}${url.search}`,
      },
      500,
    );
  });

  await page.route("**/api/auth/status", async (route: Route) => {
    await routeJSON(
      route,
      itemResponse({ bootstrapRequired: false, oidcEnabled: true }),
    );
  });

  await page.route("**/api/config", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([
        { key: "wizard_completed", value: "true" },
        { key: "library_seeded", value: "true" },
        { key: "theme", value: JSON.stringify(theme) },
        { key: "data_directory", value: "/var/lib/lit-ledger" },
        { key: "calibre_enabled", value: "false" },
      ]),
    );
  });

  await page.route("**/api/config/**", async (route: Route) => {
    const url = new URL(route.request().url());
    const key = decodeURIComponent(url.pathname.split("/").pop() ?? "");
    await routeJSON(
      route,
      itemResponse({ key, value: configValue(key, theme) }),
    );
  });

  await page.route("**/api/sources", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([
        {
          id: "manual",
          displayName: "Manual",
          icon: "pencil",
          routeSlug: "manual",
          surfaced: true,
        },
        {
          id: "calibre",
          displayName: "Calibre",
          icon: "book-open",
          routeSlug: "calibre",
          surfaced: true,
        },
      ]),
    );
  });

  await page.route("**/api/books/source-counts", async (route: Route) => {
    await routeJSON(route, {
      data: [
        { source: "manual", count: 3 },
        { source: "calibre", count: 1 },
      ],
      meta: { total: 2, limit: 2, offset: 0 },
      totalBooks: 4,
      sum: 4,
    });
  });

  await page.route("**/api/books/media-type-counts", async (route: Route) => {
    await routeJSON(route, {
      digital: 3,
      physical: 1,
      both: 0,
      unknown: 0,
      totalBooks: 4,
    });
  });

  await page.route("**/api/books/42/relationships", async (route: Route) => {
    await routeJSON(route, {
      authors: [{ authorId: 7, role: "author" }],
      categoryIds: [4],
      tagIds: [9],
    });
  });

  await page.route("**/api/books/42/metadata-sources", async (route: Route) => {
    await routeJSON(route, listResponse([]));
  });

  await page.route("**/api/books/42/loans", async (route: Route) => {
    await routeJSON(route, listResponse([]));
  });

  await page.route(
    "**/api/book-epub-assets?bookId=42",
    async (route: Route) => {
      await routeJSON(
        route,
        listResponse([
          {
            id: "b9f8ac83-ade4-4138-a641-dfe84b89ea9c",
            libraryId: 1,
            editionId: 1,
            format: "epub",
            sizeBytes: 2048000,
            publishedAt: "2026-04-28T00:00:00Z",
          },
        ]),
      );
    },
  );

  await page.route("**/api/books/42", async (route: Route) => {
    await routeJSON(
      route,
      itemResponse({
        ...book(BOOK_ID, "Visual Contract Book"),
        formats: [
          {
            id: 1,
            bookId: BOOK_ID,
            format: "epub",
            fileSize: 2048000,
            relativePath: "Visual Contract Book.epub",
          },
        ],
        editions: [
          {
            id: 1,
            bookId: BOOK_ID,
            sourceId: "manual",
            format: "epub",
            isPhysical: false,
            externalId: "visual-contract-edition",
            createdAt: "2026-04-28T00:00:00Z",
          },
        ],
      }),
    );
  });

  await page.route("**/api/books*", async (route: Route) => {
    if (route.request().method() !== "GET") {
      await route.fulfill({ status: 204 });
      return;
    }
    const url = new URL(route.request().url());
    if (
      url.pathname.endsWith("/books/source-counts") ||
      url.pathname.endsWith("/books/media-type-counts") ||
      url.pathname === "/api/books/42" ||
      url.pathname.startsWith("/api/books/42/")
    ) {
      await route.fallback();
      return;
    }
    await routeJSON(
      route,
      listResponse(
        [
          book(BOOK_ID, "Visual Contract Book"),
          book(43, "Layout Stability Handbook"),
          book(44, "Responsive Catalog Patterns"),
        ],
        12,
      ),
    );
  });

  await page.route("**/api/search*", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([book(BOOK_ID, "Visual Contract Book")], 1),
    );
  });

  await page.route("**/api/authors*", async (route: Route) => {
    await routeJSON(
      route,
      listResponse(
        [{ id: 7, name: "Ada Reader", createdAt: "2026-01-01T00:00:00Z" }],
        1,
      ),
    );
  });

  await page.route("**/api/categories*", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([
        {
          id: 4,
          name: "Reference",
          slug: "reference",
          createdAt: "2026-01-01T00:00:00Z",
          updatedAt: "2026-01-01T00:00:00Z",
        },
      ]),
    );
  });

  await page.route("**/api/tags*", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([
        {
          id: 9,
          name: "Design",
          color: "#966800",
          createdAt: "2026-01-01T00:00:00Z",
          updatedAt: "2026-01-01T00:00:00Z",
        },
      ]),
    );
  });

  await page.route("**/api/loans*", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([
        {
          id: 1,
          contactId: 1,
          bookId: BOOK_ID,
          bookInstanceId: 1,
          type: "loan",
          dateOut: "2026-04-29T00:00:00Z",
          expectedReturnDate: "2026-05-29T00:00:00Z",
          notes: "",
          createdAt: "2026-04-29T00:00:00Z",
          updatedAt: "2026-04-29T00:00:00Z",
        },
      ]),
    );
  });

  await page.route("**/api/contacts*", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([
        {
          id: 1,
          name: "Sam Borrower",
          email: "sam@example.test",
          createdAt: "2026-01-01T00:00:00Z",
          updatedAt: "2026-01-01T00:00:00Z",
        },
      ]),
    );
  });

  await page.route("**/api/reading-status/counts", async (route: Route) => {
    await routeJSON(route, {
      wantToRead: 2,
      reading: 1,
      read: 4,
      abandoned: 0,
    });
  });

  await page.route("**/api/enrichment/jobs/active", async (route: Route) => {
    await routeJSON(route, { data: null });
  });

  await page.route("**/api/libraries*", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([
        {
          id: 1,
          name: "House Library",
          description: "Shared household books",
          createdAt: "2026-01-01T00:00:00Z",
          updatedAt: "2026-01-01T00:00:00Z",
        },
      ]),
    );
  });

  await page.route("**/api/library-memberships*", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([
        {
          libraryId: 1,
          userId: 1,
          role: "library_admin",
          grantedByUserId: 1,
          createdAt: "2026-01-01T00:00:00Z",
          updatedAt: "2026-01-01T00:00:00Z",
          userDisplayName: "E2E User",
          userEmail: "e2e@example.test",
          userStatus: "active",
        },
      ]),
    );
  });

  await page.route("**/api/activity", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([
        {
          type: "enrichment_job",
          id: "17",
          title: "Metadata enrichment",
          status: "running",
          progress: 0.42,
          startedAt: "2026-04-29T00:00:00Z",
          detail: { diagnostic: "42 of 100 books processed" },
        },
      ]),
    );
  });

  await page.route("**/api/notifications", async (route: Route) => {
    await routeJSON(route, listResponse([]));
  });

  await page.route(
    "**/api/notifications/unread-count",
    async (route: Route) => {
      await routeJSON(route, itemResponse({ count: 0 }));
    },
  );

  await page.route("**/api/notifications/stream", async (route: Route) => {
    await route.fulfill({ status: 204 });
  });

  await page.route("**/api/otel/metrics*", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([
        {
          name: "http.server.requests",
          timestamp: "2026-04-29T00:00:00Z",
          value: 1,
          attributes: { "http.route": "/api/books" },
        },
        {
          name: "http.server.requests",
          timestamp: "2026-04-29T00:01:00Z",
          value: 4,
          attributes: { "http.route": "/api/books" },
        },
      ]),
    );
  });

  await page.route("**/api/otel/spans*", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([
        {
          traceId: "trace-visual-1",
          spanId: "span-visual-1",
          name: "http.server.request",
          startTime: "2026-04-29T00:00:00Z",
          endTime: "2026-04-29T00:00:00.135Z",
          durationMs: 135,
          statusCode: "OK",
          attributes: { "http.route": VISUAL_LATENCY_ROUTE },
        },
        {
          traceId: "trace-visual-2",
          spanId: "span-visual-2",
          name: "http.server.request",
          startTime: "2026-04-29T00:01:00Z",
          endTime: "2026-04-29T00:01:00.245Z",
          durationMs: 245,
          statusCode: "OK",
          attributes: { "http.route": VISUAL_LATENCY_ROUTE },
        },
      ]),
    );
  });

  await page.route("**/api/otel/logs*", async (route: Route) => {
    await routeJSON(route, listResponse([]));
  });

  await page.route("**/api/otel/events*", async (route: Route) => {
    await routeJSON(route, listResponse([]));
  });

  await page.route("**/api/system/status", async (route: Route) => {
    await routeJSON(
      route,
      itemResponse({
        healthy: true,
        loans: { available: true },
        contacts: { available: true },
        calibre: { available: true },
        ebookSync: { available: true },
        deps: [{ id: "calibre", healthy: true, mode: "auto" }],
      }),
    );
  });

  await page.route("**/api/deps", async (route: Route) => {
    await routeJSON(
      route,
      listResponse([
        {
          id: "calibre",
          enabledKey: "dep.calibre.enabled",
          modeKey: "dep.calibre.mode",
          mode: "auto",
          health: {
            phase: "running",
            healthy: true,
            checkedAt: "2026-04-29T00:00:00Z",
          },
          endpoint: { url: "http://calibre:8080" },
        },
      ]),
    );
  });

  await page.route("**/api/backups*", async (route: Route) => {
    await routeJSON(route, listResponse([]));
  });

  await page.route("**/api/calibre/**", async (route: Route) => {
    await routeJSON(route, listResponse([]));
  });

  // The mega-backup surface is shape-sensitive: Settings reads
  // `status.config.<field>` and iterates history, so a generic
  // `{enabled:false}` stub throws during render and blanks the whole route.
  // Each endpoint gets its real envelope. Registered after the catch-all
  // because later Playwright routes take precedence.
  const megaBackupConfig = {
    enabled: false,
    sourcePath: "/var/lib/calibre",
    destinationPath: "/var/lib/lit-ledger/backups",
    frequency: "manual",
    time: "02:00",
    dayOfWeek: "sunday",
    verifyAfterBackup: true,
    verifyFileHashes: false,
    hashSamplePercentage: 10,
    retentionCount: 5,
    retentionDays: 30,
    compression: true,
    notifyOnSuccess: false,
    notifyOnFailure: true,
    maxBandwidthMbps: 0,
  };

  await page.route("**/api/backup/calibre/**", async (route: Route) => {
    await routeJSON(route, itemResponse(megaBackupConfig));
  });

  await page.route("**/api/backup/calibre/status", async (route: Route) => {
    await routeJSON(route, itemResponse({ config: megaBackupConfig }));
  });

  await page.route("**/api/backup/calibre/history*", async (route: Route) => {
    await routeJSON(route, listResponse([]));
  });

  await page.route("**/api/fs/roots", async (route: Route) => {
    await routeJSON(route, { data: [{ path: "/", label: "Filesystem" }] });
  });

  // Settings' path inputs stat their configured directories on mount.
  await page.route("**/api/fs/stat*", async (route: Route) => {
    const statPath =
      new URL(route.request().url()).searchParams.get("path") ?? "/";
    await routeJSON(
      route,
      itemResponse({
        name: statPath.split("/").filter(Boolean).pop() ?? "/",
        path: statPath,
        isDir: true,
        isSymlink: false,
        size: 0,
        modTime: "2026-04-29T00:00:00Z",
        readable: true,
        writable: true,
      }),
    );
  });

  await seedAuthenticatedSession(page, access);

  return { unexpectedApiRequests };
}
