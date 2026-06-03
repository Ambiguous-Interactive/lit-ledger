import { describe, it, expect, afterEach } from "vitest";
import { render, cleanup, fireEvent } from "@testing-library/react";

import CoverPreview from "@/components/CoverPreview";
import { requireElement } from "@/test/dom-assertions";

afterEach(() => {
  cleanup();
});

describe("CoverPreview", () => {
  it("renders an <img> wrapped in an anchor when a URL is provided", () => {
    const { container } = render(
      <CoverPreview url="https://example.com/cover.jpg" alt="Foundation" />,
    );
    const img = requireElement(
      container.querySelector("img"),
      "cover preview image",
    );
    expect(img).toHaveAttribute("src", "https://example.com/cover.jpg");
    expect(img).toHaveAttribute("loading", "lazy");
    expect(img).toHaveAttribute("decoding", "async");
    expect(img).toHaveAttribute("alt", "Foundation");

    const anchor = requireElement(
      container.querySelector("a"),
      "cover preview link",
    );
    expect(anchor).toHaveAttribute("href", "https://example.com/cover.jpg");
    expect(anchor).toHaveAttribute("target", "_blank");
    expect(anchor).toHaveAttribute("rel", "noopener noreferrer");
  });

  it("renders the placeholder when no URL is supplied", () => {
    const { getByTestId, container } = render(<CoverPreview alt="Bare" />);
    expect(getByTestId("cover-preview-placeholder")).toBeInTheDocument();
    expect(container.querySelector("img")).toBeNull();
  });

  it("renders the placeholder when URL is whitespace-only", () => {
    const { getByTestId, container } = render(
      <CoverPreview url="   " alt="Whitespace" />,
    );
    expect(getByTestId("cover-preview-placeholder")).toBeInTheDocument();
    expect(container.querySelector("img")).toBeNull();
  });

  it("swaps to the diagnostic placeholder when the image errors", () => {
    const { container, getByTestId } = render(
      <CoverPreview url="https://broken.example/404.jpg" alt="Broken" />,
    );
    const img = requireElement(
      container.querySelector("img"),
      "cover preview image before error",
    );
    fireEvent.error(img as HTMLImageElement);
    const ph = getByTestId("cover-preview-placeholder");
    expect(ph).toBeInTheDocument();
    expect(ph.textContent).toContain("https://broken.example/404.jpg");
    expect(container.querySelector("img")).toBeNull();
  });

  it("applies the sm size class when size='sm'", () => {
    const { container } = render(
      <CoverPreview url="https://example.com/x.jpg" alt="small" size="sm" />,
    );
    const img = requireElement(
      container.querySelector("img"),
      "small cover preview image",
    );
    expect(img.className).toMatch(/w-16/);
    expect(img.className).toMatch(/h-24/);
  });

  it("applies the md size class by default", () => {
    const { container } = render(
      <CoverPreview url="https://example.com/y.jpg" alt="md" />,
    );
    const img = requireElement(
      container.querySelector("img"),
      "medium cover preview image",
    );
    expect(img.className).toMatch(/w-28/);
    expect(img.className).toMatch(/h-40/);
  });

  // M12: relative URLs must not be wrapped in an anchor — opening a
  // relative URL in a new tab routes through the SPA router and would
  // show the app shell, not the image.
  it("does NOT wrap relative URLs in an anchor", () => {
    const { container } = render(
      <CoverPreview url="/api/books/42/cover" alt="Relative" />,
    );
    const img = requireElement(
      container.querySelector("img"),
      "relative cover preview image",
    );
    expect(img).toHaveAttribute("src", "/api/books/42/cover");
    // No new-tab anchor wrapper.
    expect(container.querySelector("a")).toBeNull();
  });

  // M14: the failed state must reset when the url prop changes. Without
  // the useEffect, switching sources in the enrichment panel would keep
  // the previous failure's placeholder even though the new URL is fine.
  it("resets the failed state when the url prop changes", () => {
    const { container, rerender, queryByTestId } = render(
      <CoverPreview url="https://broken.example/404.jpg" alt="First" />,
    );
    const img = requireElement(
      container.querySelector("img"),
      "cover preview image before url change",
    ) as HTMLImageElement;
    fireEvent.error(img);
    expect(queryByTestId("cover-preview-placeholder")).not.toBeNull();

    rerender(<CoverPreview url="https://fine.example/ok.jpg" alt="First" />);
    // The placeholder must be gone and a fresh <img> must render.
    expect(queryByTestId("cover-preview-placeholder")).toBeNull();
    const newImg = requireElement(
      container.querySelector("img"),
      "cover preview image after url change",
    );
    expect(newImg).toHaveAttribute("src", "https://fine.example/ok.jpg");
  });

  // M19: the placeholder must carry role=img and an aria-label so
  // assistive tech announces the absence of a cover.
  it("exposes role=img and aria-label on the placeholder", () => {
    const { getByTestId } = render(<CoverPreview alt="Moby Dick" />);
    const ph = getByTestId("cover-preview-placeholder");
    expect(ph.getAttribute("role")).toBe("img");
    expect(ph.getAttribute("aria-label")).toBe("No cover for Moby Dick");
  });
});
