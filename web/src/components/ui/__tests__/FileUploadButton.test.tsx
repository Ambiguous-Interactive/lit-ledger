import { describe, it, expect, vi, afterEach } from "vitest";
import { render, cleanup, fireEvent } from "@testing-library/react";

import FileUploadButton from "../FileUploadButton";
import { buttonVariants } from "../button";

afterEach(() => {
  cleanup();
});

describe("FileUploadButton", () => {
  it("fires onFileSelected when the user picks a file", () => {
    const onFileSelected = vi.fn();
    const { container } = render(
      <FileUploadButton onFileSelected={onFileSelected}>
        Upload
      </FileUploadButton>,
    );
    const input = container.querySelector(
      'input[type="file"]',
    ) as HTMLInputElement;
    expect(input).not.toBeNull();
    const file = new File(["payload"], "sample.txt", { type: "text/plain" });
    fireEvent.change(input, { target: { files: [file] } });
    expect(onFileSelected).toHaveBeenCalledTimes(1);
    expect(onFileSelected.mock.calls[0][0]).toBe(file);
  });

  it("does not invoke onFileSelected when disabled", () => {
    const onFileSelected = vi.fn();
    const { container } = render(
      <FileUploadButton onFileSelected={onFileSelected} disabled>
        Upload
      </FileUploadButton>,
    );
    const input = container.querySelector(
      'input[type="file"]',
    ) as HTMLInputElement;
    expect(input.disabled).toBe(true);
    // Even if a change event fires (simulated), the handler must no-op
    // because the component reads the disabled prop.
    const file = new File(["payload"], "x.txt");
    fireEvent.change(input, { target: { files: [file] } });
    expect(onFileSelected).not.toHaveBeenCalled();
  });

  it("applies the Button variant/size classes so it matches <Button>", () => {
    const { container } = render(
      <FileUploadButton
        onFileSelected={() => {}}
        variant="outline"
        size="sm"
      >
        Upload
      </FileUploadButton>,
    );
    const label = container.querySelector("label");
    expect(label).not.toBeNull();
    const expected = buttonVariants({ variant: "outline", size: "sm" });
    // Every class produced by buttonVariants() should appear on the label.
    for (const cls of expected.split(/\s+/).filter(Boolean)) {
      expect(label?.className.split(/\s+/)).toContain(cls);
    }
  });

  // Regression for H6: the component MUST NOT accept an ariaLabel prop
  // that overrides the visible children for screen-reader users. Callers
  // add SR-only context via a `<span className="sr-only">` inside
  // children instead, keeping visible and SR labels consistent.
  it("does not set aria-label on the hidden input (visible children win)", () => {
    const { container } = render(
      <FileUploadButton onFileSelected={() => {}}>
        Import
        <span className="sr-only"> file for my-source</span>
      </FileUploadButton>,
    );
    const input = container.querySelector(
      'input[type="file"]',
    ) as HTMLInputElement;
    expect(input.getAttribute("aria-label")).toBeNull();
    // The SR-only text is rendered so AT announces the full phrase via
    // the <label>'s accessible name computation.
    expect(container.textContent).toContain("Import");
    expect(container.textContent).toContain("file for my-source");
  });
});
