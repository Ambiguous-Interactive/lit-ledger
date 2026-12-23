/**
 * FileUploadButton is the sanctioned button primitive for triggering a
 * `<input type="file">` upload. It renders a `<label>` styled through
 * `buttonVariants()` so the visual contract matches `<Button>` exactly
 * (variant, size, hover, focus, disabled opacity). Using this component
 * — rather than an ad-hoc `<span className="...rounded-md border...">`
 * wrapping an input — is enforced by the `lit-ledger/no-ad-hoc-button`
 * ESLint rule. See .llm/skills/ui-button-primitives/SKILL.md.
 *
 * Accessibility: the `<label>` announces via its visible `children` to
 * screen readers just like a sighted user sees. There is intentionally
 * NO `ariaLabel` prop — setting `aria-label` on the hidden `<input>`
 * silently overrode the visible text for AT users, which meant sighted
 * and SR users got different button labels and keyboard-only reviewers
 * couldn't catch the drift. Callers that need additional SR-only
 * context should include it inside `children` via `<span className="sr-only">…</span>`.
 */
import * as React from "react";

import { cn } from "@/lib/utils";

import { buttonVariants, type ButtonProps } from "./button";

interface FileUploadButtonProps {
  accept?: string;
  onFileSelected: (file: File) => void;
  disabled?: boolean;
  variant?: ButtonProps["variant"];
  size?: ButtonProps["size"];
  className?: string;
  children: React.ReactNode;
}

const FileUploadButton = React.forwardRef<
  HTMLInputElement,
  FileUploadButtonProps
>(function FileUploadButton(
  {
    accept,
    onFileSelected,
    disabled = false,
    variant,
    size,
    className,
    children,
  },
  ref,
) {
  function handleChange(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    // Always clear the input so selecting the same file twice in a row still
    // fires `onChange`. This matters when an upload failed and the user
    // retries with the same file.
    event.target.value = "";
    if (!file) return;
    if (disabled) return;
    onFileSelected(file);
  }

  return (
    <label
      className={cn(
        buttonVariants({ variant, size }),
        disabled && "pointer-events-none opacity-50",
        className,
      )}
      aria-disabled={disabled || undefined}
    >
      <input
        ref={ref}
        type="file"
        className="sr-only"
        accept={accept}
        disabled={disabled}
        onChange={handleChange}
      />
      {children}
    </label>
  );
});

export default FileUploadButton;
export { FileUploadButton };
export type { FileUploadButtonProps };
