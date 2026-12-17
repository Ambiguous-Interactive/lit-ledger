import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";

import { DependencyModeToggle } from "@/components/DependencyModeToggle";
import type { Setting } from "@/lib/settings-registry";

const modeSetting: Setting = Object.freeze({
  key: "dep.calibre.mode",
  kind: "enum",
  group: "Calibre",
  label: "Calibre mode",
  description: "Choose how lit-ledger reaches Calibre.",
  default: "auto",
  required: false,
  wizardStep: "calibre",
  options: Object.freeze([
    { value: "auto", label: "Auto-host (Docker)" },
    { value: "external", label: "External (local binary)" },
  ]),
  surfaced: true,
  resetable: true,
  sensitivity: "public",
});

describe("DependencyModeToggle", () => {
  it("renders dependency modes as a segmented radio group", () => {
    render(
      <DependencyModeToggle
        setting={modeSetting}
        currentMode="auto"
        onModeChange={() => {}}
        supervisorReachable
      />,
    );

    expect(
      screen.getByRole("radiogroup", { name: "Calibre mode" }),
    ).toBeInTheDocument();
    expect(screen.getByTestId("dep-mode-auto")).toHaveAttribute(
      "aria-checked",
      "true",
    );
    expect(screen.getByTestId("dep-mode-external")).toHaveAttribute(
      "aria-checked",
      "false",
    );
  });

  it("reports mode changes", () => {
    const onModeChange = vi.fn();
    render(
      <DependencyModeToggle
        setting={modeSetting}
        currentMode="auto"
        onModeChange={onModeChange}
        supervisorReachable
      />,
    );

    fireEvent.click(screen.getByTestId("dep-mode-external"));

    expect(onModeChange).toHaveBeenCalledWith("external");
  });

  it("blocks auto mode and shows remediation when supervisor is unreachable", () => {
    const onModeChange = vi.fn();
    render(
      <DependencyModeToggle
        setting={modeSetting}
        currentMode="external"
        onModeChange={onModeChange}
        supervisorReachable={false}
        docsHref="/docs/supervisor"
      />,
    );

    const auto = screen.getByTestId("dep-mode-auto");
    expect(auto).toBeDisabled();
    fireEvent.click(auto);
    expect(onModeChange).not.toHaveBeenCalled();
    expect(
      screen.getByTestId("dep-mode-toggle-warning-dep.calibre.mode"),
    ).toHaveTextContent(/supervisor sidecar/i);
    expect(screen.getByRole("link", { name: /show me how/i })).toHaveAttribute(
      "href",
      "/docs/supervisor",
    );
  });
});
