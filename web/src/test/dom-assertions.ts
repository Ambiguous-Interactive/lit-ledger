import { expect } from "vitest";

export function requireElement<T extends Element>(
  element: T | null,
  label = "queried element",
): T {
  expect(element, `${label} should exist`).not.toBeNull();
  if (element === null) {
    throw new Error(`${label} should exist`);
  }
  return element;
}
