import { describe, it, expect, vi, afterEach } from "vitest";
import { render, cleanup, fireEvent } from "@testing-library/react";

import FileUploadButton from "../FileUploadButton";
import { Button } from "../button";
import { requireElement } from "@/test/dom-assertions";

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
    const input = requireElement(
      container.querySelector('input[type="file"]'),
      "file input",
    ) as HTMLInputElement;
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
    const input = requireElement(
      container.querySelector('input[type="file"]'),
      "disabled file input",
    ) as HTMLInputElement;
    expect(input.disabled).toBe(true);
    // Even if a change event fires (simulated), the handler must no-op
    // because the component reads the disabled prop.
    const file = new File(["payload"], "x.txt");
    fireEvent.change(input, { target: { files: [file] } });
    expect(onFileSelected).not.toHaveBeenCalled();
  });

  it.each([
    { variant: undefined, size: undefined },
    { variant: "outline", size: "sm" },
    { variant: "ghost", size: "icon" },
  ] as const)(
    "applies the same classes as <Button> for variant=$variant size=$size",
    ({ variant, size }) => {
      const { container } = render(
        <div>
          <Button variant={variant} size={size}>
            Button
          </Button>
          <FileUploadButton
            onFileSelected={() => {}}
            variant={variant}
            size={size}
          >
            Upload
          </FileUploadButton>
        </div>,
      );
      const button = requireElement(
        container.querySelector("button"),
        "button",
      );
      const label = requireElement(
        container.querySelector("label"),
        "upload label",
      );
      expect(label.className).toBe(button.className);
    },
  );

  it("merges caller className in the same order as <Button>", () => {
    const { container } = render(
      <div>
        <Button variant="outline" size="sm" className="h-12 px-8 text-lg">
          Button
        </Button>
        <FileUploadButton
          onFileSelected={() => {}}
          variant="outline"
          size="sm"
          className="h-12 px-8 text-lg"
        >
          Upload
        </FileUploadButton>
      </div>,
    );
    const button = requireElement(container.querySelector("button"), "button");
    const label = requireElement(
      container.querySelector("label"),
      "upload label",
    );
    expect(label.className).toBe(button.className);
    expect(label.className.split(/\s+/)).toEqual(
      expect.arrayContaining(["h-12", "px-8", "text-lg"]),
    );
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
    const input = requireElement(
      container.querySelector('input[type="file"]'),
      "file input",
    ) as HTMLInputElement;
    expect(input.getAttribute("aria-label")).toBeNull();
    // The SR-only text is rendered so AT announces the full phrase via
    // the <label>'s accessible name computation.
    expect(container.textContent).toContain("Import");
    expect(container.textContent).toContain("file for my-source");
  });
});
