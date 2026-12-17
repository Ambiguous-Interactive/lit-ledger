import { describe, expect, it, vi } from "vitest";
import { fireEvent } from "@testing-library/react";

import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import { SettingField } from "@/components/SettingField";
import type { Setting } from "@/lib/settings-registry";
import { requireElement } from "@/test/dom-assertions";

// ---------------------------------------------------------------------------
// SettingField — KindRatio control (slider + numeric override pair).
//
// As of the SliderWithInput migration the KindRatio branch delegates to
// the canonical `SliderWithInput` composite, which keeps the same two
// visible controls (a Radix Slider + a paired numeric Input) but
// changes the input commit semantics: the input now commits to its
// parent's onChange on blur / Enter / Escape rather than on every
// keystroke. The slider keyboard path still calls onChange immediately.
//
// The bridge in SettingField wraps SliderWithInput's numeric callback
// with `clampRatio(...).toFixed(2)` so the parent still receives the
// 2-decimal-string canonical form the backend's KindRatio expects.
//
// These tests lock in:
//
//   1. Both controls render side-by-side.
//   2. Clamping to [0, 1] runs on commit (not per keystroke).
//   3. Slider keyboard support still increments by `step` (0.01).
//   4. Tab order reaches both controls.
//   5. The Modified badge / Reset button still flow through the
//      branch's `currentValue !== setting.default` check.
// ---------------------------------------------------------------------------

const ratioSetting: Setting = Object.freeze({
  key: "enrichment.bulk.confidence_floor",
  kind: "ratio",
  group: "Enrichment",
  label: "Bulk enrichment confidence floor",
  description:
    "Books whose best matching candidate scores below this floor are skipped during bulk enrichment.",
  default: "0.85",
  required: false,
  wizardStep: "",
  options: Object.freeze([]),
  surfaced: true,
  resetable: true,
  sensitivity: "public",
});

// numericInput finds the textbox half of the SliderWithInput composite.
// SliderWithInput uses `aria-label="<label> value"` on the inner input
// (paired with the slider's bare `aria-label="<label>"` on the same
// composite); querying by accessible-name regex avoids reaching into
// the testid surface that's specific to other usages.
function numericInput(): HTMLInputElement {
  const all = screen.getAllByRole("textbox") as HTMLInputElement[];
  for (const el of all) {
    if (el.getAttribute("aria-label") === `${ratioSetting.label} value`) {
      return el;
    }
  }
  throw new Error("numeric input for ratio setting not found");
}

describe("SettingField — KindRatio", () => {
  it("renders slider + numeric input for ratio kind", () => {
    renderWithProviders(
      <SettingField
        setting={ratioSetting}
        currentValue="0.85"
        onChange={() => {}}
      />,
    );

    // Slider exposes role="slider" via Radix.
    expect(screen.getByRole("slider")).toBeInTheDocument();
    // The composite's numeric input is reachable by its aria-label.
    expect(numericInput()).toBeInTheDocument();
  });

  it("commits onChange when number input blurs with valid value", () => {
    const onChange = vi.fn();
    renderWithProviders(
      <SettingField
        setting={ratioSetting}
        currentValue="0.85"
        onChange={onChange}
      />,
    );

    const input = numericInput();
    fireEvent.change(input, { target: { value: "0.5" } });
    fireEvent.blur(input);

    expect(onChange).toHaveBeenCalledWith("0.50");
  });

  it("syncs number input when slider value changes", () => {
    const onChange = vi.fn();
    renderWithProviders(
      <SettingField
        setting={ratioSetting}
        currentValue="0.85"
        onChange={onChange}
      />,
    );

    // Radix Slider does not expose its onValueChange via a plain
    // <input> event in jsdom; the keyboard path is the supported
    // hook. ArrowRight from 0.85 → 0.86 (step=0.01).
    const slider = screen.getByRole("slider");
    slider.focus();
    fireEvent.keyDown(slider, { key: "ArrowRight" });

    expect(onChange).toHaveBeenCalled();
    const lastCall = onChange.mock.calls[onChange.mock.calls.length - 1][0];
    // Floating point makes "0.86" the practical expected value.
    expect(lastCall).toBe("0.86");
  });

  it("clamps below zero to 0.00 on commit", () => {
    const onChange = vi.fn();
    renderWithProviders(
      <SettingField
        setting={ratioSetting}
        currentValue="0.50"
        onChange={onChange}
      />,
    );

    const input = numericInput();
    fireEvent.change(input, { target: { value: "-0.5" } });
    fireEvent.blur(input);

    expect(onChange).toHaveBeenCalledWith("0.00");
  });

  it("clamps above one to 1.00 on commit", () => {
    const onChange = vi.fn();
    renderWithProviders(
      <SettingField
        setting={ratioSetting}
        currentValue="0.50"
        onChange={onChange}
      />,
    );

    const input = numericInput();
    fireEvent.change(input, { target: { value: "1.5" } });
    fireEvent.blur(input);

    expect(onChange).toHaveBeenCalledWith("1.00");
  });

  it("ArrowRight on focused slider thumb increments by 0.01", () => {
    const onChange = vi.fn();
    renderWithProviders(
      <SettingField
        setting={ratioSetting}
        currentValue="0.50"
        onChange={onChange}
      />,
    );

    const slider = screen.getByRole("slider");
    slider.focus();
    fireEvent.keyDown(slider, { key: "ArrowRight" });

    expect(onChange).toHaveBeenCalled();
    const lastCall = onChange.mock.calls[onChange.mock.calls.length - 1][0];
    expect(lastCall).toBe("0.51");
  });

  it("places both controls in tab order", async () => {
    const user = userEvent.setup();
    renderWithProviders(
      <>
        <button type="button">before</button>
        <SettingField
          setting={ratioSetting}
          currentValue="0.85"
          onChange={() => {}}
        />
        <button type="button">after</button>
      </>,
    );

    const before = screen.getByRole("button", { name: "before" });
    const slider = screen.getByRole("slider");
    const input = numericInput();

    before.focus();
    expect(before).toHaveFocus();

    await user.tab();
    expect(slider).toHaveFocus();

    await user.tab();
    expect(input).toHaveFocus();
  });

  it("wires <label htmlFor> and aria-describedby through to the inner input", () => {
    renderWithProviders(
      <SettingField
        setting={ratioSetting}
        currentValue="0.85"
        onChange={() => {}}
      />,
    );

    const input = numericInput();
    const fieldId = `setting-${ratioSetting.key}`;
    const descriptionId = `${fieldId}-desc`;

    // The composite's inner numeric input is the de-facto labeled
    // control: <label htmlFor={fieldId}> binds to it via the id prop.
    expect(input.id).toBe(fieldId);

    // The label rendered by SettingField points at that same id, so a
    // click on the label text focuses the numeric input and screen
    // readers announce the label as the input's accessible name.
    const label = document.querySelector<HTMLLabelElement>(
      `label[for="${fieldId}"]`,
    );
    expect(requireElement(label, "ratio setting label")).toHaveTextContent(
      ratioSetting.label,
    );

    // aria-describedby must point at the description paragraph's id so
    // the input's focus announcement includes the help text.
    expect(input.getAttribute("aria-describedby")).toBe(descriptionId);
    const descPara = requireElement(
      document.getElementById(descriptionId),
      "ratio setting description",
    );
    expect(descPara).toHaveTextContent(ratioSetting.description);
  });

  it("respects existing isModified+Reset semantics", () => {
    const onReset = vi.fn();
    renderWithProviders(
      <SettingField
        setting={ratioSetting}
        // currentValue !== setting.default ("0.85") triggers the
        // Modified badge + Reset button via the standard branch.
        currentValue="0.50"
        onChange={() => {}}
        onReset={onReset}
      />,
    );

    expect(screen.getByText(/modified/i)).toBeInTheDocument();
    const resetButton = screen.getByTestId(`reset-${ratioSetting.key}`);
    expect(resetButton).toBeInTheDocument();
  });
});
