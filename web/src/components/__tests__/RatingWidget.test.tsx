import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

import { RatingWidget } from "@/components/RatingWidget";

describe("RatingWidget", () => {
  it("rates books through the shared Stars primitive", () => {
    const onRate = vi.fn();
    render(<RatingWidget rating={2} onRate={onRate} />);

    fireEvent.click(screen.getByRole("radio", { name: "5 stars" }));

    expect(onRate).toHaveBeenCalledWith(5);
  });

  it("keeps the clear affordance for non-readonly rated books", () => {
    const onClear = vi.fn();
    render(<RatingWidget rating={4} onRate={vi.fn()} onClear={onClear} />);

    fireEvent.click(screen.getByRole("button", { name: "Clear rating" }));

    expect(onClear).toHaveBeenCalledTimes(1);
  });

  it("renders readonly ratings without interactive controls or clear action", () => {
    render(
      <RatingWidget rating={4} onRate={vi.fn()} onClear={vi.fn()} readonly />,
    );

    expect(
      screen.getByRole("img", { name: "Rating: 4 out of 5 stars" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("radio")).toBeNull();
    expect(screen.queryByRole("button", { name: /clear/i })).toBeNull();
  });
});
