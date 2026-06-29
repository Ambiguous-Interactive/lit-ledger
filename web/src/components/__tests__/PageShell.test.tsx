import { describe, expect, it } from "vitest";

import { render, screen } from "@testing-library/react";

import { PageShell } from "@/components/page-shell";

describe("PageShell", () => {
  it("renders the production page shell structure", () => {
    const { container } = render(
      <PageShell
        kind="dashboard"
        title="Dashboard"
        titleTestId="dashboard-title"
        eyebrow="Collection overview"
        description="Collection status"
        actions={<button type="button">Add Book</button>}
      >
        <div>Dashboard body</div>
      </PageShell>,
    );

    expect(screen.getByText("Dashboard body")).toBeInTheDocument();
    expect(screen.getByText("Collection overview")).toHaveClass("ll-eyebrow");
    expect(screen.getByRole("heading", { name: "Dashboard" })).toHaveClass(
      "ll-serif",
    );
    expect(screen.getByTestId("dashboard-title")).toHaveTextContent(
      "Dashboard",
    );
    expect(
      container.querySelector('[data-page-shell="dashboard"]'),
    ).toBeInTheDocument();
    expect(
      container.querySelector('[data-page-header="dashboard"]'),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Add Book" }),
    ).toBeInTheDocument();
  });

  it("does not render empty wrappers for non-rendering slots", () => {
    const { container, rerender } = render(
      <PageShell
        kind="minimal"
        title="Minimal"
        eyebrow=""
        description={false}
        actions={<>{[]}</>}
      >
        <div>Body</div>
      </PageShell>,
    );

    expect(
      screen.getByRole("heading", { name: "Minimal" }),
    ).toBeInTheDocument();
    expect(container.querySelector(".ll-eyebrow")).not.toBeInTheDocument();
    expect(
      container.querySelector('[data-page-actions="true"]'),
    ).not.toBeInTheDocument();

    rerender(
      <PageShell
        kind="minimal"
        title="Minimal"
        eyebrow=""
        description={false}
        actions={new Set()}
      >
        <div>Body</div>
      </PageShell>,
    );

    expect(
      container.querySelector('[data-page-actions="true"]'),
    ).not.toBeInTheDocument();
  });

  it("keeps numeric zero slots renderable", () => {
    render(
      <PageShell kind="counts" title="Counts" eyebrow={0} description={0}>
        <div>Body</div>
      </PageShell>,
    );

    expect(screen.getAllByText("0")).toHaveLength(2);
  });
});
