import { describe, it, expect } from "vitest";
import { BookOpen } from "lucide-react";

import { renderWithProviders, screen } from "@/test/test-utils";
import { StatCard } from "@/components/StatCard";

describe("StatCard", () => {
  it("renders as an anchor when `to` is set", () => {
    renderWithProviders(
      <StatCard
        to="/library"
        title="Total Books"
        icon={BookOpen}
        count={7}
        isLoading={false}
        isError={false}
      />,
    );
    const link = screen.getByRole("link");
    expect(link).toBeInTheDocument();
    expect(link.getAttribute("href")).toBe("/library");
  });

  it("renders as a non-anchor when `as='static'`", () => {
    renderWithProviders(
      <StatCard
        as="static"
        title="Read-only"
        icon={BookOpen}
        count={3}
        isLoading={false}
        isError={false}
      />,
    );
    // No anchor anywhere — neither the card root nor an ancestor.
    expect(screen.queryByRole("link")).toBeNull();
    const root = screen.getByTestId("stat-card");
    expect(root.tagName).toBe("DIV");
    expect(root.closest("a")).toBeNull();
  });

  it('marks the static branch with data-stat-card-static="true"', () => {
    renderWithProviders(
      <StatCard
        as="static"
        title="Read-only"
        icon={BookOpen}
        count={3}
        isLoading={false}
        isError={false}
      />,
    );
    // The static marker is the signal the clickability-contract Vitest
    // suite uses to distinguish a legitimate non-navigable StatCard from
    // an accidentally-bare fallback. Its presence on the static branch —
    // and absence on the linked branch — is load-bearing.
    expect(
      screen.getByTestId("stat-card").getAttribute("data-stat-card-static"),
    ).toBe("true");
  });

  it("does NOT carry the static marker when `to` is set", () => {
    renderWithProviders(
      <StatCard
        to="/library"
        title="Books"
        icon={BookOpen}
        count={1}
        isLoading={false}
        isError={false}
      />,
    );
    // The linked branch must not advertise itself as static, otherwise the
    // contract would erroneously exempt it from the "has a non-empty href"
    // check.
    expect(
      screen.getByTestId("stat-card").getAttribute("data-stat-card-static"),
    ).toBeNull();
  });

  it("propagates `data-testid` override onto the outer wrapper", () => {
    renderWithProviders(
      <StatCard
        to="/loans"
        data-testid="stat-card-loans"
        title="Active Loans"
        icon={BookOpen}
        count={2}
        isLoading={false}
        isError={false}
      />,
    );
    const wrapper = screen.getByTestId("stat-card-loans");
    // The outer wrapper is the anchor itself when `to` is set.
    expect(wrapper.tagName).toBe("A");
    expect(wrapper.getAttribute("href")).toBe("/loans");
  });

  it("renders a skeleton when `isLoading=true` and keeps the link wrapper", () => {
    const { container } = renderWithProviders(
      <StatCard
        to="/library"
        title="Total Books"
        icon={BookOpen}
        count={undefined}
        isLoading={true}
        isError={false}
      />,
    );
    // Skeleton bars carry the shared `animate-pulse` Tailwind class.
    expect(container.querySelector(".animate-pulse")).toBeTruthy();
    const link = screen.getByRole("link");
    expect(link.getAttribute("href")).toBe("/library");
  });

  it("renders DataErrorState when `isError=true` and keeps the link wrapper", () => {
    const { container } = renderWithProviders(
      <StatCard
        to="/library"
        title="Total Books"
        icon={BookOpen}
        count={undefined}
        isLoading={false}
        isError={true}
      />,
    );
    expect(
      container.querySelector('[data-error-state="true"]'),
    ).toBeInTheDocument();
    const link = screen.getByRole("link");
    expect(link.getAttribute("href")).toBe("/library");
  });

  it("hideWhenZero + count 0 + success returns null", () => {
    const { container } = renderWithProviders(
      <StatCard
        as="static"
        hideWhenZero
        title="X"
        icon={BookOpen}
        count={0}
        isLoading={false}
        isError={false}
      />,
    );
    // Whole card opts out of the DOM — nothing matching the testid prefix.
    expect(container.querySelector('[data-testid^="stat-card"]')).toBeNull();
    expect(screen.queryByTestId("stat-card")).toBeNull();
  });

  it("hideWhenZero + count 0 + loading still renders the skeleton", () => {
    const { container } = renderWithProviders(
      <StatCard
        as="static"
        hideWhenZero
        title="X"
        icon={BookOpen}
        count={0}
        isLoading={true}
        isError={false}
      />,
    );
    expect(screen.getByTestId("stat-card")).toBeInTheDocument();
    expect(container.querySelector(".animate-pulse")).toBeTruthy();
  });

  it("hideWhenZero + count 0 + error still renders DataErrorState", () => {
    const { container } = renderWithProviders(
      <StatCard
        as="static"
        hideWhenZero
        title="X"
        icon={BookOpen}
        count={0}
        isLoading={false}
        isError={true}
      />,
    );
    expect(screen.getByTestId("stat-card")).toBeInTheDocument();
    expect(
      container.querySelector('[data-error-state="true"]'),
    ).toBeInTheDocument();
  });

  it("hideWhenZero + count 5 + success renders normally", () => {
    renderWithProviders(
      <StatCard
        as="static"
        hideWhenZero
        title="X"
        icon={BookOpen}
        count={5}
        isLoading={false}
        isError={false}
      />,
    );
    expect(screen.getByTestId("stat-card")).toBeInTheDocument();
    expect(screen.getByText("5")).toBeInTheDocument();
  });

  it("showWhenZero + count 0 + success renders 0 normally", () => {
    renderWithProviders(
      <StatCard
        as="static"
        showWhenZero
        title="X"
        icon={BookOpen}
        count={0}
        isLoading={false}
        isError={false}
      />,
    );
    expect(screen.getByTestId("stat-card")).toBeInTheDocument();
    expect(screen.getByText("0")).toBeInTheDocument();
  });

  // ESLint rule `lit-ledger/stat-card-zero-policy` (planned, Wave 2B)
  // enforces an explicit choice; runtime defaults to show for backwards
  // compatibility.
  it("no zero-policy prop + count 0 + success renders 0 (default-show)", () => {
    renderWithProviders(
      <StatCard
        as="static"
        title="X"
        icon={BookOpen}
        count={0}
        isLoading={false}
        isError={false}
      />,
    );
    expect(screen.getByTestId("stat-card")).toBeInTheDocument();
    expect(screen.getByText("0")).toBeInTheDocument();
  });

  it("error branch uses DataErrorState (not text-destructive)", () => {
    const { container } = renderWithProviders(
      <StatCard
        as="static"
        title="X"
        icon={BookOpen}
        count={undefined}
        isLoading={false}
        isError={true}
      />,
    );
    expect(
      container.querySelector('[data-error-state="true"]'),
    ).toBeInTheDocument();
    expect(container.querySelector(".text-destructive")).toBeNull();
  });

  it("rejects passing both hideWhenZero and showWhenZero at the type level", () => {
    // Validates the discriminated union — the runtime would still let this
    // through; the type system is what's under test here.
    const _bad = (
      // @ts-expect-error — both zero-policy props are mutually exclusive
      <StatCard
        as="static"
        hideWhenZero
        showWhenZero
        title="X"
        icon={BookOpen}
        count={0}
        isLoading={false}
        isError={false}
      />
    );
    expect(_bad).toBeTruthy();
  });

  it("renders the count value when data is present", () => {
    renderWithProviders(
      <StatCard
        to="/library"
        title="Total Books"
        icon={BookOpen}
        count={123}
        isLoading={false}
        isError={false}
      />,
    );
    expect(screen.getByText("123")).toBeInTheDocument();
  });

  it("renders the icon (SVG) once", () => {
    const { container } = renderWithProviders(
      <StatCard
        to="/library"
        title="Total Books"
        icon={BookOpen}
        count={1}
        isLoading={false}
        isError={false}
      />,
    );
    // Lucide renders an <svg>; assert exactly one is present in the card.
    const svgs = container.querySelectorAll("svg");
    expect(svgs.length).toBe(1);
  });
});
