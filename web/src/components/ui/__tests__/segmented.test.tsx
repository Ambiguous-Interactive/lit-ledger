import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

import { Segmented } from "../segmented";

const options = [
  { value: "grid", label: "Grid" },
  { value: "list", label: "List" },
  { value: "table", label: "Table", disabled: true },
] as const;

describe("Segmented", () => {
  it("renders as an accessible radio group", () => {
    render(
      <Segmented
        aria-label="View mode"
        value="grid"
        options={options}
        onValueChange={() => {}}
      />,
    );

    const group = screen.getByRole("radiogroup", { name: "View mode" });
    expect(group).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Grid" })).toHaveAttribute(
      "aria-checked",
      "true",
    );
    expect(screen.getByRole("radio", { name: "List" })).toHaveAttribute(
      "aria-checked",
      "false",
    );
  });

  it("reports option changes on click", () => {
    const onValueChange = vi.fn();
    render(
      <Segmented
        aria-label="View mode"
        value="grid"
        options={options}
        onValueChange={onValueChange}
      />,
    );

    fireEvent.click(screen.getByRole("radio", { name: "List" }));

    expect(onValueChange).toHaveBeenCalledWith("list");
  });

  it("moves through enabled options with arrow keys and Home/End", () => {
    const onValueChange = vi.fn();
    render(
      <Segmented
        aria-label="View mode"
        value="grid"
        options={options}
        onValueChange={onValueChange}
      />,
    );

    const grid = screen.getByRole("radio", { name: "Grid" });
    fireEvent.keyDown(grid, { key: "ArrowRight" });
    fireEvent.keyDown(grid, { key: "ArrowLeft" });
    fireEvent.keyDown(grid, { key: "End" });
    fireEvent.keyDown(grid, { key: "Home" });

    expect(onValueChange.mock.calls).toEqual([
      ["list"],
      ["list"],
      ["list"],
      ["grid"],
    ]);
  });

  it("does not report disabled option clicks", () => {
    const onValueChange = vi.fn();
    render(
      <Segmented
        aria-label="View mode"
        value="grid"
        options={options}
        onValueChange={onValueChange}
      />,
    );

    const table = screen.getByRole("radio", { name: "Table" });
    expect(table).toBeDisabled();
    fireEvent.click(table);

    expect(onValueChange).not.toHaveBeenCalled();
  });
});
