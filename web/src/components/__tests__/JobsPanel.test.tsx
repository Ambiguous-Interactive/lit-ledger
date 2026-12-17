import { describe, expect, it, vi } from "vitest";

import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import JobsPanel from "@/components/JobsPanel";
import type { ActivityEntry } from "@/lib/activity-api";

function entry(overrides: Partial<ActivityEntry> = {}): ActivityEntry {
  return {
    type: "enrichment_job",
    id: "1",
    title: "Enrichment job #1",
    status: "running",
    progress: 0.4,
    startedAt: "2026-04-26T00:00:00Z",
    ...overrides,
  };
}

describe("JobsPanel", () => {
  it("renders the empty state when no entries are present", () => {
    renderWithProviders(<JobsPanel entries={[]} />);
    expect(screen.getByTestId("jobs-panel-empty")).toHaveTextContent(
      /No active jobs right now/i,
    );
  });

  it("renders the loading state while entries are still loading", () => {
    renderWithProviders(<JobsPanel entries={[]} isLoading />);
    expect(screen.getByText(/Loading activity/i)).toBeInTheDocument();
  });

  it("renders the error state when isError is set", () => {
    renderWithProviders(<JobsPanel entries={[]} isError />);
    expect(screen.getByRole("alert")).toHaveTextContent(
      /Couldn't load activity/i,
    );
  });

  it("renders one row per entry with status badge + progress bar", () => {
    renderWithProviders(
      <JobsPanel
        entries={[
          entry(),
          entry({
            type: "calibre_sync",
            id: "5",
            title: "Calibre sync: Books",
            status: "queued",
            progress: 0,
          }),
        ]}
      />,
    );
    expect(screen.getAllByTestId("jobs-panel-row")).toHaveLength(2);
    expect(screen.getByText("Enrichment job #1")).toBeInTheDocument();
    expect(screen.getByText("Calibre sync: Books")).toBeInTheDocument();
    expect(screen.getByText(/^running$/i)).toHaveAccessibleName(
      "Enrichment job #1 status running (Enrichment 1)",
    );
    expect(screen.getByText(/^queued$/i)).toHaveAccessibleName(
      "Calibre sync: Books status queued (Calibre sync 5)",
    );
    // Progress percentage rounds 0.4 → 40%.
    const pcts = screen.getAllByTestId("jobs-panel-row-pct");
    expect(pcts[0]).toHaveTextContent("40%");
    expect(pcts[1]).toHaveTextContent("0%");
  });

  it("disambiguates duplicate-title status badges with activity keys", () => {
    renderWithProviders(
      <JobsPanel
        entries={[
          entry({
            type: "calibre_sync",
            id: "5",
            title: "Calibre sync: Books",
            status: "running",
          }),
          entry({
            type: "calibre_sync",
            id: "9",
            title: "Calibre sync: Books",
            status: "running",
          }),
        ]}
      />,
    );

    expect(
      screen.getByLabelText(
        "Calibre sync: Books status running (Calibre sync 5)",
      ),
    ).toHaveTextContent("running");
    expect(
      screen.getByLabelText(
        "Calibre sync: Books status running (Calibre sync 9)",
      ),
    ).toHaveTextContent("running");
  });

  it("encodes percent into aria-valuenow and clamps progress out of range", () => {
    renderWithProviders(<JobsPanel entries={[entry({ progress: 1.5 })]} />);
    const bar = screen.getByRole("progressbar");
    expect(bar).toHaveAttribute("aria-valuenow", "100");
    expect(bar).toHaveAttribute("aria-valuemin", "0");
    expect(bar).toHaveAttribute("aria-valuemax", "100");
  });

  it("uses indeterminate progress semantics for non-finite progress", () => {
    renderWithProviders(<JobsPanel entries={[entry({ progress: NaN })]} />);
    expect(
      screen.getByRole("progressbar", {
        name: "Enrichment job #1 progress",
      }),
    ).not.toHaveAttribute("aria-valuenow");
    expect(screen.getByTestId("jobs-panel-row-pct")).toHaveTextContent("—");
  });

  it("calls onCancel only for cancelable types in active statuses", async () => {
    const onCancel = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(
      <JobsPanel
        entries={[
          entry({ id: "1", status: "running" }),
          // dep entries should never render a cancel control even when
          // a handler is wired.
          entry({
            type: "dep",
            id: "calibre",
            title: "Calibre dep",
            status: "running",
          }),
          // terminal enrichment also hides cancel.
          entry({ id: "2", status: "completed" }),
        ]}
        onCancel={onCancel}
      />,
    );
    const cancelButtons = screen.getAllByRole("button", { name: /^Cancel/ });
    expect(cancelButtons).toHaveLength(1);
    await user.click(cancelButtons[0]);
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onCancel.mock.calls[0][0].id).toBe("1");
  });

  it("respects the compact prop without dropping the row testid", () => {
    renderWithProviders(<JobsPanel entries={[entry()]} compact />);
    expect(screen.getByTestId("jobs-panel-row")).toBeInTheDocument();
  });

  it("links each row to /activity/:kind/:id for drill-down", () => {
    renderWithProviders(
      <JobsPanel
        entries={[
          entry({ type: "enrichment_job", id: "42" }),
          entry({ type: "calibre_sync", id: "7", title: "Sync" }),
        ]}
      />,
    );
    const links = screen.getAllByTestId("jobs-panel-row-link");
    expect(links).toHaveLength(2);
    expect(links[0]).toHaveAttribute("href", "/activity/enrichment_job/42");
    expect(links[1]).toHaveAttribute("href", "/activity/calibre_sync/7");
  });

  it("surfaces dependency diagnostics from activity detail", () => {
    renderWithProviders(
      <JobsPanel
        entries={[
          entry({
            type: "dep",
            id: "ollama",
            title: "Dependency: ollama",
            status: "pulling",
            detail: {
              diagnostic:
                "supervisor ensure started; image pull/create/start may take up to 5m0s",
            },
          }),
        ]}
      />,
    );

    expect(screen.getByTestId("jobs-panel-row-diagnostic")).toHaveTextContent(
      /image pull\/create\/start/i,
    );
  });
});
