/**
 * SafeHtml renders externally-supplied prose (book descriptions, blurbs)
 * that may contain HTML through a strict DOMPurify allowlist. This is the
 * single sanctioned wrapper around `dangerouslySetInnerHTML` in the app;
 * see .llm/skills/ui-safe-html/SKILL.md and the custom ESLint rule
 * `lit-ledger/no-raw-dangerous-html`.
 *
 * Rendering rules:
 *   - Allowed tags are limited to a small set of inline/flow elements
 *     common to descriptions. Script / iframe / object / embed / form
 *     / input / style / link and everything else is stripped.
 *   - Allowed attributes are limited to href/title/target/rel. All
 *     event handler attributes (onerror, onclick, …) are rejected.
 *   - Anchors (<a>) are forced to open in a new tab with
 *     rel="noopener noreferrer" via a DOMPurify afterSanitizeAttributes
 *     hook so author-supplied anchors cannot reparent the tab via
 *     window.opener.
 *   - Empty / whitespace-only input renders a muted placeholder.
 *   - Input that sanitizes to empty (e.g. a lone `<script>` payload that
 *     DOMPurify strips entirely) ALSO renders the muted placeholder — the
 *     alternative would be an empty styled div which is indistinguishable
 *     from a layout bug and silently swallows the fallback affordance.
 */
import { useMemo } from "react";
import DOMPurify from "dompurify";

import { cn } from "@/lib/utils";

interface SafeHtmlProps {
  html: string;
  fallback?: string;
  className?: string;
}

// Register the anchor-hardening hook exactly once per module load. The
// hook is global for the DOMPurify instance, but re-adding it would
// register duplicates — the addHook API does not dedupe.
let hookRegistered = false;
function ensureAnchorHook() {
  if (hookRegistered) return;
  DOMPurify.addHook("afterSanitizeAttributes", (node: Element) => {
    if (node.tagName === "A") {
      node.setAttribute("target", "_blank");
      node.setAttribute("rel", "noopener noreferrer");
    }
  });
  hookRegistered = true;
}

// The allowlist is intentionally narrow — block-level sectioning (`section`,
// `article`), tables, images, and media elements are all rejected. `span`
// and `div` remain because Calibre `comments` and LibraryThing summaries
// legitimately ship prose wrapped in either to carry alignment / class
// hooks from the source editor. Dropping them would strip visible
// punctuation spacing on real content. `h1`-`h4` are preserved because
// Calibre-authored descriptions (and some LibraryThing summaries copied
// from publisher-supplied HTML) use small headings to separate sections
// such as "About the Author" or "Reviews" within a single `comments`
// blob. All attributes other than the ones in ALLOWED_ATTR are dropped
// regardless of tag, so keeping span/div/h1-h4 does not re-open a
// class/style injection vector.
const ALLOWED_TAGS = [
  "p",
  "br",
  "em",
  "strong",
  "i",
  "b",
  "a",
  "ul",
  "ol",
  "li",
  "blockquote",
  "code",
  "span",
  "div",
  "h1",
  "h2",
  "h3",
  "h4",
];

const ALLOWED_ATTR = ["href", "title", "target", "rel"];

function SafeHtml({ html, fallback, className }: SafeHtmlProps) {
  ensureAnchorHook();

  const trimmed = (html ?? "").trim();
  // Memoize the sanitize call: DOMPurify walks the DOM on every invocation
  // and the result is deterministic for a given input. Keying on `html`
  // (not `trimmed`) lets us skip the trim comparison below on re-renders
  // with unchanged input.
  const safe = useMemo(() => {
    if (trimmed === "") return "";
    return DOMPurify.sanitize(html, {
      ALLOWED_TAGS,
      ALLOWED_ATTR,
    });
  }, [html, trimmed]);

  // Two empty cases collapse to the same fallback:
  //   1. Input was empty / whitespace-only.
  //   2. Input was non-empty but sanitized to nothing (e.g. a string that
  //      was nothing but `<script>…</script>` or other disallowed tags).
  // Without (2), the component would render a zero-height styled div
  // which reads to users as "description loaded empty" — indistinguishable
  // from a layout glitch. A muted fallback line is the correct affordance.
  if (trimmed === "" || safe.trim() === "") {
    return (
      <p className="text-muted-foreground">{fallback ?? "No description"}</p>
    );
  }

  return (
    <div
      className={cn("prose prose-sm max-w-none", className)}
      dangerouslySetInnerHTML={{ __html: safe }}
    />
  );
}

export default SafeHtml;
