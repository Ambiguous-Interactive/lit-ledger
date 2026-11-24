import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw/http";

import { DownloadFormatButton } from "@/components/DownloadFormatButton";
import { setAuthToken } from "@/lib/auth-token";
import { server } from "@/test/msw-server";

let requests: { url: string; auth: string | null }[];

beforeEach(() => {
  requests = [];
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
  server.use(
    http.get("/api/books/:id/formats/:format/download", ({ request }) => {
      requests.push({
        url: new URL(request.url).pathname,
        auth: request.headers.get("Authorization"),
      });
      return HttpResponse.arrayBuffer(
        new TextEncoder().encode("book-bytes").buffer,
        {
          headers: {
            "Content-Type": "application/octet-stream",
            "Content-Disposition": 'attachment; filename="Frankenstein.epub"',
          },
        },
      );
    }),
  );
});

afterEach(() => {
  cleanup();
  setAuthToken(null);
  vi.restoreAllMocks();
});

describe("DownloadFormatButton", () => {
  it("fetches the format with the bearer token instead of navigating", async () => {
    // The regression: an `<a href>` cannot carry Authorization, so the
    // download endpoint answered 401 and the link "just didn't work"
    // (Ambiguous-Interactive/lit-ledger#74).
    setAuthToken("download-token");
    render(
      <DownloadFormatButton
        bookId={4}
        format="epub"
        bookTitle="Frankenstein"
      />,
    );

    await userEvent.click(
      screen.getByRole("button", { name: "Download epub" }),
    );

    await waitFor(() => expect(requests).toHaveLength(1));
    expect(requests[0]).toEqual({
      url: "/api/books/4/formats/epub/download",
      auth: "Bearer download-token",
    });
  });

  it("surfaces a failed download instead of failing silently", async () => {
    server.use(
      http.get("/api/books/:id/formats/:format/download", () =>
        HttpResponse.json(
          { error: { code: 404, message: "format not found" } },
          { status: 404 },
        ),
      ),
    );
    render(
      <DownloadFormatButton
        bookId={4}
        format="epub"
        bookTitle="Frankenstein"
      />,
    );

    await userEvent.click(
      screen.getByRole("button", { name: "Download epub" }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(
      /could not download this file/i,
    );
  });

  it("clears a previous failure when a retry succeeds", async () => {
    server.use(
      http.get("/api/books/:id/formats/:format/download", () =>
        HttpResponse.json(
          { error: { code: 404, message: "format not found" } },
          { status: 404 },
        ),
      ),
    );
    render(
      <DownloadFormatButton
        bookId={4}
        format="epub"
        bookTitle="Frankenstein"
      />,
    );
    const button = screen.getByRole("button", { name: "Download epub" });

    await userEvent.click(button);
    expect(await screen.findByRole("alert")).toBeInTheDocument();

    server.use(
      http.get("/api/books/:id/formats/:format/download", () =>
        HttpResponse.arrayBuffer(new TextEncoder().encode("ok").buffer),
      ),
    );
    await userEvent.click(button);

    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  });

  it("clears the pending state when an EPUB download is canceled while mounted", async () => {
    const authorization = new AbortController();
    let requestStarted = false;
    let releaseResponse: (() => void) | undefined;
    const responseGate = new Promise<void>((resolve) => {
      releaseResponse = resolve;
    });
    server.use(
      http.get("/api/book-epub-asset-download", async () => {
        requestStarted = true;
        await responseGate;
        return HttpResponse.arrayBuffer(
          new TextEncoder().encode("EPUB").buffer,
        );
      }),
    );
    render(
      <DownloadFormatButton
        assetId="b9f8ac83-ade4-4138-a641-dfe84b89ea9c"
        authorizationSignal={authorization.signal}
        bookTitle="Frankenstein"
      />,
    );
    const button = screen.getByRole("button", {
      name: "Download uploaded EPUB",
    });
    try {
      await userEvent.click(button);
      await waitFor(() => expect(requestStarted).toBe(true));
      expect(button).toBeDisabled();
      authorization.abort();
      await waitFor(() => expect(button).toBeEnabled());
      expect(screen.queryByRole("alert")).toBeNull();
      expect(HTMLAnchorElement.prototype.click).not.toHaveBeenCalled();
    } finally {
      releaseResponse?.();
    }
  });
});
