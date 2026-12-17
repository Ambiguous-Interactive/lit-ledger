// @vitest-environment node

import { Fragment, type ReactNode } from "react";
import { describe, expect, it } from "vitest";

import { normalizeRenderableSlot } from "@/lib/renderable-slot";

describe("normalizeRenderableSlot", () => {
  it.each([
    ["null", null],
    ["undefined", undefined],
    ["false", false],
    ["true", true],
    ["empty string", ""],
    ["empty array", []],
    ["empty iterable", new Set<ReactNode>()],
    ["empty fragment", <Fragment />],
    [
      "nested empty content",
      [false, "", <Fragment key="empty">{[]}</Fragment>],
    ],
  ])("treats %s as absent", (_name, value) => {
    expect(normalizeRenderableSlot(value)).toBeNull();
  });

  it("keeps numeric zero renderable", () => {
    expect(normalizeRenderableSlot(0)).toBe(0);
  });

  it("keeps non-empty fragments intact so keys and identity are preserved", () => {
    const fragment = (
      <Fragment key="stable">
        <span>ready</span>
      </Fragment>
    );

    expect(normalizeRenderableSlot(fragment)).toBe(fragment);
  });

  it("keeps non-empty arrays and iterables renderable after normalization", () => {
    expect(normalizeRenderableSlot([false, 0, "ready"])).toEqual([0, "ready"]);
    expect(
      normalizeRenderableSlot(new Set<ReactNode>([false, "done"])),
    ).toEqual(["done"]);
  });
});
