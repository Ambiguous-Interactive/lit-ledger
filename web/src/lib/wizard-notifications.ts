// Wizard-scoped notifications that persist across step unmounts.
//
// The Calibre step can dispatch a warning about a failed background sync
// right before the step unmounts when the user advances. A local useState
// warning in the CalibreStep component would be torn down with the step.
// This helper persists the message in sessionStorage (plus a custom DOM
// event so listeners on the current page can react immediately) so the
// user still sees the warning on the next wizard step (including the
// Complete step) rather than losing it to unmount.
//
// Scope: the WizardWarningBanner consumer is mounted only inside
// SetupWizard, so warnings are surfaced while the wizard is on screen. If
// the user closes the wizard before the banner has drained the queue,
// remaining entries stay in sessionStorage for the next wizard visit —
// they are NOT replayed on the Dashboard or elsewhere in the app shell.
//
// This is intentionally narrow: it is NOT the app-wide NotificationCenter
// (server-backed). It is a transient client-only UI surface bounded to the
// wizard flow.
//
// Re-entrance safety
// ------------------
// Only `pushWizardWarning` emits the `litLedger:wizard-warning` event —
// `consumeWizardWarnings` is a read-and-clear that does NOT dispatch.
// Draining the queue produces no new state for other listeners to observe,
// and dispatching from the read path is what caused the original
// "Maximum call stack size exceeded" regression: a listener that
// consumed in response to the event would re-enter itself via the
// dispatch inside consume.
//
// As a defence in depth, `pushWizardWarning` sets a module-level
// `dispatching` flag across its own dispatchEvent call so any future
// caller that (incorrectly) invokes `pushWizardWarning` from inside a
// listener is skipped at the dispatch step rather than recursing. The
// storage write is still performed, so the "skipped" warning is observed
// on the next read — correctness is preserved without the synchronous
// re-entry.
//
// Scope of the guard: it protects ONLY against synchronous re-entrance
// within a single dispatchEvent call stack. A listener that defers its
// nested push via queueMicrotask / setTimeout / Promise.then will run
// after the guard has already been cleared in the outer finally, so
// asynchronous recursion IS still possible — but each iteration gets
// event-loop breathing room, so it cannot blow the stack the way the
// original synchronous dispatch-from-consume did.

const STORAGE_KEY = "litLedger.wizardWarnings";
const EVENT_NAME = "litLedger:wizard-warning";

export interface WizardWarning {
  id: string;
  message: string;
  // Epoch milliseconds at which the warning was emitted.
  at: number;
}

// Module-local re-entrance guard. True while pushWizardWarning is in the
// middle of dispatching the DOM event. Any nested pushWizardWarning call
// from inside a listener sees dispatching=true and skips its own
// dispatchEvent, breaking infinite recursion chains.
let dispatching = false;

function read(): WizardWarning[] {
  if (typeof sessionStorage === "undefined") {
    return [];
  }
  const raw = sessionStorage.getItem(STORAGE_KEY);
  if (!raw) {
    return [];
  }
  try {
    const parsed = JSON.parse(raw) as unknown;
    if (!Array.isArray(parsed)) {
      return [];
    }
    return parsed.filter(
      (x): x is WizardWarning =>
        typeof x === "object" &&
        x !== null &&
        typeof (x as WizardWarning).id === "string" &&
        typeof (x as WizardWarning).message === "string" &&
        typeof (x as WizardWarning).at === "number",
    );
  } catch {
    return [];
  }
}

function write(warnings: WizardWarning[]): void {
  if (typeof sessionStorage === "undefined") {
    return;
  }
  sessionStorage.setItem(STORAGE_KEY, JSON.stringify(warnings));
}

/**
 * pushWizardWarning appends a warning to the wizard notification queue.
 * Same-id messages are deduped (latest wins).
 */
export function pushWizardWarning(id: string, message: string): void {
  const existing = read().filter((w) => w.id !== id);
  existing.push({ id, message, at: Date.now() });
  try {
    write(existing);
  } catch {
    // sessionStorage quota / access exceptions must not propagate out of
    // a push: the caller treats this as fire-and-forget UI noise. The
    // warning is simply not persisted and will not surface on a later
    // consume — better than crashing the UI thread on quota pressure.
  }
  if (typeof window === "undefined") {
    return;
  }
  // Re-entrance guard: if a listener triggers pushWizardWarning during
  // its own handler, we have already persisted the value. Skip the nested
  // dispatch rather than recursing; the listener will see the new value
  // on its next natural read (e.g. the next real push from outside the
  // listener).
  if (dispatching) {
    if (import.meta.env.DEV) {
      console.warn(
        "[wizard-notifications] pushWizardWarning called during dispatch; " +
          "nested event suppressed. This usually means a listener called " +
          "pushWizardWarning synchronously. id=%s",
        id,
      );
    }
    return;
  }
  dispatching = true;
  try {
    window.dispatchEvent(new CustomEvent(EVENT_NAME));
  } finally {
    dispatching = false;
  }
}

/**
 * consumeWizardWarnings returns all pending wizard warnings and clears the
 * queue. Callers should render the returned messages exactly once.
 *
 * This function intentionally does NOT dispatch the
 * `litLedger:wizard-warning` event. Dispatching from a drain path caused
 * infinite recursion when listeners consumed in response to the event
 * (the consume re-dispatched, re-entering the listener, ad infinitum).
 * Draining produces no state worth notifying other listeners about — the
 * only publish event is a new push.
 */
export function consumeWizardWarnings(): WizardWarning[] {
  const all = read();
  try {
    write([]);
  } catch {
    // sessionStorage quota or access errors — swallow so the caller
    // still receives the drained list. Remaining entries may re-appear
    // on next read, which is the safe behavior.
  }
  return all;
}

/** subscribeToWizardWarnings registers a listener fired whenever the queue changes. */
export function subscribeToWizardWarnings(listener: () => void): () => void {
  if (typeof window === "undefined") {
    return () => {};
  }
  window.addEventListener(EVENT_NAME, listener);
  return () => window.removeEventListener(EVENT_NAME, listener);
}
