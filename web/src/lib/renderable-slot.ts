import {
  Fragment,
  isValidElement,
  type ReactElement,
  type ReactNode,
} from "react";

function isNormalizedSlot(value: ReactNode | null): value is ReactNode {
  return value !== null;
}

export function normalizeRenderableSlot(value: ReactNode): ReactNode | null {
  if (
    value === null ||
    value === undefined ||
    value === false ||
    value === true ||
    value === ""
  ) {
    return null;
  }

  if (Array.isArray(value)) {
    const children = value
      .map(normalizeRenderableSlot)
      .filter(isNormalizedSlot);
    return children.length > 0 ? children : null;
  }

  if (isValidElement(value) && value.type === Fragment) {
    const fragment = value as ReactElement<{ children?: ReactNode }>;
    return normalizeRenderableSlot(fragment.props.children) === null
      ? null
      : value;
  }

  if (
    typeof value === "object" &&
    Symbol.iterator in value &&
    typeof (value as { [Symbol.iterator]?: unknown })[Symbol.iterator] ===
      "function"
  ) {
    const children = Array.from(
      value as Iterable<ReactNode>,
      normalizeRenderableSlot,
    ).filter(isNormalizedSlot);
    return children.length > 0 ? children : null;
  }

  return value;
}
