import { useEffect } from "react";
import { useLocation } from "react-router-dom";
import { afterEach, describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw/http";

import Library from "@/pages/Library";
import { server } from "@/test/msw-server";
import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
  within,
} from "@/test/test-utils";
import { requireElement } from "@/test/dom-assertions";

function LocationProbe() {
  const location = useLocation();
  useEffect(() => {
    document.body.setAttribute(
      "data-test-location",
      `${location.pathname}${location.search}`,
    );
  }, [location.pathname, location.search]);
  return null;
}

describe("Library empty states", () => {
  afterEach(() => {
    document.body.removeAttribute("data-test-location");
  });

  it("renders the unfiltered empty library through the shared EmptyState", async () => {
    server.use(
      http.get("/api/books", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        }),
      ),
    );

    renderWithProviders(<Library />, {
      initialEntries: ["/library"],
      routePath: "/library",
    });

    const title = await screen.findByText("Your library is empty");
    const emptyState = requireElement(
      title.closest<HTMLElement>('[data-empty-state="true"]'),
      "unfiltered library empty state",
    );
    expect(emptyState).toHaveAttribute("role", "status");
    expect(emptyState).toHaveAttribute("data-compact", "false");
    expect(
      within(emptyState).getByText(
        "Start building your collection by adding your first book.",
      ),
    ).toBeInTheDocument();
    expect(
      within(emptyState).getByRole("link", {
        name: /add your first book/i,
      }),
    ).toHaveAttribute("href", "/books/new");
  });

  it("renders filtered empty results through the shared EmptyState", async () => {
    server.use(
      http.get("/api/books", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        }),
      ),
    );

    renderWithProviders(
      <>
        <LocationProbe />
        <Library />
      </>,
      {
        initialEntries: ["/library?mediaType=physical"],
        routePath: "/library",
      },
    );

    const title = await screen.findByText("No matching books");
    const emptyState = requireElement(
      title.closest<HTMLElement>('[data-empty-state="true"]'),
      "filtered library empty state",
    );
    expect(emptyState).toHaveAttribute("role", "status");
    expect(emptyState).toHaveAttribute("data-compact", "false");
    expect(
      within(emptyState).getByText(
        "No books match your current filters. Try adjusting or clearing your filters.",
      ),
    ).toBeInTheDocument();

    await userEvent.click(
      within(emptyState).getByRole("button", { name: /clear filters/i }),
    );
    expect(
      await screen.findByText("Your library is empty"),
    ).toBeInTheDocument();
    await waitFor(() => {
      expect(document.body.getAttribute("data-test-location")).toBe("/library");
    });
  });

  it("renders search empty results through the shared EmptyState", async () => {
    server.use(
      http.get("/api/search", () =>
        HttpResponse.json({
          data: [],
          meta: { total: 0, limit: 12, offset: 0 },
        }),
      ),
    );

    renderWithProviders(
      <>
        <LocationProbe />
        <Library />
      </>,
      {
        initialEntries: ["/library?q=foundation"],
        routePath: "/library",
      },
    );

    const title = await screen.findByText((content) =>
      /^No books found for ['\u2018]foundation['\u2019]$/.test(content),
    );
    const emptyState = requireElement(
      title.closest<HTMLElement>('[data-empty-state="true"]'),
      "search library empty state",
    );
    expect(emptyState).toHaveAttribute("role", "status");
    expect(emptyState).toHaveAttribute("data-compact", "false");
    expect(
      within(emptyState).getByRole("button", { name: /clear search/i }),
    ).toBeInTheDocument();

    await userEvent.click(
      within(emptyState).getByRole("button", { name: /clear search/i }),
    );
    expect(
      await screen.findByText("Your library is empty"),
    ).toBeInTheDocument();
    await waitFor(() => {
      expect(document.body.getAttribute("data-test-location")).toBe("/library");
    });
  });
});
