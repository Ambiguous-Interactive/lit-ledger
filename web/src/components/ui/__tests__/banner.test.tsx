import { describe, it, expect, vi } from "vitest";

import { requireElement } from "@/test/dom-assertions";
import { renderWithProviders, screen, userEvent } from "@/test/test-utils";
import { Banner } from "../banner";

describe("Banner", () => {
  it("renders the title and body", () => {
    renderWithProviders(<Banner title="Heads up">Body text</Banner>, {
      authenticated: false,
    });
    expect(screen.getByText("Heads up")).toBeInTheDocument();
    expect(screen.getByText("Body text")).toBeInTheDocument();
  });

  it("renders zero-valued ReactNode title and body content", () => {
    renderWithProviders(<Banner title={0}>{0}</Banner>, {
      authenticated: false,
    });

    expect(screen.getAllByText("0")).toHaveLength(2);
  });

  it("does not render empty wrappers for non-rendering title or body slots", () => {
    const { container } = renderWithProviders(
      <Banner title={false}>{<>{[]}</>}</Banner>,
      {
        authenticated: false,
      },
    );

    expect(container.querySelector('[data-banner-title="true"]')).toBeNull();
    expect(container.querySelector('[data-banner-body="true"]')).toBeNull();
  });

  it("does not constrain a rich title node to a paragraph", () => {
    renderWithProviders(
      <Banner
        title={
          <div data-testid="banner-title-block">
            <p>Nested title</p>
          </div>
        }
      >
        Body text
      </Banner>,
      { authenticated: false },
    );

    expect(
      requireElement(
        screen.getByTestId("banner-title-block").parentElement,
        "banner title wrapper",
      ).tagName,
    ).toBe("DIV");
  });

  it("uses role=status for non-error tones", () => {
    renderWithProviders(
      <Banner tone="info" title="Info">
        body
      </Banner>,
      { authenticated: false },
    );
    expect(screen.getByRole("status")).toBeInTheDocument();
  });

  it("uses role=alert for the error tone by default", () => {
    renderWithProviders(
      <Banner tone="error" title="Broke">
        body
      </Banner>,
      { authenticated: false },
    );
    expect(screen.getByRole("alert")).toBeInTheDocument();
  });

  it("allows the role to be overridden", () => {
    renderWithProviders(
      <Banner tone="error" role="status" title="Broke">
        body
      </Banner>,
      { authenticated: false },
    );
    expect(screen.getByRole("status")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("renders a dismiss control when onDismiss is provided", async () => {
    const onDismiss = vi.fn();
    renderWithProviders(
      <Banner title="Closable" onDismiss={onDismiss}>
        body
      </Banner>,
      { authenticated: false },
    );
    await userEvent.click(screen.getByRole("button", { name: /dismiss/i }));
    expect(onDismiss).toHaveBeenCalledOnce();
  });

  it("omits the dismiss control without onDismiss", () => {
    renderWithProviders(<Banner title="Static">body</Banner>, {
      authenticated: false,
    });
    expect(screen.queryByRole("button", { name: /dismiss/i })).toBeNull();
  });
});
