import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";

import { ReadingStatusBadge } from "@/components/ReadingStatusBadge";

describe("ReadingStatusBadge", () => {
  it("uses foreground text on the active soft-accent status", () => {
    render(
      <ReadingStatusBadge
        status="reading"
        onStatusChange={vi.fn()}
        onClear={vi.fn()}
      />,
    );

    const active = screen.getByRole("button", { name: "Reading" });
    expect(active.className).toContain("bg-accent");
    expect(active.className).toContain("text-foreground");
    expect(active.className).not.toContain("text-primary");
  });
});
