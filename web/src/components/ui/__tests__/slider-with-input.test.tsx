import { describe, expect, it, vi } from "vitest";
import { act, fireEvent } from "@testing-library/react";

import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import { SliderWithInput } from "../slider-with-input";

// ---------------------------------------------------------------------------
// SliderWithInput — composite numeric ratio control.
//
// These tests lock the contract documented at the top of
// `slider-with-input.tsx`:
//
//   - The slider commits immediately on drag; the input commits only on
//     blur, Enter, or Escape (Escape REVERTS).
//   - Out-of-range typed values are clamped on commit and the visible
//     text is rewritten to the clamped form.
//   - Non-numeric input leaves the controlled value unchanged AND
//     marks the input `aria-invalid="true"`.
//   - Half-typed values like `"0."` do NOT bubble to the slider — only
//     committed values do.
//   - The Reset button only renders when `onReset` is provided.
//   - `disabled` cascades to both controls.
//   - `data-testid` and `inputTestId` are forwarded to the right
//     elements so existing test selectors keep working.
// ---------------------------------------------------------------------------

describe("SliderWithInput", () => {
  it("renders slider and input mirroring value", () => {
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={() => {}}
        aria-label="Confidence floor"
        inputTestId="cf-input"
      />,
    );

    const slider = screen.getByRole("slider");
    expect(slider).toBeInTheDocument();
    // Radix mirrors the active value to aria-valuenow on the thumb.
    expect(slider.getAttribute("aria-valuenow")).toBe("0.5");

    const input = screen.getByTestId("cf-input") as HTMLInputElement;
    expect(input.value).toBe("0.50");
  });

  it("dragging slider calls onValueChange and updates input text", () => {
    const onValueChange = vi.fn();
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={onValueChange}
        aria-label="Confidence floor"
        inputTestId="cf-input"
      />,
    );

    // Radix Slider's drag gesture isn't reproducible in jsdom; the
    // keyboard path uses the same `onValueChange` callback so we drive
    // it that way (ArrowRight ±step, here step=0.01 default → 0.51).
    const slider = screen.getByRole("slider");
    slider.focus();
    fireEvent.keyDown(slider, { key: "ArrowRight" });

    expect(onValueChange).toHaveBeenCalled();
    const lastCall =
      onValueChange.mock.calls[onValueChange.mock.calls.length - 1][0];
    expect(lastCall).toBeCloseTo(0.51, 5);
  });

  it("typing valid number commits onValueChange on blur", async () => {
    const user = userEvent.setup();
    const onValueChange = vi.fn();
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={onValueChange}
        aria-label="Confidence floor"
        inputTestId="cf-input"
      />,
    );

    const input = screen.getByTestId("cf-input") as HTMLInputElement;
    await user.clear(input);
    await user.type(input, "0.42");
    // Pre-blur: nothing should have committed yet.
    expect(onValueChange).not.toHaveBeenCalled();
    act(() => {
      fireEvent.blur(input);
    });
    expect(onValueChange).toHaveBeenCalledWith(0.42);
  });

  it("typing valid number commits on Enter", async () => {
    const user = userEvent.setup();
    const onValueChange = vi.fn();
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={onValueChange}
        aria-label="Confidence floor"
        inputTestId="cf-input"
      />,
    );

    const input = screen.getByTestId("cf-input") as HTMLInputElement;
    await user.clear(input);
    await user.type(input, "0.6");
    await user.keyboard("{Enter}");
    expect(onValueChange).toHaveBeenCalledWith(0.6);
  });

  it("typing value > max clamps to max on commit", async () => {
    const user = userEvent.setup();
    const onValueChange = vi.fn();
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={onValueChange}
        aria-label="Confidence floor"
        inputTestId="cf-input"
      />,
    );

    const input = screen.getByTestId("cf-input") as HTMLInputElement;
    await user.clear(input);
    await user.type(input, "1.5");
    act(() => {
      fireEvent.blur(input);
    });
    expect(onValueChange).toHaveBeenCalledWith(1);
    expect(input.value).toBe("1.00");
  });

  it("typing value < min clamps to min on commit", async () => {
    const user = userEvent.setup();
    const onValueChange = vi.fn();
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={onValueChange}
        aria-label="Confidence floor"
        inputTestId="cf-input"
      />,
    );

    const input = screen.getByTestId("cf-input") as HTMLInputElement;
    await user.clear(input);
    await user.type(input, "-0.3");
    act(() => {
      fireEvent.blur(input);
    });
    expect(onValueChange).toHaveBeenCalledWith(0);
    expect(input.value).toBe("0.00");
  });

  it("typing non-numeric leaves value unchanged and marks input aria-invalid", async () => {
    const user = userEvent.setup();
    const onValueChange = vi.fn();
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={onValueChange}
        aria-label="Confidence floor"
        inputTestId="cf-input"
      />,
    );

    const input = screen.getByTestId("cf-input") as HTMLInputElement;
    await user.clear(input);
    await user.type(input, "abc");
    act(() => {
      fireEvent.blur(input);
    });
    expect(onValueChange).not.toHaveBeenCalled();
    expect(input.getAttribute("aria-invalid")).toBe("true");
  });

  it("Escape reverts in-flight edit to last committed value", async () => {
    const user = userEvent.setup();
    const onValueChange = vi.fn();
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={onValueChange}
        aria-label="Confidence floor"
        inputTestId="cf-input"
      />,
    );

    const input = screen.getByTestId("cf-input") as HTMLInputElement;
    await user.clear(input);
    await user.type(input, "0.7");
    await user.keyboard("{Escape}");
    expect(onValueChange).not.toHaveBeenCalled();
    expect(input.value).toBe("0.50");
  });

  it("half-typed value doesn't reset slider", async () => {
    const user = userEvent.setup();
    const onValueChange = vi.fn();
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={onValueChange}
        aria-label="Confidence floor"
        inputTestId="cf-input"
      />,
    );

    const slider = screen.getByRole("slider");
    expect(slider.getAttribute("aria-valuenow")).toBe("0.5");

    const input = screen.getByTestId("cf-input") as HTMLInputElement;
    await user.clear(input);
    await user.type(input, "0.");

    // The slider's aria-valuenow MUST stay at 0.5 — neither the empty
    // string from `user.clear` nor the half-typed "0." should bubble
    // to a commit, so the slider keeps tracking the controlled prop.
    expect(slider.getAttribute("aria-valuenow")).toBe("0.5");
    expect(onValueChange).not.toHaveBeenCalled();
  });

  it("Reset button calls onReset when provided", async () => {
    const user = userEvent.setup();
    const onReset = vi.fn();
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={() => {}}
        onReset={onReset}
        resetLabel="Reset to default"
        aria-label="Confidence floor"
      />,
    );

    const resetBtn = screen.getByRole("button", { name: "Reset to default" });
    await user.click(resetBtn);
    expect(onReset).toHaveBeenCalledTimes(1);
  });

  it("Reset button hidden when onReset undefined", () => {
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={() => {}}
        aria-label="Confidence floor"
      />,
    );

    expect(screen.queryByRole("button", { name: /reset/i })).toBeNull();
  });

  it("disabled disables both slider and input", () => {
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={() => {}}
        disabled
        aria-label="Confidence floor"
        inputTestId="cf-input"
      />,
    );

    const slider = screen.getByRole("slider");
    // Radix sets data-disabled on the thumb when disabled.
    expect(slider.getAttribute("data-disabled")).not.toBeNull();
    const input = screen.getByTestId("cf-input") as HTMLInputElement;
    expect(input.disabled).toBe(true);
  });

  it("id + aria-describedby forwarded to inner input", () => {
    renderWithProviders(
      <>
        <label htmlFor="cf-id">Confidence floor</label>
        <SliderWithInput
          value={0.5}
          onValueChange={() => {}}
          aria-label="Confidence floor"
          id="cf-id"
          aria-describedby="cf-desc"
          inputTestId="cf-input"
        />
        <p id="cf-desc">Skipped books fall below this floor.</p>
      </>,
    );

    const input = screen.getByTestId("cf-input") as HTMLInputElement;
    // id propagates to the inner <input> so <label htmlFor="cf-id">
    // binds to the de-facto labeled control of the composite.
    expect(input.id).toBe("cf-id");
    // aria-describedby propagates so screen readers announce the
    // description text on focus.
    expect(input.getAttribute("aria-describedby")).toBe("cf-desc");
  });

  it("data-testid forwarded to outer wrapper, inputTestId forwarded to inner input", () => {
    renderWithProviders(
      <SliderWithInput
        value={0.5}
        onValueChange={() => {}}
        aria-label="Confidence floor"
        data-testid="cf-control"
        inputTestId="cf-input"
      />,
    );

    const wrapper = screen.getByTestId("cf-control");
    expect(wrapper).toBeInTheDocument();
    const input = screen.getByTestId("cf-input");
    expect(input.tagName.toLowerCase()).toBe("input");
    // The input must be NESTED INSIDE the wrapper (single composite).
    expect(wrapper.contains(input)).toBe(true);
  });
});
