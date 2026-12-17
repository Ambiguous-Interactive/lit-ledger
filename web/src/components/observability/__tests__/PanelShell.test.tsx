import { Fragment, type ReactNode } from "react";
import { describe, expect, it } from "vitest";

import { renderWithProviders, screen } from "@/test/test-utils";
import { PanelShell } from "@/components/observability/PanelShell";

function renderPanel(actions: ReactNode) {
  const { container } = renderWithProviders(
    <PanelShell title="Logs" state="ready" actions={actions}>
      <div>Panel body</div>
    </PanelShell>,
  );
  return container;
}

describe("PanelShell", () => {
  it.each([
    ["false", false],
    ["empty string", ""],
    ["empty array", []],
    ["empty iterable", new Set<ReactNode>()],
    ["empty fragment", <Fragment />],
  ])("does not render an empty actions wrapper for %s", (_name, actions) => {
    const container = renderPanel(actions);

    expect(screen.getByText("Panel body")).toBeInTheDocument();
    expect(container.querySelector('[data-panel-actions="true"]')).toBeNull();
  });

  it("keeps numeric zero actions renderable", () => {
    const container = renderPanel(0);

    expect(
      container.querySelector('[data-panel-actions="true"]'),
    ).toHaveTextContent("0");
  });
});
