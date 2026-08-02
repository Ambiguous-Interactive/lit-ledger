import { beforeEach, describe, expect, it } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

import { BookCover } from "@/components/ui/book-cover";
import {
  captureCoverRequests,
  type CapturedCoverRequests,
} from "@/test/cover-requests";
import type { Book } from "@/lib/types";

function makeBook(overrides: Partial<Book> = {}): Book {
  return {
    id: 7,
    libraryId: 1,
    title: "Frankenstein",
    source: "calibre",
    createdAt: "2024-01-01T00:00:00Z",
    updatedAt: "2024-01-01T00:00:00Z",
    ...overrides,
  };
}

// The cover endpoint needs a bearer session, so the component fetches the
// bytes and renders a blob — the hardened-endpoint contract is asserted on the
// request url rather than on `img.src`.
function assertCoverRequest(url: string, bookID: number): void {
  expect(url).toMatch(new RegExp(`^/api/books/${bookID}/cover\\?v=[^&]+$`));
}

let covers: CapturedCoverRequests;

beforeEach(() => {
  covers = captureCoverRequests();
});

describe("ui BookCover", () => {
  it("routes library-file covers through the hardened backend endpoint", async () => {
    const { container } = render(
      <BookCover
        book={makeBook({ coverImagePath: "Author/Book/cover.jpg" })}
        coverStyle="starfield"
      />,
    );

    assertCoverRequest(await covers.nth(0), 7);
    const img = await screen.findByRole("img");
    expect(container.innerHTML).not.toContain("Author/Book/cover.jpg");
    expect(img.getAttribute("src")).toMatch(/^blob:/);
    expect(img).toHaveAttribute("decoding", "async");
    expect(screen.queryByTestId("cover-generated-art")).toBeNull();
  });

  it("renders generated fallback art with selectable styles when no cover exists", () => {
    render(
      <BookCover
        book={makeBook({ subtitle: "The Modern Prometheus" })}
        alt="Frankenstein cover"
        coverStyle="starfield"
      />,
    );

    const placeholder = screen.getByTestId("cover-placeholder");
    expect(placeholder).toHaveAttribute("role", "img");
    expect(placeholder).toHaveAttribute(
      "aria-label",
      "No cover for Frankenstein cover",
    );
    expect(placeholder).toHaveAttribute("data-cover-style", "starfield");
    expect(screen.getByTestId("cover-generated-art")).toHaveAttribute(
      "data-cover-style",
      "starfield",
    );
    expect(screen.getByText("Frankenstein")).toBeInTheDocument();
    expect(screen.getByText("The Modern Prometheus")).toBeInTheDocument();
    expect(screen.getAllByTestId("cover-star")).toHaveLength(28);
  });

  it("supports alternate generated fallback styles without changing semantics", () => {
    render(<BookCover book={makeBook()} coverStyle="classic-tech" />);

    const placeholder = screen.getByTestId("cover-placeholder");
    expect(placeholder).toHaveAttribute("data-cover-style", "classic-tech");
    expect(screen.getByTestId("cover-style-band")).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "No cover for Frankenstein" })).toBe(
      placeholder,
    );
  });

  it("falls back from an errored image to generated art using the requested style", async () => {
    const { container } = render(
      <BookCover book={makeBook({ hasCover: true })} coverStyle="watercolor" />,
    );

    fireEvent.error(await screen.findByRole("img"));

    await waitFor(() => expect(container.querySelector("img")).toBeNull());
    expect(screen.getByTestId("cover-placeholder")).toHaveAttribute(
      "data-cover-style",
      "watercolor",
    );
    expect(screen.getByTestId("cover-generated-art")).toHaveAttribute(
      "data-cover-style",
      "watercolor",
    );
  });
});
