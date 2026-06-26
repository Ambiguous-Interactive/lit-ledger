import { Fragment, type ReactNode } from "react";
import { describe, expect, it } from "vitest";
import { BookOpen } from "lucide-react";

import { render, screen } from "@testing-library/react";

import { OnboardingStepIntro } from "@/components/onboarding-shell";

function renderIntro(meta: ReactNode) {
  return render(
    <OnboardingStepIntro
      icon={BookOpen}
      title="Import"
      description="Bring in an existing collection."
      meta={meta}
    />,
  );
}

describe("OnboardingStepIntro", () => {
  it.each([
    ["false", false],
    ["true", true],
    ["empty string", ""],
    ["empty array", []],
    ["empty iterable", new Set<ReactNode>()],
    ["empty fragment", <Fragment />],
  ])("does not render the meta wrapper for %s", (_name, meta) => {
    const { container } = renderIntro(meta);

    expect(screen.getByRole("heading", { name: "Import" })).toBeVisible();
    expect(
      container.querySelector('[data-onboarding-step-meta="true"]'),
    ).toBeNull();
  });

  it("keeps numeric zero meta renderable", () => {
    const { container } = renderIntro(0);

    expect(
      container.querySelector('[data-onboarding-step-meta="true"]'),
    ).toHaveTextContent("0");
  });
});
