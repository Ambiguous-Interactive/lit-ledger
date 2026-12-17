import { describe, it, expect } from "vitest";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";
import { render, screen } from "@testing-library/react";
import { QueryClientProvider } from "@tanstack/react-query";

import CalibreBookHistory from "@/pages/CalibreBookHistory";
import { makeTestQueryClient } from "@/test/test-utils";

// Phase 3: `/calibre/books/:bookId/history` is now a redirect target that
// resolves to `/books/:bookId?history=open`. These tests pin the bookmark
// behavior so old deep-links still land on something useful.

function BookDetailProbe() {
  const loc = useLocation();
  return (
    <div data-testid="redirect-landing">{`${loc.pathname}${loc.search}`}</div>
  );
}

function LibraryProbe() {
  return <div data-testid="library-landing">library</div>;
}

function renderRedirect(initial: string, routePath: string) {
  const client = makeTestQueryClient();
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[initial]}>
        <Routes>
          <Route path={routePath} element={<CalibreBookHistory />} />
          <Route path="/books/:bookId" element={<BookDetailProbe />} />
          <Route path="/library" element={<LibraryProbe />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("CalibreBookHistory redirect wrapper", () => {
  it("redirects bookmarks of /calibre/books/:bookId/history to /books/:bookId?history=open", async () => {
    renderRedirect(
      "/calibre/books/42/history",
      "/calibre/books/:bookId/history",
    );
    const landing = await screen.findByTestId("redirect-landing");
    expect(landing.textContent).toBe("/books/42?history=open");
  });

  it("falls back to /library when the bookId param is missing (defensive)", async () => {
    // Mount under a catch-all with no bookId in scope — the wrapper's
    // guard branch fires and Navigate → /library.
    renderRedirect("/calibre/books//history", "*");
    expect(await screen.findByTestId("library-landing")).toBeInTheDocument();
  });
});
