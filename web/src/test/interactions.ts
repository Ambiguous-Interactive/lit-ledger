/**
 * Resilient user-interaction helpers for React Testing Library + userEvent.
 *
 * These exist to remove a whole CLASS of flaky-test failures that only
 * surface on slow CI runners (macOS / Windows). The pattern that breaks is:
 *
 *   await user.type(input, "value");
 *   await user.click(submitButton); // disabled={!value.trim()} → no-op race
 *
 * On a fast box, React flushes the controlled-input state update before the
 * click handler runs, so the submit button is already enabled and the click
 * dispatches. On a slow box the state update can lag: the button is still
 * `disabled` when the click lands, the click is a silent no-op, no request is
 * issued, and the test later asserts against a captured value that never
 * arrived. The fix is to never assume synchronous state — type, then WAIT for
 * the value to actually register; and before clicking a value-gated control,
 * WAIT for it to be enabled. That makes the test wait for the same condition
 * the user would (the form is ready) instead of racing it.
 *
 * Keep these intentionally tiny and dependency-free beyond RTL/userEvent so
 * they stay easy to reason about.
 */
import { waitFor } from "@testing-library/react";
import type { UserEvent } from "@testing-library/user-event";

type TextEntryElement = HTMLInputElement | HTMLTextAreaElement;
type ElementTarget = HTMLElement | (() => HTMLElement);
const DEFAULT_INTERACTION_SETTLE_TIMEOUT_MS = 5000;

function assertTextEntryElement(
  input: HTMLElement,
): asserts input is TextEntryElement {
  if (
    input instanceof HTMLInputElement ||
    input instanceof HTMLTextAreaElement
  ) {
    return;
  }
  const label =
    input.getAttribute("aria-label") ||
    input.getAttribute("name") ||
    input.id ||
    input.tagName.toLowerCase();
  throw new TypeError(
    `typeInto: expected an <input> or <textarea>, but received ${label}. ` +
      "Check the query used to locate the editable field.",
  );
}

function resolveTarget(target: ElementTarget): HTMLElement {
  return typeof target === "function" ? target() : target;
}

function currentElementFor(target: ElementTarget): HTMLElement {
  const element = resolveTarget(target);
  if (element.id) {
    const currentByID = element.ownerDocument.getElementById(element.id);
    if (currentByID instanceof HTMLElement) {
      return currentByID;
    }
  }
  const name = element.getAttribute("name");
  if (name) {
    const currentByName = Array.from(
      element.ownerDocument.getElementsByName(name),
    ).find(
      (candidate): candidate is HTMLElement => candidate instanceof HTMLElement,
    );
    if (currentByName) {
      return currentByName;
    }
  }
  return element;
}

function describeTarget(original: HTMLElement, current: HTMLElement): string {
  const label =
    current.getAttribute("aria-label") ||
    current.getAttribute("name") ||
    current.id ||
    current.tagName.toLowerCase();
  return [
    label,
    `originalConnected=${String(original.isConnected)}`,
    `currentConnected=${String(current.isConnected)}`,
    original === current ? "resolved=same-node" : "resolved=replaced-node",
  ].join(", ");
}

function isDisabled(control: HTMLElement): boolean {
  if (control.getAttribute("aria-disabled") === "true") {
    return true;
  }
  return control instanceof HTMLButtonElement && control.disabled;
}

function assertClickableControl(control: HTMLElement): void {
  if (
    control instanceof HTMLButtonElement ||
    control instanceof HTMLAnchorElement ||
    control.getAttribute("role") === "button"
  ) {
    return;
  }
  const label =
    control.getAttribute("aria-label") ||
    control.id ||
    control.tagName.toLowerCase();
  throw new TypeError(
    `clickWhenEnabled: expected a <button>, <a>, or role="button" control, but received ${label}. ` +
      "Check the query used to locate the clickable control.",
  );
}

/**
 * Types `text` into `input` and then waits until the input actually holds the
 * expected value before returning. Use this instead of a bare
 * `await user.type(...)` whenever a later step (clicking a value-gated submit
 * button, asserting a request body) depends on the typed text having flushed
 * into controlled state. Clears any existing value first so callers don't have
 * to remember the `clear`-then-`type` dance.
 *
 * IMPORTANT — transformed inputs: this waits for the input's DISPLAYED value to
 * settle. For plain pass-through text inputs the displayed value equals `text`.
 * For inputs that normalize/clamp/mask their value (e.g. `type="number"`,
 * `onChange={Number(e.target.value)}`, currency masks) the displayed value
 * differs from the raw keystrokes, so you MUST pass
 * `{ expectedValue: "<rendered value>" }`; omitting it makes the wait spin
 * until the timeout. For heavily transforming/clamping fields, prefer driving
 * them via `fireEvent.change` directly.
 *
 * Clearing is destructive: it removes any pre-filled content before typing, so
 * do not use it when a test means to APPEND to an existing value.
 *
 * @param user    the `userEvent.setup()` instance for the test
 * @param input   the input/textarea element to type into
 * @param text    the text to enter
 * @param options `expectedValue` overrides the value asserted afterwards for
 *                inputs whose displayed value differs from the typed text
 */
export async function typeInto(
  user: UserEvent,
  input: ElementTarget,
  text: string,
  options?: { expectedValue?: string },
): Promise<void> {
  const original = resolveTarget(input);
  assertTextEntryElement(original);

  const clearTarget = currentElementFor(input);
  assertTextEntryElement(clearTarget);
  await user.clear(clearTarget);

  const typeTarget = currentElementFor(input);
  assertTextEntryElement(typeTarget);
  await user.type(typeTarget, text);

  const expected = options?.expectedValue ?? text;
  await waitFor(
    () => {
      const current = currentElementFor(input);
      assertTextEntryElement(current);
      const actual = current.value;
      if (actual !== expected) {
        throw new Error(
          `typeInto: expected input value to be ${JSON.stringify(
            expected,
          )} but it is ${JSON.stringify(actual)} ` +
            `(${describeTarget(original, current)}). ` +
            "Either the controlled-state update has not flushed yet, or the " +
            "input transforms its value and you need to pass { expectedValue }.",
        );
      }
    },
    { timeout: DEFAULT_INTERACTION_SETTLE_TIMEOUT_MS },
  );
}

/**
 * Waits for `button` to become enabled, then clicks it. Use this instead of a
 * bare `await user.click(...)` whenever the button is gated on async state
 * (`disabled={!value.trim()}`, `disabled={mutation.isPending}`, a schema that
 * has to load first, etc.). Waiting for `enabled` makes the click deterministic
 * on slow runners where the enabling state update lands late — a bare click on
 * a still-disabled button is a silent no-op.
 *
 * @param user    the `userEvent.setup()` instance for the test
 * @param button  the button/link/role="button" control to click once enabled
 */
export async function clickWhenEnabled(
  user: UserEvent,
  button: ElementTarget,
): Promise<void> {
  const original = resolveTarget(button);
  assertClickableControl(original);
  await waitFor(
    () => {
      const current = currentElementFor(button);
      assertClickableControl(current);
      if (isDisabled(current)) {
        throw new Error(
          "clickWhenEnabled: control is still disabled. " +
            "The state that enables it has not settled yet " +
            `(${describeTarget(original, current)}).`,
        );
      }
    },
    { timeout: DEFAULT_INTERACTION_SETTLE_TIMEOUT_MS },
  );
  const clickTarget = currentElementFor(button);
  assertClickableControl(clickTarget);
  await user.click(clickTarget);
}
