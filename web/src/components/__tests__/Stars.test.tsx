import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

import { Stars } from "@/components/ui/stars";

describe("Stars", () => {
  it("renders a read-only accessible rating image", () => {
    const { container } = render(
      <Stars value={3.6} readOnly label="Reader rating" />,
    );

    expect(
      screen.getByRole("img", { name: "Reader rating: 4 out of 5 stars" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("radio")).toBeNull();
    expect(
      container.querySelectorAll('[data-star-filled="true"]'),
    ).toHaveLength(4);
  });

  it("reports selected ratings from the interactive radio group", () => {
    const onValueChange = vi.fn();
    render(
      <Stars value={2} label="Book rating" onValueChange={onValueChange} />,
    );

    const group = screen.getByRole("radiogroup", { name: "Book rating" });
    expect(group).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "2 stars" })).toHaveAttribute(
      "aria-checked",
      "true",
    );

    fireEvent.click(screen.getByRole("radio", { name: "4 stars" }));
    expect(onValueChange).toHaveBeenCalledWith(4);
  });

  it("supports keyboard rating changes", () => {
    const onValueChange = vi.fn();
    render(<Stars value={3} onValueChange={onValueChange} />);

    const current = screen.getByRole("radio", { name: "3 stars" });
    fireEvent.keyDown(current, { key: "ArrowRight" });
    fireEvent.keyDown(current, { key: "ArrowDown" });
    fireEvent.keyDown(current, { key: "Home" });
    fireEvent.keyDown(current, { key: "End" });

    expect(onValueChange.mock.calls).toEqual([[4], [2], [1], [5]]);
  });

  it("disables every rating control when disabled", () => {
    const onValueChange = vi.fn();
    render(<Stars value={3} disabled onValueChange={onValueChange} />);

    const fourth = screen.getByRole("radio", { name: "4 stars" });
    expect(fourth).toBeDisabled();
    fireEvent.click(fourth);
    expect(onValueChange).not.toHaveBeenCalled();
  });
});
