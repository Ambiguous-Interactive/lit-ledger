import { afterEach, beforeEach, describe, it, expect, vi } from "vitest";
import { QueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import { http, HttpResponse } from "msw/http";
import {
  act,
  renderWithProviders,
  screen,
  TEST_SESSION_TOKEN,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import { testPrincipal } from "@/test/msw-handlers";
import { refreshAuthTokenOnce, subscribe } from "@/lib/auth-token";
import { useAuth } from "@/lib/auth-context";
import { SESSION_STORAGE_KEY, writeStoredSession } from "@/lib/session-storage";
import {
  captureCoverRequests,
  type CapturedCoverRequests,
} from "@/test/cover-requests";
import BookDetail from "@/pages/BookDetail";
import realtimeManager, { type RealtimeEvent } from "@/lib/realtime";

interface MockEventSource {
  url: string;
  onopen: ((this: EventSource, ev: Event) => unknown) | null;
  onmessage: ((this: EventSource, ev: MessageEvent) => unknown) | null;
  onerror: ((this: EventSource, ev: Event) => unknown) | null;
  listeners: Map<string, Set<(ev: Event) => void>>;
  readyState: number;
  close: () => void;
  addEventListener: (type: string, handler: (ev: Event) => void) => void;
  removeEventListener: (type: string, handler: (ev: Event) => void) => void;
  dispatchEvent: () => boolean;
  fireMessage: (type: string, data: unknown) => void;
}

const defaultEventSource = globalThis.EventSource;
const mockEventSources: MockEventSource[] = [];

function makeMockEventSource(url: string | URL): MockEventSource {
  const listeners = new Map<string, Set<(ev: Event) => void>>();
  const es: MockEventSource = {
    url: url.toString(),
    onopen: null,
    onmessage: null,
    onerror: null,
    listeners,
    readyState: 0,
    close() {
      this.readyState = 2;
    },
    addEventListener(type, handler) {
      let set = listeners.get(type);
      if (!set) {
        set = new Set();
        listeners.set(type, set);
      }
      set.add(handler);
    },
    removeEventListener(type, handler) {
      listeners.get(type)?.delete(handler);
    },
    dispatchEvent() {
      return true;
    },
    fireMessage(type, data) {
      const payload = typeof data === "string" ? data : JSON.stringify(data);
      const ev = new MessageEvent(type, { data: payload });
      if (type === "message") {
        this.onmessage?.call(this as unknown as EventSource, ev);
        return;
      }
      for (const handler of listeners.get(type) ?? []) {
        handler(ev);
      }
    },
  };
  return es;
}

class MockEventSourceCtor {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  constructor(url: string | URL, init?: EventSourceInit) {
    void init;
    const es = makeMockEventSource(url);
    mockEventSources.push(es);
    return es as unknown as MockEventSourceCtor;
  }
}

function latestEventSource(): MockEventSource {
  const es = mockEventSources[mockEventSources.length - 1];
  if (!es) throw new Error("no mock EventSource was constructed");
  return es;
}

function realtimeEvent(overrides: Partial<RealtimeEvent>): RealtimeEvent {
  return {
    v: 1,
    topic: "loans",
    action: "updated",
    ts: "2026-05-24T00:00:00Z",
    seq: 1,
    ...overrides,
  };
}

let covers: CapturedCoverRequests;

beforeEach(() => {
  mockEventSources.length = 0;
  realtimeManager.__resetForTests();
  vi.stubGlobal("EventSource", MockEventSourceCtor);
  covers = captureCoverRequests();
});

afterEach(() => {
  realtimeManager.__resetForTests();
  vi.stubGlobal("EventSource", defaultEventSource);
});

function bookResponse(overrides: Record<string, unknown>) {
  return {
    data: {
      id: 1,
      title: "Sample Book",
      source: "calibre",
      createdAt: "2024-01-01T00:00:00Z",
      updatedAt: "2024-01-01T00:00:00Z",
      ...overrides,
    },
  };
}

const localEPUBEditions = [
  { id: 21, bookId: 1, sourceId: "", isPhysical: false, format: "epub" },
  { id: 22, bookId: 1, sourceId: "manual", isPhysical: false, format: "epub" },
  {
    id: 23,
    bookId: 1,
    sourceId: "librarything",
    isPhysical: true,
    format: "paperback",
  },
];

const uploadedEPUB = {
  id: "b9f8ac83-ade4-4138-a641-dfe84b89ea9c",
  editionId: 22,
  libraryId: 2,
  format: "epub",
  publishedAt: "2026-11-24T15:05:00Z",
  sizeBytes: 2048,
};

function attachmentsResponse(data: (typeof uploadedEPUB)[]) {
  return HttpResponse.json({
    data,
    meta: { total: data.length, limit: data.length, offset: 0 },
  });
}

function deferredResponse() {
  let resolve!: (response: Response) => void;
  const promise = new Promise<Response>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

describe("BookDetail", () => {
  it.each([
    { roles: { "2": "contributor" }, available: true },
    { roles: { "2": "library_admin" }, available: true },
    { roles: { "2": "reader", "3": "contributor" }, available: false },
  ])(
    "offers EPUB staging only with a write grant for the book's library ($roles)",
    async ({ roles, available }) => {
      server.use(
        http.get("/api/auth/me", () =>
          HttpResponse.json({
            data: {
              ...testPrincipal,
              instanceAdmin: false,
              libraryRoles: roles,
            },
          }),
        ),
        http.get("/api/books/:id", () =>
          HttpResponse.json(bookResponse({ libraryId: 2 })),
        ),
      );
      function ValidatedBookDetail() {
        return useAuth().principal ? <BookDetail /> : null;
      }
      renderWithProviders(<ValidatedBookDetail />, {
        initialEntries: ["/books/1"],
        routePath: "/books/:id",
      });
      await screen.findByRole("heading", { name: "Sample Book" });
      const upload = screen.queryByRole("button", { name: "Upload EPUB" });
      if (available) expect(upload).toBeInTheDocument();
      else expect(upload).not.toBeInTheDocument();
    },
  );

  it("renders without crashing at /books/:id", () => {
    const { container } = renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    expect(container.firstChild).toBeTruthy();
  });

  it("shows loading affordance before data resolves", () => {
    // Before the query resolves BookDetail renders a skeleton wrapper.
    const { container } = renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    // There must be some DOM — the page must not throw synchronously.
    expect(container.querySelectorAll("*").length).toBeGreaterThan(0);
  });

  it("loads a fully-qualified remote cover directly", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ coverImageUrl: "https://example.com/cover.jpg" }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const img = await screen.findByAltText("Sample Book");
    // The endpoint would only 302 to this host, and the authenticated fetch
    // has to read the redirected cross-origin body (CORS cover CDNs do not
    // send). The URL is validated to the server's own rule before use.
    expect(img.getAttribute("src")).toBe("https://example.com/cover.jpg");
    expect(img).toHaveAttribute("referrerPolicy", "no-referrer");
    expect(covers.urls).toHaveLength(0);
  });

  it("refuses a non-absolute cover url and falls back to the endpoint", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ coverImageUrl: "//evil.example/cover.jpg" }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const img = await screen.findByAltText("Sample Book");
    // The request carries a `?v=<bust>` cache-bust segment (Fix 2) — the bust
    // derivation itself is covered in BookCover.test.tsx.
    expect(await covers.nth(0)).toMatch(/^\/api\/books\/1\/cover\?v=[^&]+$/);
    expect(img.getAttribute("src")).toMatch(/^blob:/);
    expect(covers.urls.join(" ")).not.toContain("evil.example");
  });

  it("renders the cover via /api/books/:id/cover when only coverImagePath is set", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ coverImagePath: "Author/Book/cover.jpg" }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const img = await screen.findByAltText("Sample Book");
    expect(await covers.nth(0)).toMatch(/^\/api\/books\/1\/cover\?v=[^&]+$/);
    expect(img.getAttribute("src")).toMatch(/^blob:/);
  });

  it("shows the placeholder when neither cover source is set", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse({}))),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await waitFor(() => {
      expect(screen.getByTestId("cover-placeholder")).toBeInTheDocument();
    });
  });

  it("falls back to placeholder on cover image load error", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ coverImageUrl: "https://example.com/missing.jpg" }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const img = (await screen.findByAltText("Sample Book")) as HTMLImageElement;
    // Simulate the browser's error event on the <img>.
    img.dispatchEvent(new Event("error"));
    await waitFor(() => {
      expect(screen.getByTestId("cover-placeholder")).toBeInTheDocument();
    });
  });

  it("renders formats when present", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            formats: [
              {
                id: 10,
                bookId: 1,
                format: "epub",
                sizeBytes: 2048,
                createdAt: "2024-01-01T00:00:00Z",
              },
              {
                id: 11,
                bookId: 1,
                format: "pdf",
                sizeBytes: 4096,
                createdAt: "2024-01-01T00:00:00Z",
              },
            ],
          }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    // Badges render with uppercase CSS but the DOM text is lowercase.
    await screen.findByText("epub");
    expect(screen.getByText("pdf")).toBeInTheDocument();
    // Two format rows → two download controls. These are buttons, not links:
    // the download endpoint needs a bearer session and a browser-issued
    // navigation cannot carry one, so the bytes are fetched and saved from a
    // blob. `DownloadFormatButton.test.tsx` pins the request itself.
    expect(
      screen.getAllByRole("button", { name: /Download/i }).length,
    ).toBeGreaterThanOrEqual(2);
    expect(
      screen.getByRole("button", { name: "Download epub" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Download pdf" }),
    ).toBeInTheDocument();
  });

  it("shows 'No editions yet' when the formats list is empty", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse({}))),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await waitFor(() => {
      expect(screen.getByText(/No editions yet/i)).toBeInTheDocument();
    });
  });

  it("refreshes published EPUBs and downloads the copy attached to its edition", async () => {
    let attachments: (typeof uploadedEPUB)[] = [];
    let attachmentRequests = 0;
    let canReadAttachments = true;
    let downloadRequest:
      { assetId: string | null; bearer: string | null } | undefined;
    let savedFilename: string | undefined;
    const save = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(function (this: HTMLAnchorElement) {
        savedFilename = this.download;
      });
    try {
      server.use(
        http.get("/api/books/:id", () =>
          HttpResponse.json(
            bookResponse({ mediaType: "both", editions: localEPUBEditions }),
          ),
        ),
        http.get("/api/book-epub-assets", ({ request }) => {
          expect(new URL(request.url).searchParams.get("bookId")).toBe("1");
          attachmentRequests += 1;
          if (!canReadAttachments) {
            return new HttpResponse(null, { status: 404 });
          }
          return attachmentsResponse(attachments);
        }),
        http.get("/api/books/:id/loans", () =>
          HttpResponse.json({
            data: [
              {
                id: 1,
                bookInstanceId: 1,
                contactId: 8,
                type: "loan",
                dateOut: "2024-01-01T00:00:00Z",
                actualReturnDate: null,
                createdAt: "2024-01-01T00:00:00Z",
              },
            ],
            meta: { total: 1, limit: 20, offset: 0 },
          }),
        ),
        http.get("/api/book-epub-asset-download", ({ request }) => {
          downloadRequest = {
            assetId: new URL(request.url).searchParams.get("assetId"),
            bearer: request.headers.get("Authorization"),
          };
          return HttpResponse.arrayBuffer(
            new TextEncoder().encode("EPUB").buffer,
            {
              headers: {
                "Content-Disposition":
                  "attachment; filename*=UTF-8''Caf%C3%A9.epub",
              },
            },
          );
        }),
      );
      renderWithProviders(<BookDetail />, {
        initialEntries: ["/books/1"],
        routePath: "/books/:id",
      });
      const edition = await screen.findByTestId("edition-row-22");
      await waitFor(() => expect(attachmentRequests).toBeGreaterThanOrEqual(1));
      expect(
        within(edition).queryByRole("button", { name: /download/i }),
      ).toBeNull();

      attachments = [uploadedEPUB];
      latestEventSource().fireMessage(
        "books",
        realtimeEvent({
          topic: "books",
          invalidate: [["books"]],
        }),
      );
      const download = await within(edition).findByRole("button", {
        name: "Download uploaded EPUB",
      });
      expect(within(edition).getByText("2.0 KB")).toBeInTheDocument();
      expect(
        await within(screen.getByTestId("book-loan-history")).findByText(
          "Contact #8",
        ),
      ).toBeInTheDocument();
      expect(
        within(screen.getByTestId("edition-row-21")).queryByRole("button", {
          name: /download/i,
        }),
      ).toBeNull();
      expect(
        within(screen.getByTestId("edition-row-23")).queryByRole("button", {
          name: /download/i,
        }),
      ).toBeNull();
      expect(screen.queryByText("No editions yet.")).toBeNull();
      await userEvent.click(download);
      await waitFor(() => expect(savedFilename).toBe("Café.epub"));
      expect(downloadRequest).toEqual({
        assetId: uploadedEPUB.id,
        bearer: expect.stringMatching(/^Bearer /),
      });
      canReadAttachments = false;
      latestEventSource().fireMessage(
        "books",
        realtimeEvent({ topic: "books", seq: 2, invalidate: [["books"]] }),
      );
      await within(screen.getByTestId("available-as-strip")).findByText(
        "Couldn't load uploaded EPUBs.",
      );
      expect(
        within(edition).queryByRole("button", { name: /download/i }),
      ).toBeNull();
      expect(
        within(edition).queryByRole("button", {
          name: /remove uploaded epub/i,
        }),
      ).toBeNull();
    } finally {
      save.mockRestore();
    }
  });

  it("refreshes published EPUBs after removal returns 404 and keeps the dialog feedback", async () => {
    let listRequests = 0;
    let removedElsewhere = false;
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ libraryId: 2, editions: localEPUBEditions }),
        ),
      ),
      http.get("/api/book-epub-assets", () => {
        listRequests++;
        return attachmentsResponse(removedElsewhere ? [] : [uploadedEPUB]);
      }),
      http.delete("/api/book-epub-assets", () => {
        removedElsewhere = true;
        return new HttpResponse(null, { status: 404 });
      }),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const remove = await screen.findByRole("button", {
      name: "Remove uploaded EPUB",
    });
    await userEvent.click(remove);
    const dialog = screen.getByRole("dialog", {
      name: "Remove uploaded EPUB?",
    });
    await userEvent.click(
      within(dialog).getByRole("button", { name: "Remove EPUB" }),
    );
    expect(await within(dialog).findByRole("alert")).toHaveTextContent(
      "This EPUB copy is no longer available for removal.",
    );
    const cancel = within(dialog).getByRole("button", { name: "Cancel" });
    expect(cancel).toHaveFocus();
    await waitFor(() => expect(remove).not.toBeInTheDocument());
    expect(listRequests).toBeGreaterThanOrEqual(2);
    expect(
      screen.queryByRole("button", { name: "Download uploaded EPUB" }),
    ).toBeNull();
    await userEvent.click(cancel);
    expect(screen.getByText("Available as", { exact: true })).toHaveFocus();
  });

  it("stops waiting on Escape and refreshes the list without confirming removal", async () => {
    const deletion = deferredResponse();
    let deletionSignal: AbortSignal | undefined;
    let copyAvailable = true;
    let listRequests = 0;
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({ libraryId: 2, editions: localEPUBEditions }),
        ),
      ),
      http.get("/api/book-epub-assets", () => {
        listRequests++;
        return attachmentsResponse(copyAvailable ? [uploadedEPUB] : []);
      }),
      http.delete("/api/book-epub-assets", ({ request }) => {
        expect(new URL(request.url).searchParams.get("assetId")).toBe(
          uploadedEPUB.id,
        );
        deletionSignal = request.signal;
        return deletion.promise;
      }),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await userEvent.click(
      await screen.findByRole("button", { name: "Remove uploaded EPUB" }),
    );
    const dialog = screen.getByRole("dialog", {
      name: "Remove uploaded EPUB?",
    });
    try {
      await userEvent.click(
        within(dialog).getByRole("button", { name: "Remove EPUB" }),
      );
      await waitFor(() => expect(deletionSignal).toBeDefined());
      copyAvailable = false;
      await userEvent.keyboard("{Escape}");
      expect(dialog).not.toBeInTheDocument();
      expect(deletionSignal?.aborted).toBe(true);
      expect(
        screen.getByText(
          "Removal outcome is unconfirmed. Check the EPUB list.",
        ),
      ).toHaveFocus();
      await waitFor(() =>
        expect(
          screen.queryByRole("button", { name: "Download uploaded EPUB" }),
        ).toBeNull(),
      );
      expect(listRequests).toBeGreaterThanOrEqual(2);
      expect(screen.queryByText("EPUB copy removed.")).toBeNull();
    } finally {
      deletion.resolve(new HttpResponse(null, { status: 204 }));
    }
  });

  it("closes the removal dialog when navigating between books and returning", async () => {
    server.use(
      http.get("/api/books/:id", ({ params }) =>
        HttpResponse.json(
          params.id === "1"
            ? bookResponse({ libraryId: 2, editions: localEPUBEditions })
            : bookResponse({ id: 2, title: "Another Book", libraryId: 2 }),
        ),
      ),
      http.get("/api/book-epub-assets", () =>
        attachmentsResponse([uploadedEPUB]),
      ),
    );
    function BookNavigation() {
      const navigate = useNavigate();
      return (
        <>
          <button onClick={() => void navigate("/books/2")}>
            Another book
          </button>
          <button onClick={() => void navigate(-1)}>Previous book</button>
          <BookDetail />
        </>
      );
    }
    renderWithProviders(<BookNavigation />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await userEvent.click(
      await screen.findByRole("button", { name: "Remove uploaded EPUB" }),
    );
    expect(
      screen.getByRole("dialog", { name: "Remove uploaded EPUB?" }),
    ).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Another book" }));
    await screen.findByRole("heading", { name: "Another Book" });
    await userEvent.click(
      screen.getByRole("button", { name: "Previous book" }),
    );
    await screen.findByRole("button", { name: "Remove uploaded EPUB" });
    expect(
      screen.queryByRole("dialog", { name: "Remove uploaded EPUB?" }),
    ).toBeNull();
  });

  it("hides a previous reader's attachments and aborts their download during an account switch", async () => {
    const otherToken = "other-reader-token";
    const returningToken = "returning-reader-new-session";
    const otherPrincipal = {
      ...testPrincipal,
      user: { ...testPrincipal.user, id: 24 },
      session: { ...testPrincipal.session, id: 25, userId: 24 },
    };
    const auth = deferredResponse();
    const download = deferredResponse();
    const attachmentBearers: (string | null)[] = [];
    let downloadSignal: AbortSignal | undefined;
    const save = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    try {
      server.use(
        http.get("/api/auth/me", ({ request }) => {
          const bearer = request.headers.get("Authorization");
          if (bearer === `Bearer ${otherToken}`) return auth.promise;
          if (bearer === `Bearer ${returningToken}`) {
            return HttpResponse.json({
              data: {
                ...testPrincipal,
                session: { ...testPrincipal.session, id: 26 },
              },
            });
          }
          return HttpResponse.json({ data: testPrincipal });
        }),
        http.get("/api/books/:id", () =>
          HttpResponse.json(bookResponse({ editions: localEPUBEditions })),
        ),
        http.get("/api/book-epub-assets", ({ request }) => {
          const bearer = request.headers.get("Authorization");
          attachmentBearers.push(bearer);
          if (bearer === `Bearer ${returningToken}`) {
            return new HttpResponse(null, { status: 404 });
          }
          return attachmentsResponse(
            bearer === `Bearer ${TEST_SESSION_TOKEN}` ? [uploadedEPUB] : [],
          );
        }),
        http.get("/api/book-epub-asset-download", ({ request }) => {
          downloadSignal = request.signal;
          return download.promise;
        }),
      );
      const queryClient = new QueryClient({
        defaultOptions: { queries: { staleTime: 5 * 60 * 1000, retry: false } },
      });
      renderWithProviders(<BookDetail />, {
        initialEntries: ["/books/1"],
        routePath: "/books/:id",
        queryClient,
      });
      await userEvent.click(
        await screen.findByRole("button", { name: "Download uploaded EPUB" }),
      );
      await waitFor(() => expect(downloadSignal).toBeDefined());
      const adoptToken = (token: string) =>
        act(() => {
          writeStoredSession({
            token,
            expiresAt: "2099-01-01T00:00:00Z",
            absoluteExpiresAt: "2099-06-01T00:00:00Z",
          });
          window.dispatchEvent(
            new StorageEvent("storage", { key: SESSION_STORAGE_KEY }),
          );
          // This runs before React can clear the old controls and their effects.
          expect.soft(downloadSignal?.aborted).toBe(true);
        });
      adoptToken(otherToken);
      expect(
        screen.queryByRole("button", { name: "Download uploaded EPUB" }),
      ).toBeNull();
      expect(downloadSignal?.aborted).toBe(true);
      expect(attachmentBearers).toEqual([`Bearer ${TEST_SESSION_TOKEN}`]);

      await act(async () => {
        download.resolve(HttpResponse.text("stale EPUB"));
        auth.resolve(HttpResponse.json({ data: otherPrincipal }));
      });
      await waitFor(() =>
        expect(attachmentBearers).toEqual([
          `Bearer ${TEST_SESSION_TOKEN}`,
          `Bearer ${otherToken}`,
        ]),
      );
      expect(
        screen.queryByRole("button", { name: "Download uploaded EPUB" }),
      ).toBeNull();
      expect(save).not.toHaveBeenCalled();

      adoptToken(returningToken);
      await screen.findByText("Couldn't load uploaded EPUBs.");
      expect(attachmentBearers).toEqual([
        `Bearer ${TEST_SESSION_TOKEN}`,
        `Bearer ${otherToken}`,
        `Bearer ${returningToken}`,
      ]);
      expect(
        screen.queryByRole("button", { name: "Download uploaded EPUB" }),
      ).toBeNull();
    } finally {
      download.resolve(HttpResponse.error());
      auth.resolve(HttpResponse.error());
      save.mockRestore();
    }
  });

  it("finishes an EPUB download after its bearer token refreshes", async () => {
    const rotatedToken = "rotated-reader-token";
    const downloadBearers: (string | null)[] = [];
    const attachmentBearers: (string | null)[] = [];
    const save = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    try {
      server.use(
        http.get("/api/auth/me", () =>
          HttpResponse.json({
            data: {
              ...testPrincipal,
              libraryRoles: { 2: "reader", 9: "contributor" },
            },
          }),
        ),
        http.get("/api/books/:id", () =>
          HttpResponse.json(bookResponse({ editions: localEPUBEditions })),
        ),
        http.get("/api/book-epub-assets", ({ request }) => {
          attachmentBearers.push(request.headers.get("Authorization"));
          return attachmentsResponse([uploadedEPUB]);
        }),
        http.post("/api/auth/session/refresh", () =>
          HttpResponse.json({
            data: {
              ...testPrincipal,
              libraryRoles: { 9: "contributor", 2: "reader" },
              session: { ...testPrincipal.session, id: 26 },
              sessionToken: rotatedToken,
            },
          }),
        ),
        http.get("/api/book-epub-asset-download", ({ request }) => {
          const bearer = request.headers.get("Authorization");
          downloadBearers.push(bearer);
          return bearer === `Bearer ${rotatedToken}`
            ? HttpResponse.text("EPUB")
            : new HttpResponse(null, { status: 401 });
        }),
      );
      renderWithProviders(<BookDetail />, {
        initialEntries: ["/books/1"],
        routePath: "/books/:id",
      });
      await userEvent.click(
        await screen.findByRole("button", { name: "Download uploaded EPUB" }),
      );
      await waitFor(() => expect(save).toHaveBeenCalledOnce());
      expect(downloadBearers).toEqual([
        `Bearer ${TEST_SESSION_TOKEN}`,
        `Bearer ${rotatedToken}`,
      ]);
      expect(attachmentBearers).toEqual([`Bearer ${TEST_SESSION_TOKEN}`]);
    } finally {
      save.mockRestore();
    }
  });

  it.each([
    {
      name: "library membership",
      before: { instanceAdmin: false, libraryRoles: { 2: "reader" } },
      after: { instanceAdmin: false, libraryRoles: {} },
    },
    {
      name: "instance admin access",
      before: { instanceAdmin: true, libraryRoles: {} },
      after: { instanceAdmin: false, libraryRoles: {} },
    },
  ])(
    "discards attachments and cancels downloads when refresh removes $name",
    async ({ before, after }) => {
      const rotatedToken = "reader-after-access-revocation";
      const download = deferredResponse();
      const attachmentBearers: (string | null)[] = [];
      let downloadSignal: AbortSignal | undefined;
      const tokenHandoffs: {
        token: string | null;
        downloadAborted: boolean;
      }[] = [];
      const unsubscribe = subscribe((token) => {
        tokenHandoffs.push({
          token,
          downloadAborted: downloadSignal?.aborted === true,
        });
      });
      const save = vi
        .spyOn(HTMLAnchorElement.prototype, "click")
        .mockImplementation(() => {});
      try {
        server.use(
          http.get("/api/auth/me", () =>
            HttpResponse.json({ data: { ...testPrincipal, ...before } }),
          ),
          http.get("/api/books/:id", () =>
            HttpResponse.json(bookResponse({ editions: localEPUBEditions })),
          ),
          http.get("/api/book-epub-assets", ({ request }) => {
            const bearer = request.headers.get("Authorization");
            attachmentBearers.push(bearer);
            return bearer === `Bearer ${rotatedToken}`
              ? new HttpResponse(null, { status: 404 })
              : attachmentsResponse([uploadedEPUB]);
          }),
          http.post("/api/auth/session/refresh", () =>
            HttpResponse.json({
              data: {
                ...testPrincipal,
                ...after,
                session: { ...testPrincipal.session, id: 26 },
                sessionToken: rotatedToken,
              },
            }),
          ),
          http.get("/api/book-epub-asset-download", ({ request }) => {
            downloadSignal = request.signal;
            return download.promise;
          }),
        );
        const queryClient = new QueryClient({
          defaultOptions: {
            queries: { staleTime: 5 * 60 * 1000, retry: false },
          },
        });
        renderWithProviders(<BookDetail />, {
          initialEntries: ["/books/1"],
          routePath: "/books/:id",
          queryClient,
        });
        await userEvent.click(
          await screen.findByRole("button", { name: "Download uploaded EPUB" }),
        );
        await waitFor(() => expect(downloadSignal).toBeDefined());
        await act(async () => {
          expect(await refreshAuthTokenOnce()).toBe(rotatedToken);
          download.resolve(HttpResponse.text("stale EPUB"));
        });
        expect(tokenHandoffs).toContainEqual({
          token: rotatedToken,
          downloadAborted: true,
        });
        await screen.findByText("Couldn't load uploaded EPUBs.");
        expect(attachmentBearers).toEqual([
          `Bearer ${TEST_SESSION_TOKEN}`,
          `Bearer ${rotatedToken}`,
        ]);
        expect(
          screen.queryByRole("button", { name: "Download uploaded EPUB" }),
        ).toBeNull();
        expect(save).not.toHaveBeenCalled();
      } finally {
        download.resolve(HttpResponse.error());
        unsubscribe();
        save.mockRestore();
      }
    },
  );

  it("distinguishes copies with the same size and date and downloads the selected copy", async () => {
    const secondCopy = {
      ...uploadedEPUB,
      id: "9e88f68c-9db9-402c-9838-ca50326e52f0",
    };
    const requests: (string | null)[] = [];
    const save = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    try {
      server.use(
        http.get("/api/books/:id", () =>
          HttpResponse.json(bookResponse({ editions: localEPUBEditions })),
        ),
        http.get("/api/book-epub-assets", () =>
          attachmentsResponse([uploadedEPUB, secondCopy]),
        ),
        http.get("/api/book-epub-asset-download", ({ request }) => {
          requests.push(new URL(request.url).searchParams.get("assetId"));
          return HttpResponse.text("EPUB");
        }),
      );
      renderWithProviders(<BookDetail />, {
        initialEntries: ["/books/1"],
        routePath: "/books/:id",
      });
      await screen.findByText("Uploaded EPUB copy 1");
      expect(screen.getByText("Uploaded EPUB copy 2")).toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "Download uploaded EPUB copy 1" }),
      ).toBeInTheDocument();
      await userEvent.click(
        screen.getByRole("button", { name: "Download uploaded EPUB copy 2" }),
      );
      await waitFor(() => expect(save).toHaveBeenCalledOnce());
      expect(requests).toEqual([secondCopy.id]);
    } finally {
      save.mockRestore();
    }
  });

  it("offers a retry when uploaded EPUBs cannot be loaded", async () => {
    let available = false;
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(bookResponse({ editions: localEPUBEditions })),
      ),
      http.get("/api/book-epub-assets", () =>
        available
          ? attachmentsResponse([uploadedEPUB])
          : new HttpResponse(null, { status: 500 }),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const editions = await screen.findByTestId("available-as-strip");
    expect(
      await within(editions).findByText("Couldn't load uploaded EPUBs."),
    ).toBeInTheDocument();
    available = true;
    await userEvent.click(
      within(editions).getByRole("button", { name: "Retry" }),
    );
    expect(
      await within(editions).findByRole("button", {
        name: "Download uploaded EPUB",
      }),
    ).toBeInTheDocument();
  });

  // -------------------------------------------------------------------------
  // PR-4 Workstream 4c — cross-source "Available as" strip.
  // -------------------------------------------------------------------------

  it("renders the Available-as strip with both digital and physical editions", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            editions: [
              {
                id: 10,
                bookId: 1,
                sourceId: "calibre",
                isPhysical: false,
                format: "epub",
              },
              {
                id: 11,
                bookId: 1,
                sourceId: "librarything",
                isPhysical: true,
                format: "paperback",
              },
            ],
          }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await screen.findByTestId("available-as-strip");
    expect(screen.getByTestId("edition-row-10")).toBeInTheDocument();
    expect(screen.getByTestId("edition-row-11")).toBeInTheDocument();
    // M-3: calibre / librarything sources carry unambiguous media
    // type via SourceBadge, so the physical/digital pill is hidden
    // to avoid three signals for two bits of information.
    expect(
      screen.queryByTestId("edition-media-digital"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId("edition-media-physical"),
    ).not.toBeInTheDocument();
  });

  it("renders a single edition row when only one is present", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            editions: [
              {
                id: 20,
                bookId: 1,
                sourceId: "librarything",
                isPhysical: true,
                format: "paperback",
              },
            ],
          }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await screen.findByTestId("available-as-strip");
    expect(screen.getByTestId("edition-row-20")).toBeInTheDocument();
    expect(
      screen.queryByTestId("edition-media-digital"),
    ).not.toBeInTheDocument();
  });

  // L-2: a single-edition LT row must not render redundant labels:
  // the SourceBadge already conveys "physical" for librarything and the
  // 'paperback' format badge is the only other needed signal. The
  // media-type pill must be suppressed.
  it("suppresses the redundant media-type pill for a single LT edition", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            editions: [
              {
                id: 30,
                bookId: 1,
                sourceId: "librarything",
                isPhysical: true,
                format: "paperback",
              },
            ],
          }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await screen.findByTestId("available-as-strip");
    const row = screen.getByTestId("edition-row-30");
    expect(row).toBeInTheDocument();
    expect(
      screen.queryByTestId("edition-media-physical"),
    ).not.toBeInTheDocument();
    // No Download button on a physical edition.
    expect(row.querySelector("a[download]")).toBeNull();
  });

  // M-4: an edition whose format is 'other' must not render a Download
  // button because no matching book_formats row exists — the link would
  // 404 at /api/books/:id/formats/other/download.
  it("hides the Download button for format='other' digital editions", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(
          bookResponse({
            editions: [
              {
                id: 40,
                bookId: 1,
                sourceId: "calibre",
                isPhysical: false,
                format: "other",
              },
            ],
            // Also carries no book_formats — the rendering path for
            // book.formats is a separate card ("Editions & Copies")
            // and must not show a download here.
            formats: [],
          }),
        ),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    await screen.findByTestId("available-as-strip");
    const row = screen.getByTestId("edition-row-40");
    expect(row.querySelector("a[download]")).toBeNull();
    // And format==='other' must hide the format badge itself (M-3).
    expect(row.textContent).not.toMatch(/other/i);
  });

  it("renders a Loan History card whose header links to /loans", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse({}))),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const card = await screen.findByTestId("book-loan-history");
    const viewAll = within(card).getByRole("link", { name: /View all loans/i });
    expect(viewAll.getAttribute("href")).toBe("/loans");
  });

  it("refreshes loan history when a loans realtime event arrives", async () => {
    let loansRequests = 0;
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse({}))),
      http.get("/api/books/:id/loans", () => {
        loansRequests += 1;
        const contactId = loansRequests === 1 ? 1 : 2;
        return HttpResponse.json({
          data: [
            {
              id: contactId,
              bookInstanceId: 1,
              contactId,
              type: "loan",
              dateOut: "2024-01-01T00:00:00Z",
              actualReturnDate: null,
              createdAt: "2024-01-01T00:00:00Z",
            },
          ],
          meta: { total: 1, limit: 20, offset: 0 },
        });
      }),
    );

    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });

    await screen.findByText("Contact #1");
    latestEventSource().fireMessage("loans", realtimeEvent({ topic: "loans" }));

    await screen.findByText("Contact #2");
    expect(loansRequests).toBeGreaterThanOrEqual(2);
  });

  it.each([
    { name: "retained book", available: ["epub"] },
    { name: "separate book", available: ["epub", "pdf"] },
  ])(
    "shows only available Calibre downloads on the $name after a split",
    async ({ available }) => {
      server.use(
        http.get("/api/books/:id", () =>
          HttpResponse.json(
            bookResponse({
              calibreDownloadFormats: available,
              editions: ["epub", "pdf", "mobi"].map((format, index) => ({
                id: index + 1,
                bookId: 1,
                sourceId: "calibre",
                isPhysical: false,
                format,
              })),
            }),
          ),
        ),
      );
      renderWithProviders(<BookDetail />, {
        initialEntries: ["/books/1"],
        routePath: "/books/:id",
      });

      expect(
        await screen.findByRole("button", { name: "Download epub" }),
      ).toBeInTheDocument();
      expect(screen.getByTestId("edition-row-2")).toBeInTheDocument();
      expect(screen.getByTestId("edition-row-3")).toBeInTheDocument();
      const pdf = screen.queryByRole("button", { name: "Download pdf" });
      if (available.includes("pdf")) {
        expect(pdf).toBeInTheDocument();
      } else {
        expect(pdf).not.toBeInTheDocument();
      }
      expect(
        screen.queryByRole("button", { name: "Download mobi" }),
      ).not.toBeInTheDocument();
    },
  );

  it.each([
    { name: "a Calibre-sourced book", overrides: {} },
    {
      name: "a LibraryThing book with a Calibre edition",
      overrides: {
        source: "librarything",
        editions: [
          {
            id: 24,
            bookId: 1,
            sourceId: "calibre",
            isPhysical: false,
            format: "epub",
          },
        ],
      },
    },
  ])("opens the Calibre history dialog for $name", async ({ overrides }) => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(bookResponse(overrides)),
      ),
      http.get("/api/calibre/books/:bookId/presence", () =>
        HttpResponse.json({
          data: { bookId: 1, observations: [], tombstones: [] },
        }),
      ),
      http.get("/api/calibre/books/:bookId/versions", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
      http.get("/api/calibre/libraries", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    const trigger = await screen.findByTestId("book-calibre-history-trigger");
    await userEvent.click(trigger);
    await screen.findByTestId("calibre-book-history-dialog");
    // Timeline heading renders inside the dialog body.
    expect(screen.getByText(/^timeline$/i)).toBeInTheDocument();
  });

  it("auto-opens the Calibre history dialog when ?history=open is present (Phase 3 redirect target)", async () => {
    server.use(
      http.get("/api/books/:id", () => HttpResponse.json(bookResponse({}))),
      http.get("/api/calibre/books/:bookId/presence", () =>
        HttpResponse.json({
          data: { bookId: 1, observations: [], tombstones: [] },
        }),
      ),
      http.get("/api/calibre/books/:bookId/versions", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
      http.get("/api/calibre/libraries", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 0, offset: 0 },
        }),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1?history=open"],
      routePath: "/books/:id",
    });
    await screen.findByTestId("calibre-book-history-dialog");
  });

  it("hides the Calibre history trigger for non-Calibre books", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(bookResponse({ source: "manual" })),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    // Let the page render fully before asserting absence.
    await screen.findByText(/Book Details/i);
    expect(
      screen.queryByTestId("book-calibre-history-trigger"),
    ).not.toBeInTheDocument();
  });

  it("hides the Available-as strip when editions is empty or missing", async () => {
    server.use(
      http.get("/api/books/:id", () =>
        HttpResponse.json(bookResponse({ editions: [] })),
      ),
    );
    renderWithProviders(<BookDetail />, {
      initialEntries: ["/books/1"],
      routePath: "/books/:id",
    });
    // Wait for content to render, then assert absence.
    await waitFor(() => {
      expect(screen.getByText(/No editions yet/i)).toBeInTheDocument();
    });
    expect(screen.queryByTestId("available-as-strip")).not.toBeInTheDocument();
  });
});
