import { describe, it, expect } from "vitest";
import { render, cleanup } from "@testing-library/react";
import { afterEach } from "vitest";

import SafeHtml from "@/components/SafeHtml";
import { requireElement } from "@/test/dom-assertions";

afterEach(() => {
  cleanup();
});

describe("SafeHtml", () => {
  it("renders allowed inline formatting as real DOM elements", () => {
    const { container } = render(
      <SafeHtml html="<p>hello <strong>world</strong></p>" />,
    );
    const strong = requireElement(
      container.querySelector("strong"),
      "strong element",
    );
    expect(strong).toHaveTextContent("world");
    // The outer paragraph from the input must be preserved.
    expect(container.querySelector("p")).not.toBeNull();
  });

  it("strips <script> tags and their payload", () => {
    const { container } = render(
      <SafeHtml html="<p>ok</p><script>alert(1)</script>" />,
    );
    expect(container.querySelector("script")).toBeNull();
    expect(container.textContent).not.toContain("alert(1)");
  });

  it("strips event handler attributes like onerror and onclick", () => {
    const { container } = render(
      <SafeHtml html={'<img src="x" onerror="alert(1)" />'} />,
    );
    // <img> is not in the allowlist, so the element must be gone.
    expect(container.querySelector("img")).toBeNull();
    // And the handler must never surface as text.
    expect(container.innerHTML).not.toContain("onerror");
  });

  it("blocks javascript: URLs on anchors", () => {
    const { container } = render(
      <SafeHtml html='<a href="javascript:alert(1)">click</a>' />,
    );
    const anchor = requireElement(
      container.querySelector("a"),
      "sanitized link",
    );
    // DOMPurify drops dangerous href schemes entirely.
    expect(anchor.getAttribute("href") ?? "").not.toMatch(/^javascript:/i);
  });

  it("forces target=_blank and rel=noopener noreferrer on anchors", () => {
    const { container } = render(
      <SafeHtml html='<a href="https://example.com/">ex</a>' />,
    );
    const anchor = requireElement(
      container.querySelector("a"),
      "external link",
    );
    expect(anchor).toHaveAttribute("target", "_blank");
    expect(anchor).toHaveAttribute("rel", "noopener noreferrer");
  });

  it("renders fallback when html is empty", () => {
    const { getByText } = render(<SafeHtml html="" fallback="Nothing yet" />);
    expect(getByText("Nothing yet")).toBeInTheDocument();
  });

  it("renders default fallback when html is whitespace", () => {
    const { getByText } = render(<SafeHtml html={"   \n  "} />);
    expect(getByText("No description")).toBeInTheDocument();
  });

  // Regression: a non-empty input that DOMPurify strips to the empty
  // string (pure `<script>…</script>`, pure disallowed-tag payloads)
  // must render the fallback text — NOT an empty prose div that looks
  // like a layout bug. This is the H1 fix from the adversarial review.
  it("strips-to-empty input renders fallback, not empty div", () => {
    const { container, getByText } = render(
      <SafeHtml html="<script>alert(1)</script>" fallback="Nothing useful" />,
    );
    expect(getByText("Nothing useful")).toBeInTheDocument();
    // The sanitized-div branch must not have rendered — assert the
    // paragraph is there (fallback branch) and that no prose div
    // contains any markup from the input.
    expect(container.querySelector("script")).toBeNull();
    const prose = container.querySelector("div.prose");
    expect(prose).toBeNull();
  });

  it("strips-to-empty input uses default fallback when none supplied", () => {
    const { getByText, container } = render(
      <SafeHtml html="<iframe src=http://evil/></iframe>" />,
    );
    expect(getByText("No description")).toBeInTheDocument();
    expect(container.querySelector("iframe")).toBeNull();
  });

  // --- XSS negative-test battery (H3) --------------------------------
  // Each of these payloads is a known injection vector for unsafe HTML
  // rendering. The component must strip the dangerous surface entirely
  // so no payload reaches the DOM in an executable / embed-capable form.

  it("strips <iframe> elements outright", () => {
    const { container } = render(
      <SafeHtml html='<p>ok</p><iframe src="https://evil.example/xss"></iframe>' />,
    );
    expect(container.querySelector("iframe")).toBeNull();
    // The literal attribute value must not leak as text either.
    expect(container.innerHTML).not.toContain("evil.example");
  });

  it("strips <svg> and onload payloads inside it", () => {
    const { container } = render(
      <SafeHtml html='<svg onload="alert(1)"><circle r="10"/></svg>' />,
    );
    expect(container.querySelector("svg")).toBeNull();
    expect(container.innerHTML).not.toContain("onload");
    expect(container.innerHTML).not.toContain("alert(1)");
  });

  it("strips mXSS via <math><mtext><script>…</script></mtext></math>", () => {
    const { container } = render(
      <SafeHtml html="<math><mtext><script>alert(1)</script></mtext></math>" />,
    );
    // Neither MathML wrappers nor the payload must land in the DOM.
    expect(container.querySelector("math")).toBeNull();
    expect(container.querySelector("mtext")).toBeNull();
    expect(container.querySelector("script")).toBeNull();
    expect(container.innerHTML).not.toContain("alert(1)");
  });

  it("strips javascript:url inside a style attribute on <p>", () => {
    const { container } = render(
      <SafeHtml html='<p style="background: url(javascript:alert(1))">t</p>' />,
    );
    const p = requireElement(
      container.querySelector("p"),
      "sanitized paragraph",
    );
    // The paragraph survives but the style attribute (not in ALLOWED_ATTR)
    // must not — no javascript: URL must reach the DOM through it.
    expect(p.getAttribute("style")).toBeNull();
    expect(container.innerHTML).not.toMatch(/javascript:/i);
  });

  it("strips data: URL hrefs on anchors", () => {
    const { container } = render(
      <SafeHtml html='<a href="data:text/html,<script>alert(1)</script>">click</a>' />,
    );
    const anchor = requireElement(
      container.querySelector("a"),
      "sanitized data-url link",
    );
    const href = anchor.getAttribute("href") ?? "";
    // DOMPurify's default URI allowlist rejects data: on anchors.
    expect(href).not.toMatch(/^data:/i);
    expect(container.innerHTML).not.toContain("<script>");
  });
});
