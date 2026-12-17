import { describe, it, expect, vi } from "vitest";

import {
  fireEvent,
  renderWithProviders,
  screen,
  userEvent,
} from "@/test/test-utils";
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "../dropdown-menu";

function Fixture({
  onEdit = () => {},
  onArchive = () => {},
  onDelete = () => {},
}: {
  onEdit?: () => void;
  onArchive?: () => void;
  onDelete?: () => void;
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger>Actions</DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuItem onSelect={onEdit}>Edit</DropdownMenuItem>
        <DropdownMenuItem onSelect={onArchive} disabled>
          Archive
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={onDelete}>Delete</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

describe("DropdownMenu", () => {
  it("is closed by default", () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    expect(screen.getByRole("button", { name: "Actions" })).toHaveAttribute(
      "aria-expanded",
      "false",
    );
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it("opens on trigger click and marks aria-expanded", async () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    await userEvent.click(screen.getByRole("button", { name: "Actions" }));
    expect(screen.getByRole("menu")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Actions" })).toHaveAttribute(
      "aria-expanded",
      "true",
    );
  });

  it("invokes onSelect and closes when an item is chosen", async () => {
    const onEdit = vi.fn();
    renderWithProviders(<Fixture onEdit={onEdit} />, { authenticated: false });
    const trigger = screen.getByRole("button", { name: "Actions" });
    await userEvent.click(trigger);
    await userEvent.click(screen.getByRole("menuitem", { name: "Edit" }));
    expect(onEdit).toHaveBeenCalledOnce();
    expect(screen.queryByRole("menu")).toBeNull();
    expect(trigger).toHaveFocus();
  });

  it("ignores a disabled item and stays open", async () => {
    const onArchive = vi.fn();
    renderWithProviders(<Fixture onArchive={onArchive} />, {
      authenticated: false,
    });
    await userEvent.click(screen.getByRole("button", { name: "Actions" }));
    const archive = screen.getByRole("menuitem", { name: "Archive" });
    expect(archive).toHaveAttribute("aria-disabled", "true");
    await userEvent.click(archive);
    expect(onArchive).not.toHaveBeenCalled();
    expect(screen.getByRole("menu")).toBeInTheDocument();
  });

  it("closes on Escape and restores focus to the trigger", async () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    const trigger = screen.getByRole("button", { name: "Actions" });
    await userEvent.click(trigger);
    await userEvent.keyboard("{Escape}");
    expect(screen.queryByRole("menu")).toBeNull();
    expect(trigger).toHaveFocus();
  });

  it("opens with ArrowDown and focuses the first item", async () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    const trigger = screen.getByRole("button", { name: "Actions" });
    trigger.focus();
    await userEvent.keyboard("{ArrowDown}");
    expect(screen.getByRole("menuitem", { name: "Edit" })).toHaveFocus();
  });

  it("navigates with arrow keys, skipping disabled items", async () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    const trigger = screen.getByRole("button", { name: "Actions" });
    trigger.focus();
    await userEvent.keyboard("{ArrowDown}");
    await userEvent.keyboard("{ArrowDown}");
    expect(screen.getByRole("menuitem", { name: "Delete" })).toHaveFocus();
  });

  it("closes when clicking outside without blocking the outside click", async () => {
    const onOutsideClick = vi.fn();
    renderWithProviders(
      <div>
        <Fixture />
        <button type="button" onClick={onOutsideClick}>
          outside
        </button>
      </div>,
      { authenticated: false },
    );
    await userEvent.click(screen.getByRole("button", { name: "Actions" }));
    expect(screen.getByRole("menu")).toBeInTheDocument();
    const outside = screen.getByRole("button", { name: "outside" });
    await userEvent.click(outside);
    expect(screen.queryByRole("menu")).toBeNull();
    expect(onOutsideClick).toHaveBeenCalledOnce();
    expect(outside).toHaveFocus();
  });

  it("does not cancel the outside pointerdown default while dismissing the menu", async () => {
    renderWithProviders(
      <div>
        <Fixture />
        <div data-testid="outside">outside</div>
      </div>,
      { authenticated: false },
    );
    const trigger = screen.getByRole("button", { name: "Actions" });
    await userEvent.click(trigger);
    expect(screen.getByRole("menuitem", { name: "Edit" })).toHaveFocus();

    expect(fireEvent.pointerDown(screen.getByTestId("outside"))).toBe(true);

    expect(screen.queryByRole("menu")).toBeNull();
  });

  it("closes on Tab and restores focus to the trigger", async () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    const trigger = screen.getByRole("button", { name: "Actions" });
    await userEvent.click(trigger);
    await userEvent.keyboard("{Tab}");
    expect(screen.queryByRole("menu")).toBeNull();
    expect(trigger).toHaveFocus();
  });

  it("type-ahead focuses the item whose label matches the typed character", async () => {
    renderWithProviders(<Fixture />, { authenticated: false });
    await userEvent.click(screen.getByRole("button", { name: "Actions" }));
    await userEvent.keyboard("d");
    expect(screen.getByRole("menuitem", { name: "Delete" })).toHaveFocus();
  });

  it("focuses the menu container when there are no enabled items", async () => {
    renderWithProviders(
      <DropdownMenu>
        <DropdownMenuTrigger>Actions</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => {}} disabled>
            Only disabled
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>,
      { authenticated: false },
    );
    await userEvent.click(screen.getByRole("button", { name: "Actions" }));
    // Focus must not be stranded on the trigger while the menu is open.
    expect(screen.getByRole("menu")).toHaveFocus();
  });
});
