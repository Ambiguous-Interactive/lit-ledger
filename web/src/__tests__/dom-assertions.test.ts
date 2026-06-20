import { afterEach, describe, expect, it } from "vitest";

import { expectAriaReferencesToExist } from "@/test/dom-assertions";

afterEach(() => {
  document.body.replaceChildren();
});

function appendIframeDocument(): Document {
  const iframe = document.createElement("iframe");
  document.body.append(iframe);
  const iframeDocument = iframe.contentDocument;
  expect(iframeDocument).not.toBeNull();
  if (!iframeDocument) {
    throw new Error("iframe document should exist");
  }
  return iframeDocument;
}

describe("expectAriaReferencesToExist", () => {
  it("resolves id references from the queried root's owner document", () => {
    const iframeDocument = appendIframeDocument();
    iframeDocument.body.innerHTML = `
      <div id="foreign-description"></div>
      <button aria-describedby="foreign-description">Open</button>
    `;

    expect(() =>
      expectAriaReferencesToExist(iframeDocument.body),
    ).not.toThrow();
  });

  it("does not satisfy foreign-root id references from the ambient document", () => {
    const ambientOnly = document.createElement("div");
    ambientOnly.id = "ambient-description";
    document.body.append(ambientOnly);

    const iframeDocument = appendIframeDocument();
    iframeDocument.body.innerHTML = `
      <button aria-describedby="ambient-description">Open</button>
    `;

    expect(() => expectAriaReferencesToExist(iframeDocument.body)).toThrow(
      /ambient-description/,
    );
  });

  it("does not satisfy element-root id references from outside the root", () => {
    const outsideRoot = document.createElement("div");
    outsideRoot.id = "outside-description";
    document.body.append(outsideRoot);

    const root = document.createElement("section");
    root.innerHTML = `
      <button aria-describedby="outside-description">Open</button>
    `;
    document.body.append(root);

    expect(() => expectAriaReferencesToExist(root)).toThrow(
      /outside-description/,
    );
  });

  it("resolves id references on a detached element root", () => {
    const root = document.createElement("section");
    root.id = "root-label";
    root.innerHTML = `
      <button aria-labelledby="root-label">Open</button>
    `;

    expect(() => expectAriaReferencesToExist(root)).not.toThrow();
  });

  it("checks aria references declared on the root element itself", () => {
    const root = document.createElement("section");
    root.setAttribute("aria-labelledby", "root-title");
    root.innerHTML = `
      <h2 id="root-title">Details</h2>
    `;

    expect(() => expectAriaReferencesToExist(root)).not.toThrow();
  });

  it("does not skip missing aria references declared on the root element itself", () => {
    const root = document.createElement("section");
    root.setAttribute("aria-labelledby", "missing-root-title");

    expect(() => expectAriaReferencesToExist(root)).toThrow(
      /missing-root-title/,
    );
  });

  it("resolves id references inside a shadow root", () => {
    const host = document.createElement("div");
    document.body.append(host);
    const shadow = host.attachShadow({ mode: "open" });
    shadow.innerHTML = `
      <div id="shadow-description"></div>
      <button aria-describedby="shadow-description">Open</button>
    `;

    expect(() => expectAriaReferencesToExist(shadow)).not.toThrow();
  });

  it("does not satisfy shadow-root id references from light DOM", () => {
    const lightDomOnly = document.createElement("div");
    lightDomOnly.id = "light-dom-description";
    document.body.append(lightDomOnly);

    const host = document.createElement("div");
    document.body.append(host);
    const shadow = host.attachShadow({ mode: "open" });
    shadow.innerHTML = `
      <button aria-describedby="light-dom-description">Open</button>
    `;

    expect(() => expectAriaReferencesToExist(shadow)).toThrow(
      /light-dom-description/,
    );
  });

  it("resolves id references that would require selector escaping", () => {
    const root = document.createElement("section");
    root.innerHTML = `
      <div id="description:1.foo"></div>
      <button aria-describedby="description:1.foo">Open</button>
    `;

    expect(() => expectAriaReferencesToExist(root)).not.toThrow();
  });

  it("resolves id references inside a detached document fragment root", () => {
    const fragment = document.createDocumentFragment();
    const description = document.createElement("div");
    description.id = "fragment-description";
    const button = document.createElement("button");
    button.setAttribute("aria-describedby", "fragment-description");
    fragment.append(description, button);

    expect(() => expectAriaReferencesToExist(fragment)).not.toThrow();
  });

  it("does not satisfy document-fragment id references from the ambient document", () => {
    const ambientOnly = document.createElement("div");
    ambientOnly.id = "ambient-fragment-description";
    document.body.append(ambientOnly);

    const fragment = document.createDocumentFragment();
    const button = document.createElement("button");
    button.setAttribute("aria-describedby", "ambient-fragment-description");
    fragment.append(button);

    expect(() => expectAriaReferencesToExist(fragment)).toThrow(
      /ambient-fragment-description/,
    );
  });
});
