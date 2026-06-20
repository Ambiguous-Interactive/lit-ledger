import { describe, it, expect } from "vitest";

import { renderWithProviders, screen } from "@/test/test-utils";
import { Progress } from "../progress";

describe("Progress", () => {
  it("exposes a determinate value through progressbar aria attributes", () => {
    renderWithProviders(<Progress label="Upload" value={40} />, {
      authenticated: false,
    });
    const bar = screen.getByRole("progressbar", { name: "Upload" });
    expect(bar).toHaveAttribute("aria-valuenow", "40");
    expect(bar).toHaveAttribute("aria-valuemin", "0");
    expect(bar).toHaveAttribute("aria-valuemax", "100");
  });

  it("clamps values above the max", () => {
    renderWithProviders(<Progress label="Over" value={150} />, {
      authenticated: false,
    });
    expect(
      screen.getByRole("progressbar", { name: "Over" }),
    ).toHaveAttribute("aria-valuenow", "100");
  });

  it("clamps negative values to zero", () => {
    renderWithProviders(<Progress label="Under" value={-10} />, {
      authenticated: false,
    });
    expect(
      screen.getByRole("progressbar", { name: "Under" }),
    ).toHaveAttribute("aria-valuenow", "0");
  });

  it("omits aria-valuenow when indeterminate", () => {
    renderWithProviders(<Progress label="Working" />, {
      authenticated: false,
    });
    expect(
      screen.getByRole("progressbar", { name: "Working" }),
    ).not.toHaveAttribute("aria-valuenow");
  });

  it("honors a custom max", () => {
    renderWithProviders(<Progress label="Steps" value={3} max={5} />, {
      authenticated: false,
    });
    const bar = screen.getByRole("progressbar", { name: "Steps" });
    expect(bar).toHaveAttribute("aria-valuemax", "5");
    expect(bar).toHaveAttribute("aria-valuenow", "3");
  });

  it("treats a non-finite value as indeterminate (e.g. 0/0 = NaN)", () => {
    renderWithProviders(<Progress label="Broken" value={NaN} />, {
      authenticated: false,
    });
    const bar = screen.getByRole("progressbar", { name: "Broken" });
    expect(bar).not.toHaveAttribute("aria-valuenow");
  });
});
