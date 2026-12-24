import { http, HttpResponse } from "msw/http";

// Shared helpers ------------------------------------------------------------

function emptyList() {
  return { data: [], meta: { total: 0, limit: 20, offset: 0 } };
}

function item<T>(data: T) {
  return { data };
}

function notFound() {
  return HttpResponse.json(
    { error: { code: 404, message: "not found" } },
    { status: 404 },
  );
}

function ok() {
  return new HttpResponse(null, { status: 204 });
}

// Default handlers ----------------------------------------------------------
//
// These are **sensible defaults** that every test gets. Individual tests
// should override specific endpoints with `server.use(http.get(...))` — do
// NOT add page-specific test data here or tests will become coupled.
//
// The base URL is `/api` because `fetchApi` in `src/lib/api.ts` prefixes all
// requests with that.

// Auth fixtures -------------------------------------------------------------
//
// A canonical principal + session shared across the auth handlers. The
// `expiresAt` is set far in the future so proactive-refresh timers never fire
// during a normal page-under-test render. Tests that exercise refresh / expiry
// override these with `server.use(...)`.

const TEST_PRINCIPAL = {
  user: {
    id: 1,
    displayName: "Test User",
    email: "test@example.test",
    status: "active",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
  },
  session: {
    id: 10,
    userId: 1,
    expiresAt: "2099-01-01T00:00:00Z",
    absoluteExpiresAt: "2099-06-01T00:00:00Z",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
  },
  instanceAdmin: true,
  libraryRoles: {},
} as const;

/** Stable principal fixture for tests that need to assert on auth state. */
export const testPrincipal = TEST_PRINCIPAL;

export const handlers = [
  // Auth --------------------------------------------------------------------
  // Default: the app is set up (no bootstrap) and SSO is available. The
  // session token defaults to authenticated so any test that seeds a stored
  // token resolves to `authenticated` via GET /api/auth/me. Tests that need
  // the unauthenticated / bootstrap / error paths override with server.use().
  http.get("/api/auth/status", () =>
    HttpResponse.json(item({ bootstrapRequired: false, oidcEnabled: true })),
  ),
  http.get("/api/auth/me", () => HttpResponse.json(item(TEST_PRINCIPAL))),
  http.post("/api/auth/bootstrap", () =>
    HttpResponse.json(
      item({ ...TEST_PRINCIPAL, sessionToken: "bootstrap-token" }),
    ),
  ),
  http.post("/api/auth/invitations/redeem", () =>
    HttpResponse.json(
      item({ ...TEST_PRINCIPAL, sessionToken: "redeemed-token" }),
    ),
  ),
  http.post("/api/auth/invitations", async ({ request }) => {
    const body = (await request.json()) as {
      targetEmail?: string;
      label?: string;
      libraryScope?: string;
      role?: string;
    };
    return HttpResponse.json(
      item({
        id: 1,
        targetEmail: body.targetEmail,
        label: body.label,
        libraryScope: body.libraryScope,
        role: body.role ?? "reader",
        invitationToken: "test-invitation-token",
        expiresAt: "2099-01-01T00:00:00Z",
        createdAt: "2026-01-01T00:00:00Z",
        updatedAt: "2026-01-01T00:00:00Z",
      }),
      { status: 201 },
    );
  }),
  http.get("/api/auth/oidc/start", () =>
    HttpResponse.json(
      item({ authorizationUrl: "https://idp.example.test/authorize" }),
    ),
  ),
  http.post("/api/auth/oidc/callback", () =>
    HttpResponse.json(item({ ...TEST_PRINCIPAL, sessionToken: "oidc-token" })),
  ),
  http.post("/api/auth/session/refresh", () =>
    HttpResponse.json(
      item({ ...TEST_PRINCIPAL, sessionToken: "refreshed-token" }),
    ),
  ),
  http.post("/api/auth/logout", () =>
    HttpResponse.json(item({ status: "ok" })),
  ),

  // Libraries and memberships ----------------------------------------------
  http.get("/api/libraries", () => HttpResponse.json(emptyList())),
  http.get("/api/library-memberships", () => HttpResponse.json(emptyList())),
  http.get("/api/reports", () => HttpResponse.json(emptyList())),
  http.get("/api/library-membership-candidates", () =>
    HttpResponse.json(emptyList()),
  ),
  http.put("/api/library-memberships", async ({ request }) => {
    const body = (await request.json()) as {
      libraryId?: number;
      userId?: number;
      role?: string;
    };
    return HttpResponse.json(
      item({
        libraryId: body.libraryId ?? 1,
        userId: body.userId ?? 1,
        role: body.role ?? "reader",
        userDisplayName: `User ${body.userId ?? 1}`,
        userStatus: "active",
        createdAt: "2026-01-01T00:00:00Z",
        updatedAt: "2026-01-01T00:00:00Z",
      }),
    );
  }),

  // Config ------------------------------------------------------------------
  http.get("/api/config/:key", ({ params }) => {
    const key = params.key as string;
    // Wizard must report completed so WizardGuard doesn't redirect every
    // render away from the page under test.
    if (key === "wizard_completed") {
      return HttpResponse.json(item({ key, value: "true" }));
    }
    // Stage-2 onboarding gate: default to seeded so the dashboard renders
    // for every page-under-test by default. Tests that explicitly cover
    // the empty-library / seed-wizard branch override this with
    // `server.use(...)` in their setup.
    if (key === "library_seeded") {
      return HttpResponse.json(item({ key, value: "true" }));
    }
    // Calibre integration is opt-in: default to disabled so tests that
    // don't explicitly enable it see the "collapsed" UI state.
    if (key === "calibre_enabled") {
      return HttpResponse.json(item({ key, value: "false" }));
    }
    // DATA_DIR override is empty by default — tests may override.
    if (key === "data_directory_override") {
      return HttpResponse.json(item({ key, value: "" }));
    }
    // Active DATA_DIR — return a sensible default so UI doesn't look broken.
    if (key === "data_directory") {
      return HttpResponse.json(item({ key, value: "/data" }));
    }
    return HttpResponse.json(item({ key, value: "" }));
  }),

  http.put("/api/config/:key", async ({ params, request }) => {
    const key = params.key as string;
    const body = (await request.json()) as { value: string };
    return HttpResponse.json(item({ key, value: body.value }));
  }),

  http.delete("/api/config/:key", () => ok()),
  http.get("/api/config", () => HttpResponse.json(emptyList())),

  // Wizard ------------------------------------------------------------------
  http.get("/api/wizard", () =>
    HttpResponse.json(
      item({ currentStep: "welcome", completed: false, stepData: {} }),
    ),
  ),
  http.put("/api/wizard/:step", () =>
    HttpResponse.json(
      item({ currentStep: "welcome", completed: false, stepData: {} }),
    ),
  ),

  // Enrichment jobs ---------------------------------------------------------
  // Library polls this endpoint every ~2s to gate the bulk-enrich controls.
  // Default to "no active job" so generic page-mount tests remain stable.
  http.get("/api/enrichment/jobs/active", () => HttpResponse.json(item(null))),

  // Sources registry --------------------------------------------------------
  // Default: mirror the canonical registry shape so `useSources()` has
  // something to render without each test having to stub it. Tests that
  // need a specific registry subset can `server.use(...)` to override.
  http.get("/api/sources", () =>
    HttpResponse.json({
      data: [
        {
          id: "calibre",
          displayName: "Calibre",
          icon: "book-open",
          routeSlug: "calibre",
          surfaced: true,
        },
        {
          id: "librarything",
          displayName: "LibraryThing",
          icon: "library",
          routeSlug: "librarything",
          surfaced: true,
        },
        {
          id: "csv",
          displayName: "CSV Import",
          icon: "file-text",
          routeSlug: "csv",
          surfaced: false,
        },
        {
          id: "json",
          displayName: "JSON Import",
          icon: "file-json",
          routeSlug: "json",
          surfaced: false,
        },
        {
          id: "manual",
          displayName: "Manual",
          icon: "pencil",
          routeSlug: "manual",
          surfaced: true,
        },
        {
          id: "ebook_sync",
          displayName: "Ebook Sync",
          icon: "refresh-cw",
          routeSlug: "ebook-sync",
          surfaced: true,
        },
      ],
      meta: { total: 6, limit: 6, offset: 0 },
    }),
  ),

  // Books -------------------------------------------------------------------
  http.get("/api/books", () => HttpResponse.json(emptyList())),
  http.get("/api/books/source-counts", () =>
    HttpResponse.json({
      data: [
        { source: "calibre", count: 0 },
        { source: "librarything", count: 0 },
        { source: "csv", count: 0 },
        { source: "json", count: 0 },
        { source: "manual", count: 0 },
        { source: "ebook_sync", count: 0 },
      ],
      meta: { total: 6, limit: 6, offset: 0 },
      totalBooks: 0,
      sum: 0,
    }),
  ),
  http.get("/api/books/media-type-counts", () =>
    HttpResponse.json({
      digital: 0,
      physical: 0,
      both: 0,
      unknown: 0,
      totalBooks: 0,
    }),
  ),
  http.post("/api/books", () =>
    HttpResponse.json(
      item({
        id: 1,
        title: "New Book",
        createdAt: "2024-01-01T00:00:00Z",
        updatedAt: "2024-01-01T00:00:00Z",
      }),
    ),
  ),
  http.get("/api/books/:id", ({ params }) =>
    HttpResponse.json(
      item({
        id: Number(params.id),
        title: "Sample Book",
        createdAt: "2024-01-01T00:00:00Z",
        updatedAt: "2024-01-01T00:00:00Z",
      }),
    ),
  ),
  http.put("/api/books/:id", ({ params }) =>
    HttpResponse.json(
      item({
        id: Number(params.id),
        title: "Sample Book",
        createdAt: "2024-01-01T00:00:00Z",
        updatedAt: "2024-01-01T00:00:00Z",
      }),
    ),
  ),
  http.delete("/api/books/:id", () => ok()),
  // Authenticated media. Both are fetched (not browser-issued) so they can
  // carry the bearer token; the component turns the bytes into a blob URL.
  http.get("/api/books/:id/cover", () =>
    HttpResponse.arrayBuffer(new Uint8Array([0xff, 0xd8, 0xff, 0xe0]).buffer, {
      headers: { "Content-Type": "image/jpeg" },
    }),
  ),
  http.get("/api/books/:id/formats/:format/download", ({ params }) =>
    HttpResponse.arrayBuffer(new TextEncoder().encode("book-bytes").buffer, {
      headers: {
        "Content-Type": "application/octet-stream",
        "Content-Disposition": `attachment; filename="book.${String(params.format)}"`,
      },
    }),
  ),
  http.get("/api/books/:id/relationships", () =>
    HttpResponse.json({ authors: [], categoryIds: [], tagIds: [] }),
  ),
  http.put("/api/books/:id/relationships", () =>
    HttpResponse.json({ authors: [], categoryIds: [], tagIds: [] }),
  ),
  http.get("/api/books/:id/loans", () => HttpResponse.json(emptyList())),
  http.get("/api/book-epub-assets", () => HttpResponse.json(emptyList())),
  http.get("/api/calibre/copy-repair", ({ request }) =>
    HttpResponse.json(
      item({
        bookId: Number(new URL(request.url).searchParams.get("bookId")),
        copies: [],
      }),
    ),
  ),
  http.get("/api/books/:id/metadata-sources", () =>
    HttpResponse.json(emptyList()),
  ),

  // Book: ratings / reviews / reading status -------------------------------
  http.get("/api/books/:id/rating", () => notFound()),
  http.put("/api/books/:id/rating", async ({ params, request }) => {
    const body = (await request.json()) as { rating: number };
    return HttpResponse.json(
      item({
        id: 1,
        bookId: Number(params.id),
        rating: body.rating,
        createdAt: "2024-01-01T00:00:00Z",
        updatedAt: "2024-01-01T00:00:00Z",
      }),
    );
  }),
  http.delete("/api/books/:id/rating", () => ok()),

  http.get("/api/books/:id/review", () => notFound()),
  http.put("/api/books/:id/review", async ({ params, request }) => {
    const body = (await request.json()) as {
      reviewText: string;
      containsSpoilers: boolean;
    };
    return HttpResponse.json(
      item({
        id: 1,
        bookId: Number(params.id),
        reviewText: body.reviewText,
        containsSpoilers: body.containsSpoilers,
        createdAt: "2024-01-01T00:00:00Z",
        updatedAt: "2024-01-01T00:00:00Z",
      }),
    );
  }),
  http.delete("/api/books/:id/review", () => ok()),

  http.get("/api/books/:id/reading-status", () => notFound()),
  http.put("/api/books/:id/reading-status", async ({ params, request }) => {
    const body = (await request.json()) as { status: string };
    return HttpResponse.json(
      item({
        id: 1,
        bookId: Number(params.id),
        status: body.status,
        updatedAt: "2024-01-01T00:00:00Z",
      }),
    );
  }),
  http.delete("/api/books/:id/reading-status", () => ok()),

  // Book: recommendations / similar / enrich / LLM enhance -----------------
  http.get("/api/books/:id/recommendations", () => HttpResponse.json(item([]))),
  http.post("/api/books/:id/recommendations", () =>
    HttpResponse.json(item([])),
  ),
  http.post("/api/books/:id/similar", () => HttpResponse.json(item([]))),
  http.post("/api/books/:id/embed", () =>
    HttpResponse.json(item({ status: "ok" })),
  ),
  http.post("/api/books/:id/enhance-llm", () => HttpResponse.json(item({}))),
  http.post("/api/books/:id/enrich", () =>
    HttpResponse.json(item({ merged: {}, sources: [] })),
  ),
  http.get("/api/books/:id/personal-recommendations", () =>
    HttpResponse.json(emptyList()),
  ),
  http.post("/api/books/:id/recommend", () =>
    HttpResponse.json(
      item({
        id: 1,
        bookId: 1,
        contactId: 1,
        createdAt: "2024-01-01T00:00:00Z",
      }),
    ),
  ),

  // Ratings / reviews / reading-status list endpoints ----------------------
  http.get("/api/ratings", () => HttpResponse.json(emptyList())),
  http.get("/api/reviews", () => HttpResponse.json(emptyList())),
  http.get("/api/reading-status", () => HttpResponse.json(emptyList())),
  http.get("/api/reading-status/counts", () => HttpResponse.json({})),

  // Personal recommendations -----------------------------------------------
  http.get("/api/personal-recommendations/:id", () =>
    HttpResponse.json(
      item({
        id: 1,
        bookId: 1,
        contactId: 1,
        createdAt: "2024-01-01T00:00:00Z",
      }),
    ),
  ),
  http.delete("/api/personal-recommendations/:id", () => ok()),

  // Authors ----------------------------------------------------------------
  http.get("/api/authors", () => HttpResponse.json(emptyList())),
  http.post("/api/authors", () =>
    HttpResponse.json(item({ id: 1, name: "New Author" })),
  ),
  http.get("/api/authors/:id", ({ params }) =>
    HttpResponse.json(item({ id: Number(params.id), name: "Sample Author" })),
  ),
  http.put("/api/authors/:id", ({ params }) =>
    HttpResponse.json(item({ id: Number(params.id), name: "Sample Author" })),
  ),
  http.delete("/api/authors/:id", () => ok()),

  // Contacts ---------------------------------------------------------------
  http.get("/api/contacts", () => HttpResponse.json(emptyList())),
  http.post("/api/contacts", () =>
    HttpResponse.json(
      item({
        id: 1,
        name: "New Contact",
        createdAt: "2024-01-01T00:00:00Z",
      }),
    ),
  ),
  http.get("/api/contacts/:id", ({ params }) =>
    HttpResponse.json(
      item({
        id: Number(params.id),
        name: "Sample Contact",
        createdAt: "2024-01-01T00:00:00Z",
      }),
    ),
  ),
  http.put("/api/contacts/:id", ({ params }) =>
    HttpResponse.json(
      item({
        id: Number(params.id),
        name: "Sample Contact",
        createdAt: "2024-01-01T00:00:00Z",
      }),
    ),
  ),
  http.delete("/api/contacts/:id", () => ok()),
  http.get("/api/contacts/:id/loans", () => HttpResponse.json(emptyList())),
  http.get("/api/contacts/:id/personal-recommendations", () =>
    HttpResponse.json(emptyList()),
  ),

  // Loans ------------------------------------------------------------------
  http.get("/api/loans", () => HttpResponse.json(emptyList())),
  http.post("/api/loans", () =>
    HttpResponse.json(
      item({
        id: 1,
        bookInstanceId: 1,
        contactId: 1,
        type: "loan",
        dateOut: "2024-01-01T00:00:00Z",
        createdAt: "2024-01-01T00:00:00Z",
      }),
    ),
  ),
  http.get("/api/loans/:id", ({ params }) =>
    HttpResponse.json(
      item({
        id: Number(params.id),
        bookInstanceId: 1,
        contactId: 1,
        type: "loan",
        dateOut: "2024-01-01T00:00:00Z",
        createdAt: "2024-01-01T00:00:00Z",
      }),
    ),
  ),
  http.post("/api/loans/:id/return", ({ params }) =>
    HttpResponse.json(
      item({
        id: Number(params.id),
        bookInstanceId: 1,
        contactId: 1,
        type: "loan",
        dateOut: "2024-01-01T00:00:00Z",
        actualReturnDate: "2024-01-02T00:00:00Z",
        createdAt: "2024-01-01T00:00:00Z",
      }),
    ),
  ),

  // Categories -------------------------------------------------------------
  http.get("/api/categories", () => HttpResponse.json(emptyList())),
  http.post("/api/categories", () =>
    HttpResponse.json(item({ id: 1, name: "New Category", slug: "new-cat" })),
  ),
  http.delete("/api/categories/:id", () => ok()),

  // Tags -------------------------------------------------------------------
  http.get("/api/tags", () => HttpResponse.json(emptyList())),
  http.post("/api/tags", () =>
    HttpResponse.json(item({ id: 1, name: "New Tag" })),
  ),
  http.put("/api/tags/:id", ({ params }) =>
    HttpResponse.json(item({ id: Number(params.id), name: "Sample Tag" })),
  ),
  http.delete("/api/tags/:id", () => ok()),

  // Search -----------------------------------------------------------------
  http.get("/api/search", () => HttpResponse.json(emptyList())),

  // Calibre ----------------------------------------------------------------
  http.get("/api/calibre/libraries", () => HttpResponse.json(emptyList())),
  http.post("/api/calibre/libraries", async ({ request }) => {
    const body = (await request.json()) as {
      name?: string;
      libraryPath?: string;
    };
    return HttpResponse.json(
      item({
        id: 1,
        name: body.name ?? "Library",
        libraryPath: body.libraryPath ?? "/calibre",
        isActive: true,
        lastSyncAt: null,
      }),
      { status: 201 },
    );
  }),
  http.post("/api/calibre/libraries/:id/sync", () =>
    HttpResponse.json(item({ accepted: true }), { status: 202 }),
  ),
  http.get("/api/calibre/libraries/:id/sync/history", () =>
    HttpResponse.json(emptyList()),
  ),
  http.get("/api/calibre/libraries/:id/schedules", () =>
    HttpResponse.json(emptyList()),
  ),
  http.post("/api/calibre/libraries/:id/schedules", () =>
    HttpResponse.json(
      item({
        id: 1,
        libraryId: 1,
        kind: "sync",
        intervalSeconds: 3600,
        enabled: true,
        createdAt: "2024-01-01T00:00:00Z",
        updatedAt: "2024-01-01T00:00:00Z",
      }),
      { status: 201 },
    ),
  ),
  http.put("/api/calibre/libraries/:id/schedules/:kind", () =>
    HttpResponse.json(
      item({
        id: 1,
        libraryId: 1,
        kind: "sync",
        intervalSeconds: 3600,
        enabled: true,
        createdAt: "2024-01-01T00:00:00Z",
        updatedAt: "2024-01-01T00:00:00Z",
      }),
    ),
  ),
  http.delete("/api/calibre/libraries/:id/schedules/:scheduleId", () => ok()),
  http.get("/api/calibre/overlap", () => HttpResponse.json(emptyList())),
  http.get("/api/calibre/books/:bookId/presence", ({ params }) =>
    HttpResponse.json(
      item({
        bookId: Number(params.bookId),
        observations: [],
        tombstones: [],
      }),
    ),
  ),
  http.get("/api/calibre/books/:bookId/versions", () =>
    HttpResponse.json(emptyList()),
  ),

  // Import/export ----------------------------------------------------------
  http.get("/api/import/history", () => HttpResponse.json(emptyList())),
  http.get("/api/import/history/:id", ({ params }) =>
    HttpResponse.json(
      item({
        id: Number(params.id),
        source: "csv",
        importedAt: "2024-01-01T00:00:00Z",
        status: "completed",
      }),
    ),
  ),
  http.delete("/api/import/history/:id", () => ok()),

  // LLM / recommendations --------------------------------------------------
  http.get("/api/llm/status", () =>
    HttpResponse.json(
      item({
        available: false,
        url: "",
        activeModel: "",
        embedModel: "",
      }),
    ),
  ),
  http.get("/api/llm/stats", () =>
    HttpResponse.json(item({ embeddedBooks: 0, model: "" })),
  ),
  http.get("/api/recommendations", () => HttpResponse.json(emptyList())),
  http.get("/api/recommendations/providers", () =>
    HttpResponse.json({
      data: [
        {
          id: "llm",
          displayName: "AI (LLM)",
          available: true,
          capabilities: ["similar_to_book"],
        },
      ],
      meta: { total: 1, limit: 1, offset: 0 },
    }),
  ),
  http.get("/api/discover/awards/lists", () => HttpResponse.json(item([]))),
  http.get("/api/discover/awards", () => HttpResponse.json(item([]))),

  // Ebook sync -------------------------------------------------------------
  http.get("/api/sync/configs", () => HttpResponse.json(emptyList())),
  http.get("/api/sync/events", () => HttpResponse.json(emptyList())),

  // Calibre library backup (+ legacy mega-backup alias) --------------------
  // The UI now calls `/api/backup/calibre/*`; the backend aliases both
  // prefixes for one release, so tests register handlers on both so that
  // existing tests overriding the mega-backup URL keep working.
  ...(() => {
    const statusBody = item({
      config: {
        enabled: false,
        sourcePath: "",
        destinationPath: "",
        frequency: "manual",
        time: "",
        dayOfWeek: "",
        verifyAfterBackup: false,
        verifyFileHashes: false,
        hashSamplePercentage: 0,
        retentionCount: 0,
        retentionDays: 0,
        compression: false,
        notifyOnSuccess: false,
        notifyOnFailure: false,
        maxBandwidthMbps: 0,
      },
    });
    const configBody = item({
      enabled: false,
      sourcePath: "",
      destinationPath: "",
      frequency: "manual",
      time: "",
      dayOfWeek: "",
      verifyAfterBackup: false,
      verifyFileHashes: false,
      hashSamplePercentage: 0,
      retentionCount: 0,
      retentionDays: 0,
      compression: false,
      notifyOnSuccess: false,
      notifyOnFailure: false,
      maxBandwidthMbps: 0,
    });
    return [
      http.get("/api/backup/calibre/status", () =>
        HttpResponse.json(statusBody),
      ),
      http.get("/api/backup/calibre/config", () =>
        HttpResponse.json(configBody),
      ),
      http.get("/api/backup/calibre/history", () =>
        HttpResponse.json(emptyList()),
      ),
    ];
  })(),

  // Dependency/system status -----------------------------------------------
  // Settings and SetupWizard both query these endpoints on mount. Returning
  // stable defaults here prevents noisy unhandled-request retries in tests
  // that don't care about dependency state and only assert surrounding UI.
  ...(() => {
    const deps = [
      {
        id: "calibre",
        enabledKey: "dep.calibre.enabled",
        modeKey: "dep.calibre.mode",
        mode: "auto",
        health: {
          reportedMode: "auto",
          effectiveMode: "auto",
          healthy: true,
        },
        endpoint: {
          url: "https://lit-ledger-calibre:8181",
          ready: true,
        },
      },
      {
        id: "ollama",
        enabledKey: "dep.ollama.enabled",
        modeKey: "dep.ollama.mode",
        mode: "auto",
        health: {
          reportedMode: "auto",
          effectiveMode: "auto",
          healthy: true,
        },
        endpoint: {
          url: "http://lit-ledger-ollama:11434",
          ready: true,
        },
      },
    ] as const;

    return [
      http.get("/api/deps", () =>
        HttpResponse.json({
          data: deps,
          meta: { total: deps.length, limit: deps.length, offset: 0 },
        }),
      ),
      http.get("/api/deps/:id", ({ params }) => {
        const id = String(params.id ?? "");
        const dep = deps.find((item) => item.id === id);
        if (!dep) {
          return notFound();
        }
        return HttpResponse.json(item(dep));
      }),
      http.get("/api/system/status", () =>
        HttpResponse.json(
          item({
            healthy: true,
            reasons: [],
            loans: { available: true },
            contacts: { available: true },
            calibre: { available: true },
            ebookSync: { available: true },
            deps: deps.map((dep) => ({
              id: dep.id,
              healthy: dep.health.healthy,
              mode: dep.mode,
            })),
          }),
        ),
      ),
    ];
  })(),

  // Backups ----------------------------------------------------------------
  http.get("/api/backups", () => HttpResponse.json(emptyList())),

  // Notifications ----------------------------------------------------------
  http.get("/api/notifications", () => HttpResponse.json(emptyList())),
  http.get("/api/notifications/unread-count", () =>
    HttpResponse.json(item({ count: 0 })),
  ),
  // SSE stream endpoint — the real defense is the EventSource stub in
  // `setup.ts`, but handle the URL too so an unstubbed path doesn't 500.
  http.get(
    "/api/notifications/stream",
    () => new HttpResponse(null, { status: 204 }),
  ),

  // Push -------------------------------------------------------------------
  http.get("/api/push/vapid-key", () =>
    HttpResponse.json(item({ publicKey: "" })),
  ),
  http.get("/api/push/subscriptions", () => HttpResponse.json(emptyList())),

  // Source connectors ------------------------------------------------------
  http.get("/api/source-connectors", () => HttpResponse.json(emptyList())),
  http.get("/api/source-configs", () => HttpResponse.json(emptyList())),
  http.get("/api/source-configs/:id", () => notFound()),
  http.post("/api/source-configs", async ({ request }) => {
    const body = (await request.json()) as Record<string, unknown>;
    return HttpResponse.json(
      item({
        id: 1,
        sourceId: body.sourceId,
        label: body.label,
        settings: body.settings ?? {},
        enabled: body.enabled !== false,
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      }),
      { status: 201 },
    );
  }),
  http.put("/api/source-configs/:id", () => HttpResponse.json(item({}))),
  http.delete("/api/source-configs/:id", () => ok()),
  http.post("/api/source-configs/:id/test", () =>
    HttpResponse.json(item({ ok: true })),
  ),
  http.post("/api/source-configs/:id/sync", () =>
    HttpResponse.json(
      item({
        added: 0,
        updated: 0,
        removed: 0,
        skipped: 0,
        duration: "0s",
      }),
    ),
  ),
  http.post("/api/source-configs/:id/import", () =>
    HttpResponse.json(
      item({
        added: 0,
        updated: 0,
        removed: 0,
        skipped: 0,
        duration: "0s",
      }),
    ),
  ),
  http.put("/api/source-configs/:id/schedule", () =>
    HttpResponse.json(item({ configId: 1, cron: "0 * * * *" })),
  ),
  http.delete("/api/source-configs/:id/schedule", () => ok()),

  // Health -----------------------------------------------------------------
  http.get("/api/health", () => HttpResponse.json(item({ status: "ok" }))),

  // Filesystem browser -----------------------------------------------------
  http.get("/api/fs/roots", () =>
    HttpResponse.json({
      data: [
        { path: "/home/user", label: "$HOME" },
        { path: "/data", label: "$DATA_DIR" },
      ],
    }),
  ),
  http.get("/api/fs/browse", ({ request }) => {
    const url = new URL(request.url);
    const path = url.searchParams.get("path") ?? "/";
    return HttpResponse.json(
      item({
        path,
        parent: "",
        entries: [],
      }),
    );
  }),
  http.get("/api/fs/stat", ({ request }) => {
    const url = new URL(request.url);
    const path = url.searchParams.get("path") ?? "/";
    return HttpResponse.json(
      item({
        name: path.split("/").filter(Boolean).pop() ?? "/",
        path,
        isDir: true,
        isSymlink: false,
        size: 0,
        modTime: "2024-01-01T00:00:00Z",
        readable: true,
        writable: true,
      }),
    );
  }),
  http.post("/api/fs/mkdir", async ({ request }) => {
    const body = (await request.json()) as { path: string; name: string };
    const full = body.path.endsWith("/")
      ? `${body.path}${body.name}`
      : `${body.path}/${body.name}`;
    return HttpResponse.json(
      item({
        name: body.name,
        path: full,
        isDir: true,
        isSymlink: false,
        size: 0,
        modTime: "2024-01-01T00:00:00Z",
        readable: true,
        writable: true,
      }),
    );
  }),
];
