/**
 * @fileoverview Local ESLint plugin exposing lit-ledger's custom rules.
 *
 * Exports:
 *   - no-bare-path-input: forbid <Input>/<Textarea> placeholders that look
 *     like server-side filesystem paths. See ./no-bare-path-input.js for the
 *     rule implementation and .llm/skills/ui-path-inputs/SKILL.md for the
 *     rationale and escape-hatch policy.
 *   - require-source-badge: components that render `book.title` AND
 *     `book.source` must also render <SourceBadge>. See
 *     ./require-source-badge.js and .llm/skills/media-source-coverage/SKILL.md.
 *   - no-raw-dangerous-html: forbid raw dangerouslySetInnerHTML outside
 *     the canonical SafeHtml wrapper.
 *   - no-ad-hoc-button: forbid spans/divs styled to look like a button.
 *   - stat-card-must-link: every <StatCard> must have `to`, `as="static"`,
 *     or an ancestor <Link>/<a>. See ./stat-card-must-link.js.
 *   - detail-page-requires-backlink: allowlisted detail pages must render
 *     an absolute-path back-link or breadcrumb.
 *   - dashboard-density-cap: cap <Card> and <StatCard> counts inside
 *     pages/Dashboard.tsx so the page does not re-accrete widgets.
 *   - no-raw-data-error-text: forbid hardcoded "Failed to load"-style copy
 *     and `text-destructive` className on data-fetch error UI; require
 *     <DataErrorState>. See ./no-raw-data-error-text.js.
 *   - stat-card-zero-policy: every <StatCard> must declare its zero-count
 *     behavior via `hideWhenZero`, `showWhenZero`, or
 *     `data-stat-card-zero-policy`. See ./stat-card-zero-policy.js.
 *   - no-dom-query-optional-assertion: tests must assert queried DOM elements
 *     exist before reading attributes/classes/text from them.
 *   - no-raw-tab-roles: use the shared Tabs primitive instead of hand-rolled
 *     tab ARIA roles.
 *   - no-reactnode-in-paragraph: ReactNode values may contain block content,
 *     so don't render them directly inside `<p>`.
 *   - no-reactnode-truthiness: ReactNode values may be renderable falsy
 *     values, so optional render guards must use explicit nullish checks.
 */

import noBarePathInput from "./no-bare-path-input.js";
import requireSourceBadge from "./require-source-badge.js";
import noRawDangerousHtml from "./no-raw-dangerous-html.js";
import noAdHocButton from "./no-ad-hoc-button.js";
import statCardMustLink from "./stat-card-must-link.js";
import detailPageRequiresBacklink from "./detail-page-requires-backlink.js";
import dashboardDensityCap from "./dashboard-density-cap.js";
import noRawDataErrorText from "./no-raw-data-error-text.js";
import statCardZeroPolicy from "./stat-card-zero-policy.js";
import noDomQueryOptionalAssertion from "./no-dom-query-optional-assertion.js";
import noRawTabRoles from "./no-raw-tab-roles.js";
import noReactNodeInParagraph from "./no-reactnode-in-paragraph.js";
import noReactNodeTruthiness from "./no-reactnode-truthiness.js";

const plugin = {
  meta: {
    name: "lit-ledger",
  },
  rules: {
    "no-bare-path-input": noBarePathInput,
    "require-source-badge": requireSourceBadge,
    "no-raw-dangerous-html": noRawDangerousHtml,
    "no-ad-hoc-button": noAdHocButton,
    "stat-card-must-link": statCardMustLink,
    "detail-page-requires-backlink": detailPageRequiresBacklink,
    "dashboard-density-cap": dashboardDensityCap,
    "no-raw-data-error-text": noRawDataErrorText,
    "stat-card-zero-policy": statCardZeroPolicy,
    "no-dom-query-optional-assertion": noDomQueryOptionalAssertion,
    "no-raw-tab-roles": noRawTabRoles,
    "no-reactnode-in-paragraph": noReactNodeInParagraph,
    "no-reactnode-truthiness": noReactNodeTruthiness,
  },
};

export default plugin;
