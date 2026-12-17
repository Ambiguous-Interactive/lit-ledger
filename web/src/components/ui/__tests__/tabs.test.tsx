import { useState } from "react";
import { describe, it, expect, vi } from "vitest";

import { expectAriaControlsTargetsToExist } from "@/test/dom-assertions";
import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import { Tabs, TabsList, TabsTrigger, TabsContent } from "../tabs";

function Fixture({
  value,
  onValueChange,
}: {
  value?: string;
  onValueChange?: (value: string) => void;
}) {
  const controlled = value !== undefined;
  return (
    <Tabs
      {...(controlled ? { value } : { defaultValue: "a" })}
      onValueChange={onValueChange}
    >
      <TabsList aria-label="Sections">
        <TabsTrigger value="a">A</TabsTrigger>
        <TabsTrigger value="b">B</TabsTrigger>
        <TabsTrigger value="c">C</TabsTrigger>
      </TabsList>
      <TabsContent value="a">Panel A</TabsContent>
      <TabsContent value="b">Panel B</TabsContent>
      <TabsContent value="c">Panel C</TabsContent>
    </Tabs>
  );
}

describe("Tabs", () => {
  it("shows the default tab's panel and hides the rest", () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    expect(screen.getByRole("tab", { name: "A" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    const panelA = screen.getByRole("tabpanel", { name: "A" });
    expect(panelA).toHaveTextContent("Panel A");
    expect(panelA).not.toHaveAttribute("hidden");

    const tabB = screen.getByRole("tab", { name: "B" });
    const panelB = document.getElementById(tabB.getAttribute("aria-controls")!);
    expect(panelB).toHaveTextContent("");
    expect(panelB).toHaveAttribute("hidden");
  });

  it("activates a tab on click", async () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    await userEvent.click(screen.getByRole("tab", { name: "B" }));
    expect(screen.getByRole("tab", { name: "B" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(screen.getByRole("tabpanel", { name: "B" })).toHaveTextContent(
      "Panel B",
    );
  });

  it("moves selection and focus with arrow keys", async () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    screen.getByRole("tab", { name: "A" }).focus();
    await userEvent.keyboard("{ArrowRight}");
    const tabB = screen.getByRole("tab", { name: "B" });
    expect(tabB).toHaveAttribute("aria-selected", "true");
    expect(tabB).toHaveFocus();
  });

  it("wraps to the last tab with ArrowLeft from the first", async () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    screen.getByRole("tab", { name: "A" }).focus();
    await userEvent.keyboard("{ArrowLeft}");
    expect(screen.getByRole("tab", { name: "C" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });

  it("jumps to first and last with Home/End", async () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    screen.getByRole("tab", { name: "A" }).focus();
    await userEvent.keyboard("{End}");
    expect(screen.getByRole("tab", { name: "C" })).toHaveFocus();
    await userEvent.keyboard("{Home}");
    expect(screen.getByRole("tab", { name: "A" })).toHaveFocus();
  });

  it("applies roving tabindex to the selected tab only", () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    expect(screen.getByRole("tab", { name: "A" })).toHaveAttribute(
      "tabindex",
      "0",
    );
    expect(screen.getByRole("tab", { name: "B" })).toHaveAttribute(
      "tabindex",
      "-1",
    );
  });

  it("wires aria-controls and aria-labelledby between tab and panel", () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    const tab = screen.getByRole("tab", { name: "A" });
    const panel = screen.getByRole("tabpanel", { name: "A" });
    expect(tab.getAttribute("aria-controls")).toBe(panel.id);
    expect(panel.getAttribute("aria-labelledby")).toBe(tab.id);
  });

  it("keeps every aria-controls target mounted, including inactive panels", () => {
    renderWithProviders(<Fixture />, { authenticated: false });

    expectAriaControlsTargetsToExist();
    const tabB = screen.getByRole("tab", { name: "B" });
    const panelB = document.getElementById(tabB.getAttribute("aria-controls")!);
    expect(panelB).toBeInTheDocument();
    expect(panelB).toHaveAttribute("hidden");
  });

  it("preserves inactive panel state while switching tabs", async () => {
    function StatefulPanel() {
      const [value, setValue] = useState("");
      return (
        <label>
          Draft
          <input
            value={value}
            onChange={(event) => setValue(event.target.value)}
          />
        </label>
      );
    }

    renderWithProviders(
      <Tabs defaultValue="a">
        <TabsList aria-label="Sections">
          <TabsTrigger value="a">A</TabsTrigger>
          <TabsTrigger value="b">B</TabsTrigger>
        </TabsList>
        <TabsContent value="a">Panel A</TabsContent>
        <TabsContent value="b">
          <StatefulPanel />
        </TabsContent>
      </Tabs>,
      { authenticated: false },
    );

    await userEvent.click(screen.getByRole("tab", { name: "B" }));
    const input = screen.getByLabelText("Draft");
    await userEvent.type(input, "unsaved");
    expect(input).toHaveValue("unsaved");

    await userEvent.click(screen.getByRole("tab", { name: "A" }));
    await userEvent.click(screen.getByRole("tab", { name: "B" }));

    expect(screen.getByLabelText("Draft")).toHaveValue("unsaved");
  });

  it("does not mount inactive panel children before first selection", () => {
    const onMount = vi.fn();
    function InactivePanel() {
      onMount();
      return <div>Panel B</div>;
    }

    renderWithProviders(
      <Tabs defaultValue="a">
        <TabsList aria-label="Sections">
          <TabsTrigger value="a">A</TabsTrigger>
          <TabsTrigger value="b">B</TabsTrigger>
        </TabsList>
        <TabsContent value="a">Panel A</TabsContent>
        <TabsContent value="b">
          <InactivePanel />
        </TabsContent>
      </Tabs>,
      { authenticated: false },
    );

    expect(onMount).not.toHaveBeenCalled();
  });

  it("respects controlled value and reports changes without self-updating", async () => {
    const onValueChange = vi.fn();

    renderWithProviders(<Fixture value="a" onValueChange={onValueChange} />, {
      authenticated: false,
    });
    await userEvent.click(screen.getByRole("tab", { name: "B" }));
    expect(onValueChange).toHaveBeenCalledWith("b");
    // Controlled: parent did not push a new value, so A stays selected.
    expect(screen.getByRole("tab", { name: "A" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });

  it("does not mark a rejected controlled tab value as visited", async () => {
    const onValueChange = vi.fn();
    const onPanelBMount = vi.fn();
    function PanelB() {
      onPanelBMount();
      return <div>Panel B</div>;
    }

    renderWithProviders(
      <Tabs value="a" onValueChange={onValueChange}>
        <TabsList aria-label="Sections">
          <TabsTrigger value="a">A</TabsTrigger>
          <TabsTrigger value="b">B</TabsTrigger>
        </TabsList>
        <TabsContent value="a">Panel A</TabsContent>
        <TabsContent value="b">
          <PanelB />
        </TabsContent>
      </Tabs>,
      { authenticated: false },
    );

    await userEvent.click(screen.getByRole("tab", { name: "B" }));

    expect(onValueChange).toHaveBeenCalledWith("b");
    expect(screen.getByRole("tab", { name: "A" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(onPanelBMount).not.toHaveBeenCalled();
  });

  it("persists panels selected through an external controlled value change", async () => {
    function ControlledHarness() {
      const [value, setValue] = useState("a");
      return (
        <>
          <button type="button" onClick={() => setValue("a")}>
            Show A
          </button>
          <button type="button" onClick={() => setValue("b")}>
            Show B
          </button>
          <Tabs value={value} onValueChange={setValue}>
            <TabsList aria-label="Sections">
              <TabsTrigger value="a">A</TabsTrigger>
              <TabsTrigger value="b">B</TabsTrigger>
            </TabsList>
            <TabsContent value="a">Panel A</TabsContent>
            <TabsContent value="b">
              <StatefulDraftInput />
            </TabsContent>
          </Tabs>
        </>
      );
    }
    function StatefulDraftInput() {
      const [value, setValue] = useState("");
      return (
        <label>
          Draft
          <input
            value={value}
            onChange={(event) => setValue(event.target.value)}
          />
        </label>
      );
    }

    renderWithProviders(<ControlledHarness />, { authenticated: false });

    await userEvent.click(screen.getByRole("button", { name: "Show B" }));
    const input = screen.getByLabelText("Draft");
    await userEvent.type(input, "controlled");
    await userEvent.click(screen.getByRole("button", { name: "Show A" }));
    await userEvent.click(screen.getByRole("button", { name: "Show B" }));

    expect(screen.getByLabelText("Draft")).toHaveValue("controlled");
  });

  it("does not select a disabled tab via keyboard", async () => {
    renderWithProviders(
      <Tabs defaultValue="a">
        <TabsList aria-label="Sections">
          <TabsTrigger value="a">A</TabsTrigger>
          <TabsTrigger value="b" disabled>
            B
          </TabsTrigger>
          <TabsTrigger value="c">C</TabsTrigger>
        </TabsList>
        <TabsContent value="a">Panel A</TabsContent>
        <TabsContent value="b">Panel B</TabsContent>
        <TabsContent value="c">Panel C</TabsContent>
      </Tabs>,
      { authenticated: false },
    );
    screen.getByRole("tab", { name: "A" }).focus();
    await userEvent.keyboard("{ArrowRight}");
    // B is disabled, so ArrowRight skips to C.
    expect(screen.getByRole("tab", { name: "C" })).toHaveFocus();
  });

  it("keeps the first enabled tab reachable when the controlled value matches no tab", () => {
    renderWithProviders(
      <Tabs value="">
        <TabsList aria-label="Sections">
          <TabsTrigger value="a">A</TabsTrigger>
          <TabsTrigger value="b">B</TabsTrigger>
        </TabsList>
        <TabsContent value="a">Panel A</TabsContent>
        <TabsContent value="b">Panel B</TabsContent>
      </Tabs>,
      { authenticated: false },
    );
    // No panel matches the empty value, but the first tab must stay in the
    // Tab order so the widget is keyboard-reachable (WCAG 2.1.1).
    expect(screen.getByRole("tab", { name: "A" })).toHaveAttribute(
      "tabindex",
      "0",
    );
    expect(screen.getByRole("tab", { name: "B" })).toHaveAttribute(
      "tabindex",
      "-1",
    );
  });

  it("finds the keyboard entry point for fragment-wrapped triggers", () => {
    renderWithProviders(
      <Tabs>
        <TabsList aria-label="Sections">
          <>
            <TabsTrigger value="a">A</TabsTrigger>
            <TabsTrigger value="b">B</TabsTrigger>
          </>
        </TabsList>
        <TabsContent value="a">Panel A</TabsContent>
        <TabsContent value="b">Panel B</TabsContent>
      </Tabs>,
      { authenticated: false },
    );
    // Uncontrolled with no defaultValue: nothing is selected, but the first
    // enabled trigger (wrapped in a Fragment) must still be the entry point.
    expect(screen.getByRole("tab", { name: "A" })).toHaveAttribute(
      "tabindex",
      "0",
    );
  });
});
