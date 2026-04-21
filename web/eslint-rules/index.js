/**
 * @fileoverview Local ESLint plugin exposing lit-ledger's custom rules.
 *
 * Exports:
 *   - no-bare-path-input: forbid <Input>/<Textarea> placeholders that look
 *     like server-side filesystem paths. See ./no-bare-path-input.js for the
 *     rule implementation and .llm/skills/ui-path-inputs.md for the
 *     rationale and escape-hatch policy.
 *   - require-source-badge: components that render `book.title` AND
 *     `book.source` must also render <SourceBadge>. See
 *     ./require-source-badge.js and .llm/skills/media-source-coverage.md.
 */

import noBarePathInput from "./no-bare-path-input.js";
import requireSourceBadge from "./require-source-badge.js";
import noRawDangerousHtml from "./no-raw-dangerous-html.js";
import noAdHocButton from "./no-ad-hoc-button.js";

const plugin = {
    meta: {
        name: "lit-ledger",
    },
    rules: {
        "no-bare-path-input": noBarePathInput,
        "require-source-badge": requireSourceBadge,
        "no-raw-dangerous-html": noRawDangerousHtml,
        "no-ad-hoc-button": noAdHocButton,
    },
};

export default plugin;
