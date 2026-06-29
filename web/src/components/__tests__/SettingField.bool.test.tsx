import { describe, expect, it, vi } from "vitest";
import { fireEvent } from "@testing-library/react";

import { SettingField } from "@/components/SettingField";
import type { Setting } from "@/lib/settings-registry";
import { renderWithProviders, screen } from "@/test/test-utils";

const boolSetting: Setting = Object.freeze({
  key: "dep.ollama.enabled",
  kind: "bool",
  group: "LLM",
  label: "Auto-host Ollama",
  description:
    "When enabled, lit-ledger uses Ollama via the configured mode. Disable to skip LLM features entirely.",
  default: "true",
  required: false,
  wizardStep: "",
  options: Object.freeze([]),
  surfaced: true,
  resetable: true,
  sensitivity: "public",
});

describe("SettingField — KindBool", () => {
  it("renders boolean settings as a switch", () => {
    renderWithProviders(
      <SettingField
        setting={boolSetting}
        currentValue="true"
        onChange={() => {}}
      />,
    );

    const control = screen.getByRole("switch", { name: boolSetting.label });
    expect(control).toHaveAttribute("aria-checked", "true");
    expect(control).toHaveAccessibleDescription(boolSetting.description);
    expect(screen.getByText("Enabled")).toBeInTheDocument();
  });

  it("writes canonical bool strings when toggled", () => {
    const onChange = vi.fn();
    renderWithProviders(
      <SettingField
        setting={boolSetting}
        currentValue="false"
        onChange={onChange}
      />,
    );

    fireEvent.click(screen.getByRole("switch", { name: boolSetting.label }));

    expect(onChange).toHaveBeenCalledWith("true");
  });

  it("respects disabled state", () => {
    const onChange = vi.fn();
    renderWithProviders(
      <SettingField
        setting={boolSetting}
        currentValue="true"
        onChange={onChange}
        disabled
      />,
    );

    const control = screen.getByRole("switch", { name: boolSetting.label });
    expect(control).toBeDisabled();
    fireEvent.click(control);

    expect(onChange).not.toHaveBeenCalled();
  });
});
