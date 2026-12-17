import { describe, expect, it } from "vitest";

import { renderWithProviders, screen } from "@/test/test-utils";
import { Pill } from "../pill";

// @ts-expect-error Pill renders as an inline badge; children must stay text.
const richChildrenTypeContract = <Pill>{<div>Block content</div>}</Pill>;
void richChildrenTypeContract;

describe("Pill", () => {
  it("renders text content as an inline badge", () => {
    renderWithProviders(<Pill tone="ok">Live</Pill>, {
      authenticated: false,
    });

    expect(screen.getByText("Live").tagName).toBe("SPAN");
  });
});
