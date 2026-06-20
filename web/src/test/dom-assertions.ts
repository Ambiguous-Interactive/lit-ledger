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

const IDREF_ATTRIBUTES = [
  "aria-activedescendant",
  "aria-controls",
  "aria-describedby",
  "aria-details",
  "aria-errormessage",
  "aria-flowto",
  "aria-labelledby",
  "aria-owns",
] as const;

const ELEMENT_NODE = 1;
const DOCUMENT_NODE = 9;
const DOCUMENT_FRAGMENT_NODE = 11;

type ParentNodeWithDocumentLookup = ParentNode & {
  getElementById?: (id: string) => Element | null;
  nodeType?: number;
};

type ParentNodeWithElementIdentity = ParentNode & {
  id?: string;
  nodeType?: number;
};

function getElementByIdFromRoot(root: ParentNode, id: string): Element | null {
  const rootWithLookup = root as ParentNodeWithDocumentLookup;
  const nodeType = rootWithLookup.nodeType;
  const getElementById = rootWithLookup.getElementById;

  if (
    (nodeType === DOCUMENT_NODE || nodeType === DOCUMENT_FRAGMENT_NODE) &&
    typeof getElementById === "function"
  ) {
    // Document, DocumentFragment, and ShadowRoot lookups are scoped to the root.
    return getElementById.call(root, id) ?? null;
  }

  if (
    nodeType === ELEMENT_NODE &&
    (root as ParentNodeWithElementIdentity).id === id
  ) {
    return root as Element;
  }

  for (const element of root.querySelectorAll<Element>("[id]")) {
    if (element.id === id) {
      return element;
    }
  }
  return null;
}

export function expectAriaReferencesToExist(root: ParentNode = document): void {
  const selector = IDREF_ATTRIBUTES.map((attr) => `[${attr}]`).join(",");
  const elements = Array.from(root.querySelectorAll<Element>(selector));
  if (
    (root as ParentNodeWithElementIdentity).nodeType === ELEMENT_NODE &&
    (root as Element).matches(selector)
  ) {
    elements.unshift(root as Element);
  }

  for (const element of elements) {
    for (const attr of IDREF_ATTRIBUTES) {
      const refs = element.getAttribute(attr);
      if (!refs) continue;
      for (const id of refs.trim().split(/\s+/).filter(Boolean)) {
        expect(
          getElementByIdFromRoot(root, id),
          `${element.tagName.toLowerCase()}[${attr}="${refs}"] should reference an existing element id`,
        ).not.toBeNull();
      }
    }
  }
}

export function expectAriaControlsTargetsToExist(
  root: ParentNode = document,
): void {
  expectAriaReferencesToExist(root);
}
