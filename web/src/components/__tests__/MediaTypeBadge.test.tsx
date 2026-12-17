import { describe, it, expect } from "vitest";

import { renderWithProviders, screen } from "@/test/test-utils";
import MediaTypeBadge from "@/components/MediaTypeBadge";
import { CANONICAL_MEDIA_TYPES, type MediaType } from "@/lib/types";

// Expected label per MediaType. Kept as a local table so the test asserts
// the contract independently of the component's internal METADATA table —
// if the two diverge, this test fails with a clear diff.
const EXPECTED_LABELS: Record<MediaType, string> = {
  digital: "Digital",
  physical: "Physical",
  both: "Both",
  unknown: "Unknown",
};

describe("MediaTypeBadge", () => {
  for (const mt of CANONICAL_MEDIA_TYPES) {
    it(`renders label + testid for mediaType="${mt}"`, () => {
      renderWithProviders(<MediaTypeBadge mediaType={mt} />);
      const badge = screen.getByTestId(`media-type-badge-${mt}`);
      expect(badge).toBeInTheDocument();
      expect(badge).toHaveAttribute("data-media-type", mt);
      expect(badge).toHaveTextContent(EXPECTED_LABELS[mt]);
    });
  }

  it("exposes an aria-label mirroring the visible label", () => {
    renderWithProviders(<MediaTypeBadge mediaType="digital" />);
    const badge = screen.getByTestId("media-type-badge-digital");
    expect(badge).toHaveAttribute("aria-label", "Media type: Digital");
  });

  it("merges additional className onto the badge", () => {
    renderWithProviders(
      <MediaTypeBadge mediaType="physical" className="ml-auto" />,
    );
    const badge = screen.getByTestId("media-type-badge-physical");
    expect(badge).toHaveClass("ml-auto");
  });
});
