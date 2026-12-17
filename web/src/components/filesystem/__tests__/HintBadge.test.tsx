import { describe, it, expect } from "vitest";

import { renderWithProviders, screen } from "@/test/test-utils";
import { HintBadge } from "@/components/filesystem/HintBadge";
import { humanizeHint } from "@/components/filesystem/utils";

describe("humanizeHint", () => {
  it("title-cases single words", () => {
    expect(humanizeHint("archive")).toBe("Archive");
  });
  it("replaces underscores with spaces and title-cases each word", () => {
    expect(humanizeHint("foo_bar")).toBe("Foo Bar");
    expect(humanizeHint("a_b_c")).toBe("A B C");
  });
  it("preserves casing by lowercasing non-initial letters", () => {
    expect(humanizeHint("FOO_BAR")).toBe("Foo Bar");
  });
  it("handles an empty string without crashing", () => {
    expect(humanizeHint("")).toBe("");
  });
});

describe("HintBadge", () => {
  it("renders known calibre_library hint with a friendly label", () => {
    renderWithProviders(<HintBadge hint="calibre_library" />);
    expect(screen.getByText("Calibre")).toBeInTheDocument();
  });

  it("humanizes unknown hints to Title Case with spaces", () => {
    renderWithProviders(<HintBadge hint="foo_bar" />);
    expect(screen.getByText("Foo Bar")).toBeInTheDocument();
  });

  it("exposes the raw hint via a data attribute", () => {
    renderWithProviders(<HintBadge hint="some_new_hint" />);
    const badge = screen.getByText("Some New Hint");
    expect(badge.getAttribute("data-hint")).toBe("some_new_hint");
  });
});
