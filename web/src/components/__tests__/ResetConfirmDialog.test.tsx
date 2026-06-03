import { describe, it, expect, vi } from "vitest";
import { useState } from "react";

import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import { ResetConfirmDialog } from "@/components/ResetConfirmDialog";
import type { Setting } from "@/lib/settings-registry";
import { requireElement } from "@/test/dom-assertions";

// -----------------------------------------------------------------------------
// ResetConfirmDialog vitest coverage — Fix 4 (credentials persist by default).
//
// The dialog is now fully controlled: the parent owns `includeSecrets`
// AND filters `keysToReset` by the same flag. These tests model that
// arrangement with a small `<Harness>` that mirrors the parent-side
// filter so we can exercise the round-trip (toggle → list reflows →
// confirm payload matches).
// -----------------------------------------------------------------------------

function makeSetting(overrides: Partial<Setting> & { key: string }): Setting {
  const { key, ...rest } = overrides;
  return {
    key,
    kind: "string",
    group: "Test",
    label: key,
    description: "",
    default: "",
    required: false,
    wizardStep: "",
    options: [],
    surfaced: true,
    resetable: true,
    sensitivity: "public",
    ...rest,
  };
}

interface HarnessProps {
  rows: ReadonlyArray<{ setting: Setting; currentValue: string | null }>;
  onConfirm: (includeSecrets: boolean, keys: string[]) => void;
}

function Harness({ rows, onConfirm }: HarnessProps) {
  const [open, setOpen] = useState(true);
  const [includeSecrets, setIncludeSecrets] = useState(false);
  const filtered = rows.filter(
    ({ setting }) => includeSecrets || setting.sensitivity === "public",
  );
  return (
    <ResetConfirmDialog
      open={open}
      onClose={() => setOpen(false)}
      onConfirm={(flag) =>
        onConfirm(
          flag,
          filtered.map((r) => r.setting.key),
        )
      }
      keysToReset={filtered}
      includeSecrets={includeSecrets}
      onIncludeSecretsChange={setIncludeSecrets}
    />
  );
}

describe("ResetConfirmDialog (Fix 4 — credentials persist by default)", () => {
  it("hides credential rows by default and shows them after opting in", async () => {
    const user = userEvent.setup();
    const publicSetting = makeSetting({
      key: "calibre_enabled",
      sensitivity: "public",
      default: "true",
    });
    const credentialSetting = makeSetting({
      key: "google_books_api_key",
      label: "Google Books API key",
      sensitivity: "redactInList",
      default: "",
    });

    renderWithProviders(
      <Harness
        rows={[
          { setting: publicSetting, currentValue: "false" },
          { setting: credentialSetting, currentValue: "user-api-key" },
        ]}
        onConfirm={() => undefined}
      />,
    );

    // Initial render: credential row is filtered out.
    expect(screen.queryByText(/will revert/i)).toBeInTheDocument();
    expect(screen.getByTestId("reset-confirm-dialog")).toBeInTheDocument();
    expect(screen.queryByText(/1 setting will revert/i)).toBeInTheDocument();
    expect(screen.queryByText("Google Books API key")).not.toBeInTheDocument();
    expect(
      document.querySelector('[data-setting-key="google_books_api_key"]'),
    ).toBeNull();

    // Confirm button label reflects count = 1.
    expect(
      screen.getByRole("button", { name: /reset 1 setting/i }),
    ).toBeInTheDocument();

    // Toggle the credential opt-in.
    await user.click(screen.getByLabelText(/Also wipe credentials/i));

    // Now both rows render and the count is 2.
    expect(screen.getByText("Google Books API key")).toBeInTheDocument();
    expect(
      document.querySelector('[data-setting-key="google_books_api_key"]'),
    ).not.toBeNull();
    expect(screen.getByText(/2 settings will revert/i)).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /reset 2 settings/i }),
    ).toBeInTheDocument();

    // Toggle back off — the credential row disappears again.
    await user.click(screen.getByLabelText(/Also wipe credentials/i));
    expect(screen.queryByText("Google Books API key")).not.toBeInTheDocument();
    expect(
      document.querySelector('[data-setting-key="google_books_api_key"]'),
    ).toBeNull();
    expect(screen.getByText(/1 setting will revert/i)).toBeInTheDocument();
  });

  it("forwards includeSecrets=false and omits credential keys when confirmed unchecked", async () => {
    const user = userEvent.setup();
    const publicSetting = makeSetting({
      key: "calibre_enabled",
      sensitivity: "public",
      default: "true",
    });
    const credentialSetting = makeSetting({
      key: "google_books_api_key",
      label: "Google Books API key",
      sensitivity: "redactInList",
      default: "",
    });

    const onConfirm = vi.fn();

    renderWithProviders(
      <Harness
        rows={[
          { setting: publicSetting, currentValue: "false" },
          { setting: credentialSetting, currentValue: "user-api-key" },
        ]}
        onConfirm={onConfirm}
      />,
    );

    await user.click(screen.getByRole("button", { name: /reset 1 setting/i }));

    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onConfirm).toHaveBeenCalledWith(false, ["calibre_enabled"]);
  });

  it("forwards includeSecrets=true and includes credential keys when confirmed checked", async () => {
    const user = userEvent.setup();
    const publicSetting = makeSetting({
      key: "calibre_enabled",
      sensitivity: "public",
      default: "true",
    });
    const credentialSetting = makeSetting({
      key: "google_books_api_key",
      label: "Google Books API key",
      sensitivity: "redactInList",
      default: "",
    });

    const onConfirm = vi.fn();

    renderWithProviders(
      <Harness
        rows={[
          { setting: publicSetting, currentValue: "false" },
          { setting: credentialSetting, currentValue: "user-api-key" },
        ]}
        onConfirm={onConfirm}
      />,
    );

    await user.click(screen.getByLabelText(/Also wipe credentials/i));
    await user.click(screen.getByRole("button", { name: /reset 2 settings/i }));

    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onConfirm).toHaveBeenCalledWith(true, [
      "calibre_enabled",
      "google_books_api_key",
    ]);
  });

  it("renders an empty state and disables Confirm when no rows", () => {
    renderWithProviders(<Harness rows={[]} onConfirm={() => undefined} />);
    expect(
      screen.getByText(/No settings differ from their defaults/i),
    ).toBeInTheDocument();
    const confirm = requireElement(
      screen.queryByTestId("reset-confirm-confirm"),
      "reset confirmation button",
    ) as HTMLButtonElement;
    expect(confirm.disabled).toBe(true);
  });

  it("renders an inline errorMessage with role=alert when provided", () => {
    // Fix 4 / L2: a backend rejection (e.g. credential reset without
    // opt-in -> 400) is surfaced inline in the dialog. The Settings
    // page wires `resetMutation.error.message` into this prop on the
    // mutation's onError path.
    renderWithProviders(
      <ResetConfirmDialog
        open
        onClose={() => undefined}
        onConfirm={() => undefined}
        keysToReset={[]}
        includeSecrets={false}
        onIncludeSecretsChange={() => undefined}
        errorMessage="400: credentials require includeSecrets=true"
      />,
    );

    const error = screen.getByTestId("reset-confirm-error");
    expect(error).toBeInTheDocument();
    expect(error).toHaveAttribute("role", "alert");
    expect(error).toHaveTextContent(/credentials require includeSecrets=true/i);
  });
});

// -----------------------------------------------------------------------------
// Single-key mode (Fix 4 / S1) — per-field credential-reset confirmation.
//
// The same dialog component drives both the bulk "Reset all" surface
// AND the per-field reset surface; single-key mode is selected when the
// parent passes `singleSetting` instead of `keysToReset`. These tests
// pin the per-field branch independently of `Settings.tsx` so a
// future regression in `singleSetting` rendering surfaces here, not
// only via the integration test.
// -----------------------------------------------------------------------------

describe("ResetConfirmDialog — single-key mode (Fix 4 / S1)", () => {
  it("renders a single-row card with now / default values for the provided setting", () => {
    const setting = makeSetting({
      key: "google_books_api_key",
      label: "Google Books API key",
      sensitivity: "redactInList",
      default: "",
    });

    renderWithProviders(
      <ResetConfirmDialog
        open
        onClose={() => undefined}
        onConfirm={() => undefined}
        singleSetting={setting}
        singleCurrentValue="user-api-key"
        includeSecrets={false}
        onIncludeSecretsChange={() => undefined}
      />,
    );

    const card = screen.getByTestId("reset-confirm-single");
    expect(card).toBeInTheDocument();
    expect(card).toHaveAttribute("data-setting-key", "google_books_api_key");
    expect(card).toHaveTextContent("Google Books API key");
    expect(card).toHaveTextContent("now: user-api-key");
    expect(card).toHaveTextContent("default: (unset)");
  });

  it("shows the credential opt-in checkbox for a redactInList setting", () => {
    const setting = makeSetting({
      key: "google_books_api_key",
      label: "Google Books API key",
      sensitivity: "redactInList",
      default: "",
    });

    renderWithProviders(
      <ResetConfirmDialog
        open
        onClose={() => undefined}
        onConfirm={() => undefined}
        singleSetting={setting}
        singleCurrentValue="user-api-key"
        includeSecrets={false}
        onIncludeSecretsChange={() => undefined}
      />,
    );

    expect(screen.getByLabelText(/Also wipe credentials/i)).toBeInTheDocument();
  });

  it("shows the credential opt-in checkbox for a secret setting", () => {
    const setting = makeSetting({
      key: "smtp_password",
      label: "SMTP password",
      sensitivity: "secret",
      default: "",
    });

    renderWithProviders(
      <ResetConfirmDialog
        open
        onClose={() => undefined}
        onConfirm={() => undefined}
        singleSetting={setting}
        singleCurrentValue="hunter2"
        includeSecrets={false}
        onIncludeSecretsChange={() => undefined}
      />,
    );

    expect(screen.getByLabelText(/Also wipe credentials/i)).toBeInTheDocument();
  });

  it("hides the credential opt-in checkbox for a public setting in single-key mode", () => {
    // Defensive lock-in: today the parent (`Settings.tsx`) short-
    // circuits and never opens the dialog for a public per-field
    // reset (those reset immediately). If a future change ever
    // routes a public single-key reset through this dialog, the
    // checkbox MUST stay hidden — opting into "wipe credentials"
    // for a non-credential is meaningless and would mislead the
    // user.
    const setting = makeSetting({
      key: "calibre_enabled",
      label: "Calibre enabled",
      sensitivity: "public",
      default: "true",
    });

    renderWithProviders(
      <ResetConfirmDialog
        open
        onClose={() => undefined}
        onConfirm={() => undefined}
        singleSetting={setting}
        singleCurrentValue="false"
        includeSecrets={false}
        onIncludeSecretsChange={() => undefined}
      />,
    );

    expect(
      screen.queryByLabelText(/Also wipe credentials/i),
    ).not.toBeInTheDocument();
  });

  it("toggling the checkbox + Confirm fires onConfirm with includeSecrets=true", async () => {
    const user = userEvent.setup();
    const setting = makeSetting({
      key: "google_books_api_key",
      label: "Google Books API key",
      sensitivity: "redactInList",
      default: "",
    });

    function ControlledHarness({
      onConfirm,
    }: {
      onConfirm: (flag: boolean) => void;
    }) {
      const [includeSecrets, setIncludeSecrets] = useState(false);
      return (
        <ResetConfirmDialog
          open
          onClose={() => undefined}
          onConfirm={onConfirm}
          singleSetting={setting}
          singleCurrentValue="user-api-key"
          includeSecrets={includeSecrets}
          onIncludeSecretsChange={setIncludeSecrets}
        />
      );
    }

    const onConfirm = vi.fn();
    renderWithProviders(<ControlledHarness onConfirm={onConfirm} />);

    await user.click(screen.getByLabelText(/Also wipe credentials/i));
    await user.click(screen.getByRole("button", { name: /^reset$/i }));

    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onConfirm).toHaveBeenCalledWith(true);
  });

  it("Confirm without checking the box fires onConfirm with includeSecrets=false", async () => {
    const user = userEvent.setup();
    const setting = makeSetting({
      key: "google_books_api_key",
      label: "Google Books API key",
      sensitivity: "redactInList",
      default: "",
    });

    const onConfirm = vi.fn();
    renderWithProviders(
      <ResetConfirmDialog
        open
        onClose={() => undefined}
        onConfirm={onConfirm}
        singleSetting={setting}
        singleCurrentValue="user-api-key"
        includeSecrets={false}
        onIncludeSecretsChange={() => undefined}
      />,
    );

    await user.click(screen.getByRole("button", { name: /^reset$/i }));

    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onConfirm).toHaveBeenCalledWith(false);
  });

  it("does not render the empty-state copy in single-key mode", () => {
    // Empty-state ("No settings differ from their defaults") is a
    // multi-key concept; single-key mode always has its single
    // setting to render and must not surface the multi-key copy.
    const setting = makeSetting({
      key: "google_books_api_key",
      label: "Google Books API key",
      sensitivity: "redactInList",
      default: "",
    });

    renderWithProviders(
      <ResetConfirmDialog
        open
        onClose={() => undefined}
        onConfirm={() => undefined}
        singleSetting={setting}
        singleCurrentValue="user-api-key"
        includeSecrets={false}
        onIncludeSecretsChange={() => undefined}
      />,
    );

    expect(
      screen.queryByText(/No settings differ from their defaults/i),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText(/Only credentials have drifted from defaults/i),
    ).not.toBeInTheDocument();
  });
});
