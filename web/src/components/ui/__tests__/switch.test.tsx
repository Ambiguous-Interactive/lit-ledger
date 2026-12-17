import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

import { Switch } from "../switch";

describe("Switch", () => {
  it("renders switch semantics and checked state", () => {
    render(<Switch aria-label="Notifications" checked />);

    const control = screen.getByRole("switch", { name: "Notifications" });
    expect(control).toHaveAttribute("aria-checked", "true");
    expect(control).toHaveAttribute("type", "button");
  });

  it("reports toggles from click and keyboard activation", () => {
    const onCheckedChange = vi.fn();
    render(
      <Switch
        aria-label="Sync"
        checked={false}
        onCheckedChange={onCheckedChange}
      />,
    );

    const control = screen.getByRole("switch", { name: "Sync" });
    fireEvent.click(control);
    fireEvent.keyDown(control, { key: "Enter" });
    fireEvent.keyDown(control, { key: " " });

    expect(onCheckedChange.mock.calls).toEqual([[true], [true], [true]]);
  });

  it("does not report changes while disabled", () => {
    const onCheckedChange = vi.fn();
    render(
      <Switch
        aria-label="Sync"
        checked={false}
        disabled
        onCheckedChange={onCheckedChange}
      />,
    );

    const control = screen.getByRole("switch", { name: "Sync" });
    expect(control).toBeDisabled();
    fireEvent.click(control);
    fireEvent.keyDown(control, { key: "Enter" });

    expect(onCheckedChange).not.toHaveBeenCalled();
  });
});
