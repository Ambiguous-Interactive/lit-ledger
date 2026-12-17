import { describe, it, expect, beforeEach } from "vitest";
import { http, HttpResponse } from "msw/http";

import {
  renderWithProviders,
  screen,
  userEvent,
  waitFor,
} from "@/test/test-utils";
import { server } from "@/test/msw-server";
import Settings from "@/pages/Settings";
import { REGISTRY_BY_KEY } from "@/lib/settings-registry";

// -----------------------------------------------------------------------------
// Settings → Reset-to-defaults dialog parent-state test (Fix 4).
//
// Verifies that the parent's `keysToReset` filter listens to the
// dialog's credential opt-in checkbox: a populated SensRedactInList
// API key MUST NOT appear in the dialog's list (or count) until the
// user explicitly checks "Also wipe credentials". This test is the
// regression fence against the original "dialog lies about scope" bug
// where the Google Books API key was silently in the reset payload.
// -----------------------------------------------------------------------------

describe("Settings — reset-to-defaults dialog (Fix 4)", () => {
  beforeEach(() => {
    // Pick a known SensRedactInList registry key; sanity-check the
    // fixture against the generated TS mirror so a future registry
    // change forces the test to be updated alongside the schema.
    const credential = REGISTRY_BY_KEY["google_books_api_key"];
    if (!credential) {
      throw new Error(
        "fixture assumes google_books_api_key is registered; update the test if it has been renamed",
      );
    }
    if (credential.sensitivity !== "redactInList") {
      throw new Error(
        `fixture assumes google_books_api_key is SensRedactInList; got ${credential.sensitivity}`,
      );
    }

    // Pre-populate the config snapshot with a non-default credential
    // value AND a non-default public value so the dialog has something
    // to render in BOTH halves of the gate.
    server.use(
      http.get("/api/config", () =>
        HttpResponse.json({
          data: [
            // calibre_enabled defaults to "true" in the registry; flip
            // it to "false" so the public-row count starts at 1.
            { key: "calibre_enabled", value: "false" },
            // SensRedactInList credential drift: real value beneath
            // the redaction would normally be a "***" via /api/config
            // GET, but the dialog filters on registry sensitivity, not
            // the live value, so any non-default token works here.
            { key: "google_books_api_key", value: "user-api-key-***" },
          ],
          meta: { total: 2, limit: 20, offset: 0 },
        }),
      ),
    );
  });

  it("hides credential rows by default; checkbox toggles them in", async () => {
    const user = userEvent.setup();
    renderWithProviders(<Settings />);

    // Wait for the page to load + the reset button to enable.
    const openBtn = await screen.findByTestId("settings-reset-all");
    await waitFor(() => {
      expect((openBtn as HTMLButtonElement).disabled).toBe(false);
    });
    await user.click(openBtn);

    // Dialog opens; credential row is filtered out and count is 1.
    const dialog = await screen.findByTestId("reset-confirm-dialog");
    expect(dialog).toBeInTheDocument();
    expect(screen.getByText(/1 setting will revert/i)).toBeInTheDocument();
    expect(screen.queryByText("google_books_api_key")).not.toBeInTheDocument();
    expect(screen.getByText("calibre_enabled")).toBeInTheDocument();

    // Toggle the credential opt-in.
    await user.click(screen.getByLabelText(/Also wipe credentials/i));

    // Credential row appears; count becomes 2.
    await waitFor(() => {
      expect(screen.getByText("google_books_api_key")).toBeInTheDocument();
    });
    expect(screen.getByText(/2 settings will revert/i)).toBeInTheDocument();

    // Toggle off again — credential row disappears.
    await user.click(screen.getByLabelText(/Also wipe credentials/i));
    await waitFor(() => {
      expect(
        screen.queryByText("google_books_api_key"),
      ).not.toBeInTheDocument();
    });
    expect(screen.getByText(/1 setting will revert/i)).toBeInTheDocument();
  });

  it("surfaces a backend rejection inline (L2 — onError handler)", async () => {
    // Drive the credential-only path so Confirm fires with an empty
    // `keys` payload AND `includeSecrets=false`. Backend returns 400
    // because the user attempted a credential reset without the
    // opt-in (the parent's filter normally blocks this; this test
    // simulates the worst-case where backend sees an explicit
    // credential key in `keys` without the flag — same wire-format
    // gate enforced by `TestConfigResetAll_ExplicitCredentialWithoutOptInReturns400`
    // in `internal/api/config_reset_test.go`). The previous behavior
    // swallowed the error silently; now it must render inline.
    server.use(
      http.post("/api/config/reset", () =>
        HttpResponse.json(
          {
            error: {
              code: "BAD_REQUEST",
              message:
                "credential reset requires includeSecrets=true (google_books_api_key)",
            },
          },
          { status: 400 },
        ),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(<Settings />);

    const openBtn = await screen.findByTestId("settings-reset-all");
    await waitFor(() => {
      expect((openBtn as HTMLButtonElement).disabled).toBe(false);
    });
    await user.click(openBtn);

    await screen.findByTestId("reset-confirm-dialog");
    await user.click(screen.getByTestId("reset-confirm-confirm"));

    // The dialog stays open and the error is visible to the user.
    const error = await screen.findByTestId("reset-confirm-error");
    expect(error).toHaveAttribute("role", "alert");
    expect(error).toHaveTextContent(
      /credential reset requires includeSecrets=true/i,
    );
  });

  it("clears includeSecrets after a successful bulk reset (L1 — no carryover)", async () => {
    // L1: a successful bulk reset that included credentials must NOT
    // carry the opt-in flag forward to the next dialog open. The
    // mutation's onSuccess clears the parent state so the next
    // dialog opens with the checkbox unchecked.
    server.use(http.post("/api/config/reset", () => HttpResponse.json({})));

    const user = userEvent.setup();
    renderWithProviders(<Settings />);

    // First open: opt in, confirm, dialog closes on success.
    const openBtn = await screen.findByTestId("settings-reset-all");
    await waitFor(() => {
      expect((openBtn as HTMLButtonElement).disabled).toBe(false);
    });
    await user.click(openBtn);
    await screen.findByTestId("reset-confirm-dialog");
    await user.click(screen.getByLabelText(/Also wipe credentials/i));
    // Confirm with both rows visible (count=2).
    await user.click(screen.getByTestId("reset-confirm-confirm"));

    // Dialog closes on success.
    await waitFor(() => {
      expect(
        screen.queryByTestId("reset-confirm-dialog"),
      ).not.toBeInTheDocument();
    });

    // Second open: checkbox must be unchecked again — credential row
    // hidden, count back to 1.
    await waitFor(() => {
      expect((openBtn as HTMLButtonElement).disabled).toBe(false);
    });
    await user.click(openBtn);
    await screen.findByTestId("reset-confirm-dialog");
    const checkbox = screen.getByLabelText(
      /Also wipe credentials/i,
    ) as HTMLInputElement;
    // shadcn Checkbox uses aria-checked; both `checked` and the data
    // attribute reflect the unchecked baseline.
    expect(checkbox.getAttribute("aria-checked")).not.toBe("true");
    expect(screen.queryByText("google_books_api_key")).not.toBeInTheDocument();
  });

  it("button label and disabled state reflect drift, not the credential filter", async () => {
    // With ONLY a credential drifted, the open button must remain
    // enabled so the user can discover the opt-in checkbox.
    server.use(
      http.get("/api/config", () =>
        HttpResponse.json({
          data: [{ key: "google_books_api_key", value: "user-api-key" }],
          meta: { total: 1, limit: 20, offset: 0 },
        }),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(<Settings />);

    const openBtn = await screen.findByTestId("settings-reset-all");
    await waitFor(() => {
      expect((openBtn as HTMLButtonElement).disabled).toBe(false);
    });

    await user.click(openBtn);
    await screen.findByTestId("reset-confirm-dialog");

    // Initial render: count is 0 (credential excluded by default), but
    // the empty state MUST be context-aware — it must coach the user
    // toward the opt-in checkbox rather than falsely claim there is
    // nothing to reset (S3).
    expect(
      screen.getByText(/Only credentials have drifted from defaults/i),
    ).toBeInTheDocument();
    expect(
      screen.queryByText(/No settings differ from their defaults/i),
    ).not.toBeInTheDocument();

    // Opt in → row appears.
    await user.click(screen.getByLabelText(/Also wipe credentials/i));
    await waitFor(() => {
      expect(screen.getByText("google_books_api_key")).toBeInTheDocument();
    });
    expect(screen.getByText(/1 setting will revert/i)).toBeInTheDocument();
  });
});
