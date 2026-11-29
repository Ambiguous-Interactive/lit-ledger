import { onlineManager, QueryClient } from "@tanstack/react-query";
import { describe, it, expect } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  act,
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";
import { testPrincipal } from "@/test/msw-handlers";
import { useAuth } from "@/lib/auth-context";
import { server } from "@/test/msw-server";
import { CalibreBookHistoryDialog } from "@/components/CalibreBookHistoryDialog";

function seedHandlers(bookId: number) {
  server.use(
    http.get(`/api/books/${bookId}`, () =>
      HttpResponse.json({
        data: {
          id: bookId,
          title: "My Example Book",
          libraryId: 12,
          source: "calibre",
          createdAt: "2024-01-01T00:00:00Z",
          updatedAt: "2024-01-01T00:00:00Z",
        },
      }),
    ),
    http.get(`/api/calibre/books/${bookId}/presence`, () =>
      HttpResponse.json({
        data: {
          bookId,
          observations: [
            {
              id: 1,
              syncLogId: 10,
              libraryId: 1,
              calibreBookId: 1001,
              bookId,
              fileHash:
                "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
              observedAt: "2025-02-01T00:00:00Z",
            },
          ],
          tombstones: [
            {
              id: 5,
              libraryId: 2,
              calibreBookId: 2002,
              bookId,
              lastHash:
                "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210",
              firstSeenAt: "2025-01-01T00:00:00Z",
              lastSeenAt: "2025-01-15T00:00:00Z",
              removedAt: "2025-01-20T00:00:00Z",
            },
          ],
        },
      }),
    ),
    http.get(`/api/calibre/books/${bookId}/versions`, () =>
      HttpResponse.json({
        data: [
          {
            hash: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
            firstSeenAt: "2025-02-01T00:00:00Z",
            lastSeenAt: "2025-02-10T00:00:00Z",
            libraryIds: [1],
          },
        ],
        meta: { total: 1, limit: 1, offset: 0 },
      }),
    ),
  );
}

describe("CalibreBookHistoryDialog", () => {
  it("renders versions and timeline sections when open with data present", async () => {
    const bookId = 42;
    seedHandlers(bookId);

    renderWithProviders(
      <CalibreBookHistoryDialog
        bookId={bookId}
        open={true}
        onOpenChange={() => {}}
      />,
    );

    expect(await screen.findByText("My Example Book")).toBeInTheDocument();
    expect(screen.getByText(/^versions$/i)).toBeInTheDocument();
    expect(screen.getByText(/^timeline$/i)).toBeInTheDocument();
    expect(await screen.findByText(/observed/i)).toBeInTheDocument();
    expect(screen.getAllByText(/tombstone/i).length).toBeGreaterThan(0);
  });

  it("lets a library admin compare Calibre copies and flags missing evidence", async () => {
    const bookId = 42;
    seedHandlers(bookId);
    const common = {
      calibreLibraryId: 3,
      libraryName: "Fiction in Calibre",
      title: "Ender's Game",
      formats: ["epub"],
    };
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json({
          data: {
            ...testPrincipal,
            instanceAdmin: false,
            libraryRoles: { 12: "library_admin" },
          },
        }),
      ),
      http.get("/api/calibre/copy-repair", ({ request }) => {
        expect(new URL(request.url).searchParams.get("bookId")).toBe("42");
        expect(request.headers.get("Authorization")).toMatch(/^Bearer /);
        return HttpResponse.json({
          data: {
            bookId,
            copies: [
              {
                ...common,
                mappingId: 11,
                calibreBookId: 1,
                sourceUuid: "short-uuid",
                publicationDate: "1977-08-01",
                isbns: [],
                evidenceStatus: "verified",
                editionEvidence: "ambiguous",
              },
              {
                ...common,
                mappingId: 12,
                calibreBookId: 2,
                sourceUuid: "novel-uuid",
                publicationDate: "1985-01-15",
                isbns: ["9780312932084"],
                evidenceStatus: "verified",
                editionEvidence: "ambiguous",
              },
              {
                ...common,
                mappingId: 13,
                calibreBookId: 3,
                sourceUuid: "",
                title: "",
                publicationDate: "",
                isbns: [],
                formats: [],
                evidenceStatus: "missing",
                editionEvidence: "ambiguous",
              },
            ],
          },
        });
      }),
    );

    renderWithProviders(
      <CalibreBookHistoryDialog bookId={bookId} open onOpenChange={() => {}} />,
    );

    const novel = (await screen.findByText("novel-uuid")).closest("li");
    if (!novel) throw new Error("Expected the novel to render as one copy");
    expect(within(novel).getByText("1985-01-15")).toBeInTheDocument();
    expect(within(novel).getByText("9780312932084")).toBeInTheDocument();
    expect(within(novel).getByText("EPUB")).toBeInTheDocument();
    expect(await screen.findByText("short-uuid")).toBeInTheDocument();
    expect(
      screen.getByText("Source unavailable. Review manually"),
    ).toBeInTheDocument();
  });

  it.each([
    { connection: "online", offline: false },
    { connection: "offline", offline: true },
  ])(
    "refreshes source evidence after an $connection reopen",
    async ({ offline }) => {
      const bookId = 42;
      seedHandlers(bookId);
      let requests = 0;
      let release = () => {};
      const updated = new Promise<void>((resolve) => {
        release = resolve;
      });
      server.use(
        http.get("/api/calibre/copy-repair", async () => {
          const reopened = ++requests > 1;
          if (reopened) await updated;
          return HttpResponse.json({
            data: {
              bookId,
              copies: [
                {
                  calibreLibraryId: 3,
                  libraryName: "Fiction in Calibre",
                  mappingId: 11,
                  calibreBookId: 1,
                  sourceUuid: "short-uuid",
                  title: reopened ? "" : "Ender's Game",
                  publicationDate: reopened ? "" : "1977-08-01",
                  isbns: [],
                  formats: reopened ? [] : ["epub"],
                  evidenceStatus: reopened ? "changed" : "verified",
                  editionEvidence: reopened ? "ambiguous" : "single",
                },
              ],
            },
          });
        }),
      );

      function dialog(open: boolean) {
        return (
          <CalibreBookHistoryDialog
            bookId={bookId}
            open={open}
            onOpenChange={() => {}}
          />
        );
      }
      const { rerender } = renderWithProviders(dialog(true), {
        queryClient: new QueryClient({
          defaultOptions: {
            queries: { staleTime: 5 * 60 * 1000, retry: false },
          },
        }),
      });

      expect(await screen.findByText("Single source")).toBeInTheDocument();
      const wasOnline = onlineManager.isOnline();
      try {
        rerender(dialog(false));
        if (offline) act(() => onlineManager.setOnline(false));
        rerender(dialog(true));
        if (offline) {
          expect(
            await screen.findByText("Reconnect to check Calibre copies."),
          ).toBeInTheDocument();
          expect(requests).toBe(1);
          expect(screen.queryByText("Single source")).not.toBeInTheDocument();
          act(() => onlineManager.setOnline(true));
        }
        await waitFor(() => expect(requests).toBe(2));
        expect(screen.queryByText("Single source")).not.toBeInTheDocument();
      } finally {
        release();
        act(() => onlineManager.setOnline(wasOnline));
      }
      expect(
        await screen.findByText("Source changed. Review manually"),
      ).toBeInTheDocument();
    },
  );

  it("keeps source copy inspection hidden from a reader", async () => {
    const bookId = 42;
    seedHandlers(bookId);
    let copyRequests = 0;
    function AuthenticatedReader() {
      const { principal } = useAuth();
      return principal?.libraryRoles["12"] === "reader" ? (
        <p>Reader authenticated</p>
      ) : null;
    }
    server.use(
      http.get("/api/auth/me", () =>
        HttpResponse.json({
          data: {
            ...testPrincipal,
            instanceAdmin: false,
            libraryRoles: { 12: "reader" },
          },
        }),
      ),
      http.get("/api/calibre/copy-repair", () => {
        copyRequests++;
        return HttpResponse.json({ data: { bookId, copies: [] } });
      }),
    );

    renderWithProviders(
      <>
        <AuthenticatedReader />
        <CalibreBookHistoryDialog
          bookId={bookId}
          open
          onOpenChange={() => {}}
        />
      </>,
    );

    expect(await screen.findByText("My Example Book")).toBeInTheDocument();
    expect(await screen.findByText("Reader authenticated")).toBeInTheDocument();
    expect(screen.queryByText("Calibre copies")).not.toBeInTheDocument();
    expect(copyRequests).toBe(0);
  });

  it("renders nothing visible when open is false", () => {
    const bookId = 7;
    seedHandlers(bookId);

    renderWithProviders(
      <CalibreBookHistoryDialog
        bookId={bookId}
        open={false}
        onOpenChange={() => {}}
      />,
    );
    expect(
      screen.queryByTestId("calibre-book-history-dialog"),
    ).not.toBeInTheDocument();
    expect(screen.queryByText(/timeline/i)).not.toBeInTheDocument();
  });

  it("invokes onOpenChange(false) when the close button is clicked", async () => {
    const bookId = 3;
    seedHandlers(bookId);
    let lastValue: boolean | null = null;

    renderWithProviders(
      <CalibreBookHistoryDialog
        bookId={bookId}
        open={true}
        onOpenChange={(next) => {
          lastValue = next;
        }}
      />,
    );

    // Wait for the dialog body to render.
    await screen.findByTestId("calibre-book-history-dialog");
    const closeButton = screen.getByRole("button", { name: /close/i });
    await userEvent.click(closeButton);
    await waitFor(() => {
      expect(lastValue).toBe(false);
    });
  });
});
