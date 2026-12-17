#!/usr/bin/env bash
set -euo pipefail

# Static check for the PowerShell `Get-Content -Raw` null-dereference bug class.
#
# Failure mode this guards against: PowerShell's `Get-Content -Raw` returns
# `[System.Management.Automation.Internal.AutomationNull]::Value` (NOT a plain
# `$null` and NOT an empty string) when the target file is EMPTY. Line-mode
# `Get-Content` likewise yields no value (AutomationNull) for an empty file.
# Any METHOD CALL on that result throws:
#     $markerText = (Get-Content -Path $markerFile -Raw).Trim()
#     #   -> You cannot call a method on a null-valued expression.
# This was the `dev-script-reliability-windows` crash at
# `scripts/dev.ps1.test.ps1:931`. The fix there is the null-safe helper family
# `Read-FileRawOrEmpty` / `Read-FileTrimmedOrEmpty` / `Wait-ForTrimmedFileContent`.
#
# EMPIRICAL SCOPE (verified on pwsh 7.6.2, the runtime this repo targets):
#   - METHOD calls on AutomationNull throw: `.Trim()`, `.IndexOf(...)`,
#     `.Split(...)`, `.Substring(...)`, `.ToLower()`, `.Replace(...)`,
#     `.Contains(...)`, etc. These are the footgun this scanner flags. The
#     line-mode index-then-method form `(Get-Content ...)[0].Trim()` /
#     `$lines[0].Trim()` throws too (indexing AutomationNull first throws
#     "Cannot index into a null array", and a non-empty file with a real first
#     line still calls a method that the scanner conservatively flags).
#   - `[string]` does NOT coerce AutomationNull to '' in EITHER of these shapes
#     (both THROW on a later/inline method call): an RHS-EXPRESSION cast
#     `$c = [string](Get-Content ... -Raw)` (and the inline
#     `[string](Get-Content ... -Raw).Trim()`), and a REBIND
#     `$c = Get-Content ... -Raw; $c = [string]$c`. The ONLY string-producing
#     form that is safe in every scope is the ARRAY-WRAP cast
#     `[string]@(Get-Content ...)` — the `@()` builds an empty array first, and
#     `[string]@()` -> '' (the `@` is REQUIRED). A `[string]` / `[System.String]`
#     TYPED-VARIABLE DECLARATION may coerce at script top level, but inside
#     functions/scriptblocks AutomationNull survives; this scanner treats bare
#     typed declarations as risky unless an explicit guard follows.
#   - PROPERTY access does NOT throw: AutomationNull `.Length` -> 0,
#     `.Count` -> 0. So `.Length`/`.Count` are NOT flagged (PowerShell
#     special-cases them). `.Count`/`.Length` plus index access on
#     collection-returning helpers are the ARRAY-UNROLLING scanner's concern
#     (scripts/ps1-array-unrolling-contracts.test.sh), not this one.
#   - NULL-TOLERANT operators do NOT throw and are NOT method calls, so they are
#     never matched: `-match`, `-replace`, `-notmatch`, `-eq`, `-ne`, `-like`,
#     `-split`, `-join`, the pipeline (`$raw | ConvertFrom-Json`), string
#     interpolation (`"val=$raw"`), and passing `$raw` as a command argument.
#
# Get-Content has built-in aliases `gc`, `cat`, and `type`; every shape above
# applies verbatim to those, so the candidate detection word-boundary matches
# all four cmdlet spellings.
#
# Safe forms the scanner MUST NOT flag (documented in .llm/context.md):
#   - `@(Get-Content ...)` array-wrap (used when only `.Count`/iteration matters).
#   - `[string]@(Get-Content ...)` make-string-of-array-wrap (the `@` is
#     REQUIRED; `[string]@()` -> '').
#   - explicit guard `if ($null -eq $x) { $x = '' }` (or `if ($x -eq $null)`)
#     appearing before any method use of `$x`; or a reassignment of `$x` to an
#     independent value (`$x = '...'`, `$x = @(...)`, the guarded
#     `$x = if ($null -eq $x) { '' } else { $x }`, etc).
#   - the `Read-File*OrEmpty` helper family (whose `Get-Content` read is already
#     null-guarded before any method call).
# Forms that LOOK like a fix but are NOT, so the scanner DOES flag them: a bare
# `[string](Get-Content ... -Raw)` RHS-expression cast and a `$x = [string]$x`
# rebind (both leave AutomationNull and throw on the method call).
#
# DESIGN DECISION: this scanner flags METHOD calls only, never property access.
# Property access on AutomationNull is safe in PowerShell (returns 0 for the two
# properties that matter, .Length/.Count), and flagging it would both
# false-positive AND collide with the array-unrolling scanner's domain. The two
# scanners are deliberately disjoint: array-unrolling owns `.Count`/`.Length`/
# `[N]` on collection-returning helpers; this scanner owns `.Method(...)` on
# possibly-AutomationNull `Get-Content` reads (including a `[N]`-indexed
# method call `$lines[0].Method(`, which is the null/AutomationNull crash, not
# the array-unrolling `.Count`/`[N]` consumption that the sibling scanner owns).
#
# Pure-bash implementation (no pwsh required) so the test runs in the same
# `bash scripts/*.test.sh` lane the rest of the contract suite uses. For each
# tracked .ps1/.psm1 it scans WORKING-TREE bytes (LF-normalized) when the path
# is modified in the working tree, and INDEX bytes (`git show ":$path"`) when
# the path is pristine — see the sweep loop below for why. Both reads are
# autocrlf-immune; CI scans committed bytes, which is authoritative.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/lib/contract-assertions.sh
source "$SCRIPT_DIR/lib/contract-assertions.sh"

REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$REPO_ROOT"

ps1nsf_trim_var() {
    local -n _value_ref="$1"
    _value_ref="${_value_ref#"${_value_ref%%[![:space:]]*}"}"
    _value_ref="${_value_ref%"${_value_ref##*[![:space:]]}"}"
}

# ps1nsf_blank_quoted_spans replaces the CONTENTS (and delimiters) of every
# double-quoted "..." and single-quoted '...' run on a line with neutral filler
# (`_`), leaving everything OUTSIDE the quotes byte-for-byte intact (including
# the run's length, so column offsets are preserved). This is run on each line
# BEFORE comment-stripping and the `Get-Content`/method pattern matching so a
# `.Method(` or a `$x = Get-Content` token that lives ONLY inside a string
# literal is not matched: PowerShell never executes a method written inside a
# string, so flagging it is a false-positive that would wrongly BLOCK valid code
# (e.g. `$s = "$raw.Trim()"` interpolates `$raw` then appends the LITERAL text
# `.Trim()` — no method runs). A REAL method call OUTSIDE any string on the same
# line is untouched and still detected (e.g. in `$x = $raw.Trim(); $y = "noise"`
# only `"noise"` is blanked, so the real `.Trim()` still flags). The cmdlet
# token in `Get-Content "$path" -Raw` sits OUTSIDE the quotes, so only the
# quoted arg is blanked and the read is still recognized.
#
# PowerShell escapes an embedded quote two ways, BOTH modeled here:
#   - DOUBLING the delimiter (`""` inside a double-quoted string, `''` inside a
#     single-quoted string) — NOT with a backslash — so a doubled delimiter is
#     consumed as an in-string escaped quote that does not terminate the run.
#     This applies to BOTH quote kinds.
#   - the BACKTICK escape, which applies INSIDE double-quoted strings ONLY: a
#     backtick escapes the NEXT character, so `" yields a literal " (it does NOT
#     close the string), `` yields a literal `, `t a tab, etc. (verified pwsh
#     7.6.2: "a`"b" is the 3-char string a"b). The blanker therefore consumes a
#     backtick plus the following char as an escaped pair while inside a
#     double-quoted run. Single-quoted strings have NO backtick escape — there
#     the backtick is a literal char and the next `'` still closes the string
#     (verified: 'x`' is the 2-char string x` and the trailing ' terminates it),
#     so the backtick handling is gated on the double-quote delimiter.
#
# RESIDUAL (documented honestly — the modeled escapes do NOT extend to a
# blanket "only-eliminates-false-positives" guarantee): the two standard
# single-line string forms are modeled EXACTLY — single/double quotes with their
# doubled-delimiter escapes and the double-quote backtick escape (so a real
# footgun later on the SAME physical line is never swallowed by a mis-tracked
# escape; the backtick fail-OPEN that this note used to deny is now closed). What
# remains UNMODELED is the MULTI-LINE HERE-STRING (`@"..."@` / `@'...'@`): the
# blanker is line-based and has no here-string state, so it treats each body line
# as ordinary code and lets bare `"`/`'` inside the body toggle the quote state
# arbitrarily. That mis-segmentation is NOT a pure false-positive engine — it can
# leave a genuine string body looking like code (a spurious FLAG, fail-CLOSED) OR,
# when an unbalanced body quote bleeds the blank/unblank spans, blank text that is
# actually code and thereby HIDE a real footgun (a FALSE-NEGATIVE, fail-OPEN). So
# do NOT claim an impossible "only-eliminates-false-positives, never a
# false-negative" invariant for the unmodeled here-string form: it can fail OPEN.
# This residual is acceptable here because NO tracked .ps1/.psm1 wraps a
# Get-Content read (or a method call on one) in a here-string — verified by sweep
# (here-string openers exist only in unrelated stub/script bodies), so the
# here-string gap cannot mask a real Get-Content null-deref in this repo. The
# whole-`#` comment-strip in record_ps1_getcontent_null_safety_violations carries
# the same line-based here-string caveat.
ps1nsf_blank_quoted_spans() {
    local -n _out_ref="$1"
    local s="$2"
    local n=${#s} i=0 ch nxt out="" in_quote="" q
    while (( i < n )); do
        ch="${s:i:1}"
        if [[ -z "$in_quote" ]]; then
            if [[ "$ch" == '"' || "$ch" == "'" ]]; then
                in_quote="$ch"
                out+="_" # blank the opening delimiter
                i=$((i + 1))
            else
                out+="$ch"
                i=$((i + 1))
            fi
        else
            q="$in_quote"
            if [[ "$q" == '"' && "$ch" == '`' ]]; then
                # Backtick is the escape char INSIDE a double-quoted string: it
                # escapes the NEXT character (verified pwsh 7.6.2: `" -> literal
                # ", `` -> literal `, `t -> tab). Crucially `" does NOT close the
                # string, so we must consume BOTH the backtick and the escaped
                # char (blanking both) and stay in-string — otherwise a real
                # method later on the same physical line is swallowed by an odd
                # quote-state and missed (a fail-OPEN). A trailing backtick with
                # no following char (i+1 past EOL) blanks just the backtick.
                # NOTE: backtick is NOT an escape inside SINGLE-quoted strings
                # (there the only escape is the doubled '' delimiter), so this
                # branch is gated on the double-quote delimiter.
                if (( i + 1 < n )); then
                    out+="__"
                    i=$((i + 2))
                else
                    out+="_"
                    i=$((i + 1))
                fi
            elif [[ "$ch" == "$q" ]]; then
                nxt="${s:i+1:1}"
                if [[ "$nxt" == "$q" ]]; then
                    # Doubled delimiter == escaped quote inside the string: blank
                    # both characters and stay in-string.
                    out+="__"
                    i=$((i + 2))
                else
                    # Closing delimiter: blank it and leave the string.
                    out+="_"
                    in_quote=""
                    i=$((i + 1))
                fi
            else
                out+="_"
                i=$((i + 1))
            fi
        fi
    done
    _out_ref="$out"
}

# Get-Content and its built-in aliases. PowerShell ships `gc`, `cat`, and
# `type` as aliases for `Get-Content`, so the same empty-file footgun applies
# verbatim to `(gc ... -Raw).Trim()`, `$x = cat ...; $x.Trim()`, etc. The
# alternation is consumed as an ERE fragment; every call site word-boundary
# anchors it with `[^A-Za-z0-9_-]` (or `^`/`$`) so `gcm`, `category`,
# `Get-ContentLength`, `typeof` are NOT matched.
PS1NSF_GETCONTENT_ALT='Get-Content|gc|cat|type'

# ps1nsf_segment_has_getcontent reports whether a (comment-stripped) code
# segment contains a `Get-Content` token (or one of its aliases gc/cat/type).
# Used to decide whether a line is even a candidate before the more expensive
# shape analysis.
ps1nsf_segment_has_getcontent() {
    [[ "$1" =~ (^|[^A-Za-z0-9_-])($PS1NSF_GETCONTENT_ALT)([^A-Za-z0-9_-]|$) ]]
}

# ps1nsf_is_safe_wrapped_getcontent reports whether the `Get-Content`
# occurrence in the segment is immediately preceded by a documented safe
# wrapper applied to the Get-Content subexpression, making a downstream method
# call a documented safe (no-throw) form so the assignment is exempt.
#
# CRITICAL (verified on pwsh 7.6.2): the ONLY safe "make-string" wrappers are
# the `@`-BEARING forms. A bare `[string](Get-Content ... -Raw)` does NOT
# coerce `[AutomationNull]::Value` to `''` (the cast passes the AutomationNull
# through unchanged), so a later method call STILL throws — that shape is NOT
# safe and must NOT be exempted here. `[string]@(Get-Content ...)` IS safe
# because `@()` builds an empty array first and `[string]@()` -> `''`.
#
# Matches (after optional `$var =`):
#   @(Get-Content ...               |  @( Get-Content ...        (array-wrap)
#   [string]@(Get-Content ...       |  [string] @( Get-Content   (cast of @())
# Deliberately NOT matched (still-throwing, so the caller must flag it):
#   [string](Get-Content ... -Raw)  — no `@`; AutomationNull survives the cast.
ps1nsf_is_safe_wrapped_getcontent() {
    local segment="$1"
    # Strip a leading `$var =` / `[type]$var =` assignment prefix so the
    # wrapper check sees the right-hand side.
    local rhs="$segment"
    if [[ "$rhs" =~ ^[[:space:]]*(\[[^]]*\][[:space:]]*)?\$[A-Za-z_][A-Za-z0-9_]*[[:space:]]*=[[:space:]]*(.*)$ ]]; then
        rhs="${BASH_REMATCH[2]}"
    fi
    ps1nsf_trim_var rhs
    # `[string]@(` — cast of an array-wrap. The `@` is REQUIRED: it builds an
    # empty array on an empty file, and `[string]@()` -> `''` (no-throw).
    if [[ "$rhs" =~ ^\[[Ss]tring\][[:space:]]*@\([[:space:]]*($PS1NSF_GETCONTENT_ALT)([^A-Za-z0-9_-]|$) ]]; then
        return 0
    fi
    # Bare `@(` array-wrap directly wrapping the Get-Content subexpression.
    if [[ "$rhs" =~ ^@\([[:space:]]*($PS1NSF_GETCONTENT_ALT)([^A-Za-z0-9_-]|$) ]]; then
        return 0
    fi
    return 1
}

# ps1nsf_inline_method_on_getcontent reports whether the segment contains an
# INLINE method call on a Get-Content (or gc/cat/type alias) subexpression:
#     (Get-Content ...).Trim()
#     (Get-Content ... -Raw).Split(',')
#     (Get-Content ...)[0].Trim()          (line-mode index-then-method)
# The closing `)` of the Get-Content subexpression — optionally followed by a
# `[N]` index — is immediately followed by `.Word(` (a METHOD call — note the
# trailing `(`). Only an `@(` array-wrap or a `[string]@(` cast-of-array-wrap
# immediately before the `(Get-Content` is a documented safe form and is NOT
# flagged; a bare `[string](Get-Content ... -Raw)` is NOT safe (the cast does
# not coerce AutomationNull to '') and IS flagged.
#
# Returns 0 and prints the matched method name when an UNSAFE inline chain is
# found; returns 1 otherwise.
ps1nsf_inline_method_on_getcontent() {
    local segment="$1"
    # Walk every Get-Content/alias occurrence. For each, find the
    # subexpression's matching close paren and test whether `.Word(` (allowing
    # an optional `[N]` index between) follows it. We do not need a full paren-
    # matcher for the repo's call shapes: the canonical footgun is
    # `(Get-Content ...).Method(` where the Get-Content args contain no nested
    # parens of their own beyond the cmdlet call. We scan the tail after the
    # cmdlet for the FIRST `)[N]?.<word>(` close-then-method, allowing balanced
    # inner parens.
    local rest="$segment"
    local before head depth ch i n method_char tail full
    # Word-boundary-anchored alias matcher. The leading/trailing boundary groups
    # keep the split point correct so `before` ends exactly at the cmdlet token
    # and `head` resumes at its argument text.
    while [[ "$rest" =~ (^|[^A-Za-z0-9_-])($PS1NSF_GETCONTENT_ALT)([^A-Za-z0-9_-]|$) ]]; do
        # `=~` matched the leftmost position, so the first literal occurrence of
        # the full match is the match site. Reconstruct the split around it:
        #   before = <text up to the match> + <leading boundary char>
        #   head   = <trailing boundary char> + <text after the match>
        # Keeping the trailing boundary in `head` preserves the arg separator
        # (e.g. the space before `-Raw`) and the leading boundary in `before`
        # preserves any `(` / `[string]@(` wrapper character.
        full="${BASH_REMATCH[0]}"
        before="${rest%%"$full"*}${BASH_REMATCH[1]}"
        head="${BASH_REMATCH[3]}${rest#*"$full"}"
        # Determine whether THIS occurrence sits inside a `(` that is preceded
        # by a safe `@(` or `[string]@(` wrap — if so it is a safe form; skip
        # it. We look at the characters of `before` just left of the opening
        # paren. A bare `[string](` is NOT safe and is intentionally not skipped.
        local lead="$before"
        ps1nsf_trim_var lead
        if [[ "$lead" =~ (^|[^A-Za-z0-9_])(@|\[[Ss]tring\][[:space:]]*@)\($ ]]; then
            # Safe-wrapped inline subexpression: skip this occurrence.
            rest="$head"
            continue
        fi
        # Now find a `).<word>(` after the args. Scan `head` for the first
        # close-paren whose paren-depth returns to <= 0 relative to the opening
        # `(` that wrapped the cmdlet (depth starts at 1 for a parenthesised
        # call). To stay robust to the un-parenthesised assignment form (which
        # has no inline chain anyway), we require the subexpression to have been
        # parenthesised: `before` must end with `(`.
        if [[ "${before: -1}" != "(" ]]; then
            rest="$head"
            continue
        fi
        depth=1
        n=${#head}
        tail=""
        for ((i = 0; i < n; i++)); do
            ch="${head:i:1}"
            if [[ "$ch" == "(" ]]; then
                depth=$((depth + 1))
            elif [[ "$ch" == ")" ]]; then
                depth=$((depth - 1))
                if (( depth == 0 )); then
                    tail="${head:i+1}"
                    break
                fi
            fi
        done
        if [[ -n "$tail" ]]; then
            # A METHOD call is `.Word(`. An optional `[N]` index may sit between
            # the close-paren and the `.Word(` for the line-mode form
            # `(Get-Content ...)[0].Trim()`. A bare `.Word` (no `(`) is a
            # property access, which is null-safe, so it is NOT flagged.
            if [[ "$tail" =~ ^(\[[0-9]+\])?\.([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*\( ]]; then
                method_char="${BASH_REMATCH[2]}"
                printf '%s\n' "$method_char"
                return 0
            fi
        fi
        rest="$head"
    done
    return 1
}

# record_ps1_getcontent_null_safety_violations scans one .ps1 file (passed as a
# flat list of LF-normalized lines) for the two footgun shapes:
#   1. inline `(Get-Content ...).Method(`
#   2. assign-then-method: `$v = Get-Content ...` then `$v.Method(` within a
#      bounded look-ahead, with no intervening guard / reassignment / wrap.
record_ps1_getcontent_null_safety_violations() {
    local path="$1"
    shift

    local lines=("$@")
    local nl=${#lines[@]}
    if (( nl == 0 )); then
        return 0
    fi

    # Per line, in order:
    #   1. BLANK QUOTED SPANS — replace the contents+delimiters of `"..."` and
    #      `'...'` runs with neutral filler so a `.Method(` or `$x = Get-Content`
    #      that lives only INSIDE a string literal is not pattern-matched (a
    #      false-positive that would wrongly BLOCK valid code; PowerShell never
    #      executes a method written inside a string). A real method call outside
    #      any string on the same line is untouched and still detected. See
    #      ps1nsf_blank_quoted_spans for the doubled-delimiter AND double-quote
    #      backtick escape handling, and the documented MULTI-LINE here-string
    #      residual (unmodeled; can fail either way — a spurious flag OR a
    #      fail-OPEN miss — but no tracked .ps1 wraps a Get-Content read in one).
    #   2. COMMENT-STRIP — drop from the first `#`. Done AFTER quote-blanking so a
    #      `#` that sits inside a string literal (now filler) no longer truncates
    #      the line, while a REAL trailing `# comment` (outside any quote) still
    #      is stripped. We use a conservative whole-`#` strip identical to the
    #      array-unrolling scanner; a `#` inside an unmodeled here-string body is
    #      vanishingly rare in these scripts and would only ever SUPPRESS
    #      detection (fail-open on a comment), never false-positive.
    local scan_lines=()
    local i blanked
    for ((i = 0; i < nl; i++)); do
        ps1nsf_blank_quoted_spans blanked "${lines[$i]}"
        scan_lines+=("${blanked%%#*}")
    done

    local line_no stripped statements statement trimmed method var
    local j forward access stmt_idx
    local rhs assign_var

    for ((i = 0; i < nl; i++)); do
        line_no=$((i + 1))
        stripped=${scan_lines[$i]}

        IFS=';' read -r -a statements <<<"$stripped"
        for ((stmt_idx = 0; stmt_idx < ${#statements[@]}; stmt_idx++)); do
            statement="${statements[$stmt_idx]}"
            trimmed=$statement
            ps1nsf_trim_var trimmed
            if [[ -z "$trimmed" ]]; then
                continue
            fi
            if ! ps1nsf_segment_has_getcontent "$trimmed"; then
                continue
            fi

            # --- Shape 1: inline method call on a Get-Content subexpression. ---
            if method=$(ps1nsf_inline_method_on_getcontent "$trimmed"); then
                contract_record_failure \
                    "PowerShell Get-Content null-deref risk: inline .${method}() called on a (Get-Content ...) result at $path:$line_no; Get-Content -Raw/line-mode yields AutomationNull/no content for an empty file (compares equal to \$null) and .${method}() throws. Guard first: \$x = Get-Content ...; if (\$null -eq \$x) { \$x = '' }; \$x.${method}() — or use @(...) / [string]@(...) (note the required @)." \
                    "$path" \
                    "getcontent-null-safety" \
                    "line $line_no inline .${method}()"
                continue
            fi

            # --- Shape 2: assignment of a Get-Content result to a variable. ---
            # `$var = Get-Content ...` (no leading $(, no @( wrap).
            if [[ ! "$trimmed" =~ ^(\[[^]]*\][[:space:]]*)?\$([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*=[[:space:]]*(.*)$ ]]; then
                continue
            fi
            assign_var="${BASH_REMATCH[2]}"
            rhs="${BASH_REMATCH[3]}"
            ps1nsf_trim_var rhs
            # An `@(Get-Content...)` or `[string]@(Get-Content...)` RHS is a
            # documented safe form (the `@` is REQUIRED), so it is exempted
            # here and never tracked for a later method call.
            if ps1nsf_is_safe_wrapped_getcontent "$trimmed"; then
                continue
            fi
            # The RHS must be a possibly-AutomationNull read for this to be a
            # tracked assign-then-method candidate. Two RHS shapes qualify:
            #   (1) a bare cmdlet head `Get-Content ...` / `gc ...` / ... ; and
            #   (2) an RHS-EXPRESSION `[string]` cast WITHOUT `@`,
            #       `[string](Get-Content ...)` — verified to pass AutomationNull
            #       through unchanged (the safe `[string]@(...)` form was already
            #       exempted by ps1nsf_is_safe_wrapped_getcontent above, so any
            #       `[string](` reaching here is the un-wrapped, still-null cast).
            # Shape (2) is the BLOCKER `flags_string_cast_assign` case: the cast
            # does NOT fix the null, so the later `$var.Method(` still throws.
            if [[ ! "$rhs" =~ ^($PS1NSF_GETCONTENT_ALT)([^A-Za-z0-9_-]|$) ]] &&
                [[ ! "$rhs" =~ ^\[([Ss]ystem\.)?[Ss]tring\][[:space:]]*\([[:space:]]*($PS1NSF_GETCONTENT_ALT)([^A-Za-z0-9_-]|$) ]]; then
                continue
            fi
            # NOT EXEMPTED: a `[string]` / `[System.String]` TYPED-VARIABLE
            # DECLARATION at the assignment target (`[string]$x = Get-Content
            # ... -Raw`). PowerShell's variable-conversion machinery converts
            # `[AutomationNull]::Value` to `''` only at SCRIPT TOP LEVEL; INSIDE
            # a function/scriptblock the assigned value stays AutomationNull and
            # a later `$x.Method(` THROWS (verified pwsh 7.6.2, 0-byte file, in a
            # `function`: `[string]$c = Get-Content empty -Raw; $c.ToLower()` ->
            # "You cannot call a method on a null-valued expression"). The
            # scanner cannot reliably tell true top-level scope from inside a
            # function, so the SOUND + CONSERVATIVE choice is to track the
            # typed-declared var like any other possibly-null read and let the
            # Shape-2 look-ahead flag a later unguarded `$x.Method(`. The
            # universally-safe fixes the diagnostic recommends — an explicit
            # `if ($null -eq $x) { $x = '' }` guard, or `@(...)` /
            # `[string]@(...)` — work in ALL scopes and still clear the look-ahead
            # (the guard/reassignment exceptions below fire on them), so a guarded
            # `[string]$x = ...; if ($null -eq $x) { $x = '' }; $x.Method(` stays
            # SAFE while the bare typed-decl is correctly flagged.

            var="$assign_var"

            # --- Shape 2a: SAME-LINE assign-then-method. ---
            # The look-ahead below only scans LATER physical lines, but a
            # `;`-joined assignment and method-on-that-var on the SAME physical
            # line also THROWS (verified pwsh 7.6.2, 0-byte, in-function:
            # `$raw = Get-Content -Raw; $x = $raw.Trim()` -> throws). Scan the
            # statements that follow the current one on THIS line for an unguarded
            # `$var(\[N\])?.Method(`, applying the same guard / reassignment
            # exceptions, before deferring to the multi-line look-ahead.
            local k same_line_stmt same_line_method=""
            local same_line_handled=0
            for ((k = stmt_idx + 1; k < ${#statements[@]}; k++)); do
                same_line_stmt="${statements[$k]}"
                # METHOD call on $var on a later same-line statement (checked
                # before the reassignment/guard breaks so `$var = $var.Trim()`
                # split across `;` is still caught).
                if [[ "$same_line_stmt" =~ \$${var}(\[[0-9]+\])?\.([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*\( ]]; then
                    same_line_method="${BASH_REMATCH[2]}"
                    contract_record_failure \
                        "PowerShell Get-Content null-deref risk: \$$var = Get-Content ... at $path:$line_no is method-called via \$$var.${same_line_method}() on the SAME line ($path:$line_no) with no \$null guard; Get-Content -Raw/line-mode yields AutomationNull/no content for an empty file (compares equal to \$null) and .${same_line_method}() throws. Guard before first use: if (\$null -eq \$$var) { \$$var = '' } — or use @(...) / [string]@(...) (note the required @)." \
                        "$path" \
                        "getcontent-null-safety" \
                        "line $line_no same-line (var=\$$var method=.${same_line_method}())"
                    same_line_handled=1
                    break
                fi
                # GUARD: explicit null check on $var on a same-line statement
                # clears the risk (`...; if ($null -eq $var) { $var = '' }; ...`).
                if [[ "$same_line_stmt" =~ \$${var}[[:space:]]*-eq[[:space:]]*\$null ]] ||
                    [[ "$same_line_stmt" =~ \$null[[:space:]]*-eq[[:space:]]*\$${var} ]]; then
                    same_line_handled=1
                    break
                fi
                # REASSIGNMENT of $var to an INDEPENDENT value clears the risk,
                # EXCEPT a bare string-cast rebind `$var = [string]$var` (passes
                # AutomationNull through unchanged — must NOT clear).
                if [[ "$same_line_stmt" =~ ^[[:space:]]*\$${var}[[:space:]]*=[[:space:]]*\[([Ss]ystem\.)?[Ss]tring\][[:space:]]*\$${var}[[:space:]]*$ ]]; then
                    : # cast-rebind leaves AutomationNull; do not treat as a clear
                elif [[ "$same_line_stmt" =~ ^[[:space:]]*(\[[^]]*\][[:space:]]*)?\$${var}[[:space:]]*= ]]; then
                    same_line_handled=1
                    break
                fi
            done
            # If a same-line statement flagged or cleared the var, do not also run
            # the multi-line look-ahead for this assignment.
            if (( same_line_handled == 1 )); then
                continue
            fi

            # Look ahead for an UNGUARDED method call `$var.Word(` on the
            # variable. Unlike the array-unrolling scanner (whose .Count check
            # is almost always on the very next line), a Get-Content read may be
            # method-called many statements later in the same scope (e.g.
            # dev.ps1.test.ps1 assigns at one line and calls .IndexOf 40 lines
            # down). So we scan to the END OF THE ENCLOSING SCOPE rather than
            # stopping at the first blank line: track brace depth relative to
            # the assignment line and stop when it drops below baseline (scope
            # exit), on a `function` keyword, or on a $null-guard / reassignment
            # of $var (either of which clears the possibly-$null binding). A
            # generous absolute cap bounds pathological files.
            access=""
            local depth_rel=0 open_count close_count fwd_no_open fwd_no_close
            for ((j = i + 1; j < nl && j < i + 400; j++)); do
                forward=${scan_lines[$j]}

                # METHOD call on $var: `$var.Word(` (note the trailing `(`), or
                # the line-mode index-then-method form `$var[N].Word(`.
                # Property access (`$var.Length`, no `(`) is null-safe and NOT
                # flagged. Checked BEFORE the reassignment break so a
                # self-referential `$var = $var.Trim()` is still caught.
                if [[ "$forward" =~ \$${var}(\[[0-9]+\])?\.([A-Za-z_][A-Za-z0-9_]*)[[:space:]]*\( ]]; then
                    access="${BASH_REMATCH[2]}"
                    method="$access"
                    contract_record_failure \
                        "PowerShell Get-Content null-deref risk: \$$var = Get-Content ... at $path:$line_no is method-called via \$$var.${method}() at $path:$((j + 1)) with no \$null guard; Get-Content -Raw/line-mode yields AutomationNull/no content for an empty file (compares equal to \$null) and .${method}() throws. Guard before first use: if (\$null -eq \$$var) { \$$var = '' } — or use @(...) / [string]@(...) (note the required @)." \
                        "$path" \
                        "getcontent-null-safety" \
                        "line $line_no -> line $((j + 1)) (var=\$$var method=.${method}())"
                    break
                fi

                # A `function` keyword opens an unrelated scope; stop.
                if [[ "$forward" =~ ^[[:space:]]*function[[:space:]]+ ]]; then
                    break
                fi
                # GUARD: explicit null check on $var clears the risk.
                #   if ($null -eq $var) ...   |   if ($var -eq $null) ...
                if [[ "$forward" =~ \$${var}[[:space:]]*-eq[[:space:]]*\$null ]] ||
                    [[ "$forward" =~ \$null[[:space:]]*-eq[[:space:]]*\$${var} ]]; then
                    break
                fi
                # REASSIGNMENT of $var to an INDEPENDENT value (e.g. `$var = ''`,
                # `$var = 'literal'`, `$var = @(...)`, `$var = Other-Thing`, or
                # the guarded `$var = if ($null -eq $var) { '' } else { $var }`)
                # clears the risk — the original possibly-$null binding no longer
                # reaches any later method call. (A self-referential
                # `$var = $var.Trim()` was already flagged by the method check
                # above, which runs first.)
                #
                # EXCEPTION: a bare string-cast REBIND `$var = [string]$var`
                # (also `[String]`/`[System.String]`, with optional spaces) does
                # NOT clear the risk — an RHS-expression `[string]` cast passes
                # `[AutomationNull]::Value` through UNCHANGED (verified on pwsh
                # 7.6.2: `$c = Get-Content emptyFile -Raw; $c = [string]$c;
                # $c.ToLower()` THROWS). So we must NOT break on it; the loop
                # continues and a later `$var.Method(` is still flagged. (Distinct
                # from a `[string]$var = Get-Content` TYPED DECLARATION at the
                # original assignment, which is NOT a universal safe form inside
                # functions/scriptblocks and is flagged unless explicitly guarded.)
                if [[ "$forward" =~ ^[[:space:]]*\$${var}[[:space:]]*=[[:space:]]*\[([Ss]ystem\.)?[Ss]tring\][[:space:]]*\$${var}[[:space:]]*$ ]]; then
                    : # cast-rebind leaves AutomationNull; do not treat as a clear
                elif [[ "$forward" =~ ^[[:space:]]*(\[[^]]*\][[:space:]]*)?\$${var}[[:space:]]*= ]]; then
                    break
                fi

                # Scope tracking: stop once we leave the block that contained the
                # assignment. Count braces on this line; when the running total
                # of (open - close) since the assignment goes negative, the
                # enclosing block has closed.
                fwd_no_open=${forward//\{/}
                fwd_no_close=${forward//\}/}
                open_count=$(( ${#forward} - ${#fwd_no_open} ))
                close_count=$(( ${#forward} - ${#fwd_no_close} ))
                depth_rel=$(( depth_rel + open_count - close_count ))
                if (( depth_rel < 0 )); then
                    break
                fi
            done
        done
    done
}

write_ps1_getcontent_null_safety_selftest_fixture() {
    local name="$1"
    local path="$2"

    case "$name" in
        flags_inline_trim)
            cat >"$path" <<'EOF'
$markerText = (Get-Content -Path $markerFile -Raw).Trim()
EOF
            ;;
        flags_inline_split_linemode)
            cat >"$path" <<'EOF'
$parts = (Get-Content -Path $file).Split(',')
EOF
            ;;
        flags_assign_then_trim)
            cat >"$path" <<'EOF'
$raw = Get-Content -Path $file -Raw
$value = $raw.Trim()
EOF
            ;;
        flags_assign_then_indexof)
            cat >"$path" <<'EOF'
$contents = Get-Content -Path $devScript -Raw
$idx = $contents.IndexOf('token')
EOF
            ;;
        flags_assign_then_method_after_unrelated_line)
            cat >"$path" <<'EOF'
$raw = Get-Content -Path $file -Raw
Write-Host 'reading file'
$value = $raw.Substring(0, 3)
EOF
            ;;
        flags_inline_literalpath)
            cat >"$path" <<'EOF'
$text = (Get-Content -LiteralPath $p -Raw -Encoding UTF8).Replace('a', 'b')
EOF
            ;;
        flags_string_cast_inline)
            # BLOCKER: `[string](Get-Content -Raw).Trim()` parses as
            # `[string]((Get-Content -Raw).Trim())` — the .Trim() binds to the
            # AutomationNull Get-Content result BEFORE the cast and THROWS.
            cat >"$path" <<'EOF'
$markerText = [string](Get-Content -Path $markerFile -Raw).Trim()
EOF
            ;;
        flags_string_cast_assign)
            # BLOCKER: an RHS-expression `[string]` cast passes AutomationNull
            # through unchanged, so the later .IndexOf() THROWS.
            cat >"$path" <<'EOF'
$contents = [string](Get-Content -Path $file -Raw)
$idx = $contents.IndexOf('token')
EOF
            ;;
        flags_string_rebind)
            # BLOCKER: a `$x = [string]$x` rebind of a Get-Content read does NOT
            # coerce AutomationNull to '' — the later .ToLower() THROWS.
            cat >"$path" <<'EOF'
$contents = Get-Content -Path $file -Raw
$contents = [string]$contents
$lower = $contents.ToLower()
EOF
            ;;
        flags_inline_index_method)
            # MEDIUM: line-mode index-then-method `(Get-Content ...)[0].Trim()`
            # — indexing AutomationNull throws "Cannot index into a null array".
            cat >"$path" <<'EOF'
$first = (Get-Content -Path $file)[0].Trim()
EOF
            ;;
        flags_assign_then_index_method)
            # MEDIUM: assign-then-index-then-method `$lines[0].Trim()`.
            cat >"$path" <<'EOF'
$lines = Get-Content -Path $file
$first = $lines[0].Trim()
EOF
            ;;
        flags_inline_alias_gc)
            # MEDIUM: the `gc` alias for Get-Content hits the same footgun.
            cat >"$path" <<'EOF'
$markerText = (gc -Path $markerFile -Raw).Trim()
EOF
            ;;
        flags_inline_alias_cat)
            # MEDIUM: the `cat` alias for Get-Content hits the same footgun.
            cat >"$path" <<'EOF'
$markerText = (cat -Path $markerFile -Raw).Trim()
EOF
            ;;
        flags_assign_then_method_alias_type)
            # MEDIUM: the `type` alias, assign-then-method shape.
            cat >"$path" <<'EOF'
$contents = type -Path $file -Raw
$idx = $contents.IndexOf('token')
EOF
            ;;
        flags_same_line_assign_then_method)
            # HIGH (ROUND-2): a `;`-joined assignment and method-on-that-var on
            # the SAME physical line THROWS (verified pwsh 7.6.2, 0-byte file,
            # in-function: `$raw = Get-Content -Raw; $x = $raw.Trim()` -> "You
            # cannot call a method on a null-valued expression"). The multi-line
            # look-ahead only scans LATER lines, so this needs the same-line scan.
            cat >"$path" <<'EOF'
$raw = Get-Content -Path $file -Raw; $x = $raw.Trim()
EOF
            ;;
        flags_same_line_assign_then_method_after_unrelated)
            # HIGH (ROUND-2): same-line shape with an intervening UNRELATED
            # statement before the method call (verified pwsh 7.6.2, 0-byte file,
            # in-function: throws). The same-line scan must skip the unrelated
            # statement and still reach the `$raw.Substring(...)` method call.
            cat >"$path" <<'EOF'
$raw = Get-Content -Path $file -Raw; Write-Host 'hi'; $x = $raw.Substring(0, 3)
EOF
            ;;
        flags_typed_string_var_decl)
            # BLOCKER (ROUND-2): a `[string]` TYPED-VARIABLE DECLARATION coerces
            # AutomationNull -> '' ONLY at script top level; INSIDE a function /
            # scriptblock it stays AutomationNull and .ToLower() THROWS (verified
            # pwsh 7.6.2, 0-byte file, in a `function`: "You cannot call a method
            # on a null-valued expression"). The scanner can't prove true
            # top-level scope, so the sound choice is to FLAG the bare typed-decl.
            cat >"$path" <<'EOF'
[string]$contents = Get-Content -Path $file -Raw
$lower = $contents.ToLower()
EOF
            ;;
        flags_typed_string_var_decl_cast_rebind)
            # BLOCKER (ROUND-2, subsumed by the typed-decl tracking fix): a typed
            # declaration followed by a bare string-cast REBIND still leaves
            # AutomationNull (the rebind cast passes it through), so .ToLower()
            # THROWS in-function (verified pwsh 7.6.2, 0-byte). Confirms the now-
            # tracked typed-declared var is still flagged through a cast-rebind.
            cat >"$path" <<'EOF'
[string]$contents = Get-Content -Path $file -Raw
$contents = [string]$contents
$lower = $contents.ToLower()
EOF
            ;;
        allows_typed_string_var_decl_guarded)
            # SAFE control for the typed-decl fix: the universally-safe remedy —
            # an explicit `if ($null -eq $x) { $x = '' }` guard — clears the
            # look-ahead, so a guarded typed-decl is NOT flagged (verified pwsh
            # 7.6.2, 0-byte file, in a `function`: no throw). This proves flagging
            # the BARE typed-decl is correct guidance: the recommended fix works.
            cat >"$path" <<'EOF'
[string]$contents = Get-Content -Path $file -Raw
if ($null -eq $contents) { $contents = '' }
$lower = $contents.ToLower()
EOF
            ;;
        allows_string_arraywrap_cast)
            # SAFE: `[string]@(Get-Content -Raw)` — the @() builds an empty
            # array first and [string]@() -> '', so .Trim() is safe. The `@` is
            # the load-bearing character (without it the cast throws).
            cat >"$path" <<'EOF'
$contents = [string]@(Get-Content -Path $file -Raw)
$trimmed = $contents.Trim()
EOF
            ;;
        allows_array_wrap_assign)
            cat >"$path" <<'EOF'
$lines = @(Get-Content -Path $file)
$count = $lines.Count
EOF
            ;;
        allows_array_wrap_count_inline)
            cat >"$path" <<'EOF'
$lineCount = @(Get-Content $file.FullName).Count
EOF
            ;;
        allows_explicit_null_guard)
            cat >"$path" <<'EOF'
$contents = Get-Content -Path $file -Raw
if ($null -eq $contents) { $contents = '' }
$idx = $contents.IndexOf('token')
EOF
            ;;
        allows_explicit_null_guard_reversed)
            cat >"$path" <<'EOF'
$contents = Get-Content -Path $file -Raw
if ($contents -eq $null) { $contents = '' }
$idx = $contents.IndexOf('token')
EOF
            ;;
        allows_reassignment_before_method)
            cat >"$path" <<'EOF'
$content = Get-Content -LiteralPath $Path -Raw
$content = if ($null -eq $content) { '' } else { $content }
$trimmed = $content.Trim()
EOF
            ;;
        allows_match_operator)
            cat >"$path" <<'EOF'
$contextContent = Get-Content -Path $contextFile -Raw
if ($contextContent -notmatch 'Changelog Rules') { exit 1 }
EOF
            ;;
        allows_replace_operator)
            cat >"$path" <<'EOF'
$body = Get-Content -Path $file -Raw
$out = $body -replace 'a', 'b'
EOF
            ;;
        allows_pipeline_consumer)
            cat >"$path" <<'EOF'
$raw = Get-Content -LiteralPath $RegistryPath -Raw -Encoding UTF8
$obj = $raw | ConvertFrom-Json -AsHashtable
EOF
            ;;
        allows_argument_passing)
            cat >"$path" <<'EOF'
$existingText = Get-Content -Path $resolvedOutputPath -Raw
$norm = Normalize-FileText $existingText
EOF
            ;;
        allows_property_access_only)
            cat >"$path" <<'EOF'
$raw = Get-Content -Path $file -Raw
$len = $raw.Length
EOF
            ;;
        allows_helper_definition)
            cat >"$path" <<'EOF'
function Read-FileRawOrEmpty([string]$Path) {
    $content = Get-Content -LiteralPath $Path -Raw -ErrorAction Stop
    if ($null -eq $content) {
        return ''
    }
    return [string]$content
}
EOF
            ;;
        allows_foreach_linemode)
            cat >"$path" <<'EOF'
$lines = Get-Content -Path $file.FullName
foreach ($line in $lines) {
    Write-Host $line
}
EOF
            ;;
        allows_interpolation)
            cat >"$path" <<'EOF'
$raw = Get-Content -Path $file -Raw
Write-Host "contents: $raw"
EOF
            ;;
        allows_method_on_different_var)
            cat >"$path" <<'EOF'
$raw = Get-Content -Path $file -Raw
$other = 'literal'
$x = $other.Trim()
EOF
            ;;
        allows_same_line_guarded)
            # SAFE (ROUND-2): the same-line assign-then-method shape with an
            # explicit null guard between the assignment and the method call
            # (verified pwsh 7.6.2, 0-byte file, in-function: no throw). The
            # same-line scan must treat the guard as clearing the risk.
            cat >"$path" <<'EOF'
$raw = Get-Content -Path $file -Raw; if ($null -eq $raw) { $raw = '' }; $x = $raw.Trim()
EOF
            ;;
        allows_method_in_double_quoted_string)
            # SAFE (ROUND-3, string-literal blindness fix): a `.Method(` written
            # inside a DOUBLE-QUOTED string is never executed — the string just
            # interpolates `$raw` and appends the LITERAL text `.Trim()`. Verified
            # pwsh 7.6.2, 0-byte file, in-function: NO THROW ($s becomes the
            # literal ".Trim()"). The scanner must blank the quoted span so the
            # in-string `.Trim()` is not flagged.
            cat >"$path" <<'EOF'
$raw = Get-Content $p -Raw; $s = "$raw.Trim()"
EOF
            ;;
        allows_method_in_single_quoted_string)
            # SAFE (ROUND-3): a `.Method(` inside a SINGLE-QUOTED (wholly literal)
            # string is likewise never executed. Verified pwsh 7.6.2, 0-byte file,
            # in-function: NO THROW ($s becomes the literal '$raw.Trim()').
            cat >"$path" <<'EOF'
$raw = Get-Content $p -Raw; $s = '$raw.Trim()'
EOF
            ;;
        flags_real_method_with_trailing_string)
            # FLAG (ROUND-3): proves quote-blanking did NOT over-blank and disable
            # real detection — a genuine `$raw.Trim()` method call followed on the
            # SAME line by an unrelated string literal `$y = "noise"` still THROWS
            # on an empty file (verified pwsh 7.6.2, 0-byte file, in-function: "You
            # cannot call a method on a null-valued expression"). Only "noise" is
            # blanked; the real `.Trim()` outside the string is still flagged.
            cat >"$path" <<'EOF'
$raw = Get-Content $p -Raw; $x = $raw.Trim(); $y = "noise"
EOF
            ;;
        flags_real_method_after_backtick_escaped_string)
            # FLAG (ROUND-4, backtick fail-OPEN fix): PowerShell escapes an
            # embedded double-quote with a BACKTICK (`" yields a literal " and
            # does NOT close the string — verified pwsh 7.6.2: "a`"b" -> the
            # 3-char string a"b). The OLD blanker modeled only the doubled-quote
            # escape, so it treated `" as a CLOSING delimiter, leaving an odd
            # quote-state that swallowed the rest of the physical line and MISSED
            # the real `.Trim()` that follows (a FALSE-NEGATIVE / fail-OPEN). pwsh
            # THROWS on this (verified, 0-byte file, in-function: "You cannot call
            # a method on a null-valued expression"); after the fix the blanker
            # consumes the backtick-escaped quote and the genuine `$raw.Trim()`
            # OUTSIDE the (now fully blanked) string is flagged.
            cat >"$path" <<'EOF'
$raw = Get-Content $p -Raw
$s = "a`"b"; $x = $raw.Trim()
EOF
            ;;
        allows_method_in_backtick_escaped_double_quoted_string)
            # SAFE (ROUND-4): a `.Method(` written inside a double-quoted string
            # whose embedded quotes are BACKTICK-escaped (`" ... `") is still just
            # string text — the backtick-escaped quotes do NOT close the string,
            # so the ENTIRE RHS "x`"$raw.Trim()`"y" is ONE double-quoted string
            # that interpolates `$raw` (empty) and appends the LITERAL text
            # `".Trim()"`. Verified pwsh 7.6.2, 0-byte file, in-function: NO THROW
            # ($s becomes the literal x".Trim()"y). The fix must keep the whole
            # backtick-spanning string blanked so the in-string `.Trim()` is not
            # flagged (proves the backtick handling did not under-blank).
            cat >"$path" <<'EOF'
$raw = Get-Content $p -Raw; $s = "x`"$raw.Trim()`"y"
EOF
            ;;
        *)
            echo "unknown PowerShell Get-Content null-safety self-test fixture: $name" >&2
            return 1
            ;;
    esac
}

run_ps1_getcontent_null_safety_scanner_selftests() {
    local tmpdir
    if ! contract_assign_temp_dir \
        tmpdir \
        "PowerShell Get-Content null-safety scanner self-test temp dir must be creatable" \
        "$0" \
        "tempdir"; then
        contract_finish
    fi

    # spec format: name:expected_violation_count:diagnostic_needle
    local cases=(
        "flags_inline_trim:1:inline .Trim()"
        "flags_inline_split_linemode:1:inline .Split()"
        "flags_assign_then_trim:1:method=.Trim()"
        "flags_assign_then_indexof:1:method=.IndexOf()"
        "flags_assign_then_method_after_unrelated_line:1:method=.Substring()"
        "flags_inline_literalpath:1:inline .Replace()"
        "flags_string_cast_inline:1:inline .Trim()"
        "flags_string_cast_assign:1:method=.IndexOf()"
        "flags_string_rebind:1:method=.ToLower()"
        "flags_inline_index_method:1:inline .Trim()"
        "flags_assign_then_index_method:1:method=.Trim()"
        "flags_inline_alias_gc:1:inline .Trim()"
        "flags_inline_alias_cat:1:inline .Trim()"
        "flags_assign_then_method_alias_type:1:method=.IndexOf()"
        "flags_same_line_assign_then_method:1:method=.Trim()"
        "flags_same_line_assign_then_method_after_unrelated:1:method=.Substring()"
        "flags_typed_string_var_decl:1:method=.ToLower()"
        "flags_typed_string_var_decl_cast_rebind:1:method=.ToLower()"
        "flags_real_method_with_trailing_string:1:method=.Trim()"
        "flags_real_method_after_backtick_escaped_string:1:method=.Trim()"
        "allows_typed_string_var_decl_guarded:0:"
        "allows_same_line_guarded:0:"
        "allows_method_in_double_quoted_string:0:"
        "allows_method_in_single_quoted_string:0:"
        "allows_method_in_backtick_escaped_double_quoted_string:0:"
        "allows_string_arraywrap_cast:0:"
        "allows_array_wrap_assign:0:"
        "allows_array_wrap_count_inline:0:"
        "allows_explicit_null_guard:0:"
        "allows_explicit_null_guard_reversed:0:"
        "allows_reassignment_before_method:0:"
        "allows_match_operator:0:"
        "allows_replace_operator:0:"
        "allows_pipeline_consumer:0:"
        "allows_argument_passing:0:"
        "allows_property_access_only:0:"
        "allows_helper_definition:0:"
        "allows_foreach_linemode:0:"
        "allows_interpolation:0:"
        "allows_method_on_different_var:0:"
    )
    local failures=()
    local spec name expected needle path actual joined_failures
    local fixture_lines=()

    for spec in "${cases[@]}"; do
        IFS=':' read -r name expected needle <<<"$spec"
        path="$tmpdir/$name.ps1"
        write_ps1_getcontent_null_safety_selftest_fixture "$name" "$path"

        contract_init "PowerShell Get-Content null-safety scanner self-test: $name"
        mapfile -t fixture_lines <"$path"
        record_ps1_getcontent_null_safety_violations "$path" "${fixture_lines[@]}"
        actual=${#CONTRACT_FAILURES[@]}
        joined_failures="${CONTRACT_FAILURES[*]:-}"

        if [[ "$actual" != "$expected" ]]; then
            failures+=("- $name expected $expected violation(s), got $actual
    failures: ${joined_failures:-<none>}")
            continue
        fi
        if (( expected > 0 )) && [[ "$joined_failures" != *"$needle"* ]]; then
            failures+=("- $name expected diagnostic to include '$needle'
    failures: ${joined_failures:-<none>}")
        fi
    done

    rm -rf "$tmpdir"

    if (( ${#failures[@]} > 0 )); then
        {
            echo "Violations for PowerShell Get-Content null-safety scanner self-tests (${#failures[@]}):"
            local failure
            for failure in "${failures[@]}"; do
                echo "$failure"
            done
            echo "FAIL: PowerShell Get-Content null-safety scanner self-tests (${#failures[@]} violations)"
        } >&2
        exit 1
    fi

    echo "PASS: PowerShell Get-Content null-safety scanner self-tests (${#cases[@]} cases)"
}

run_ps1_getcontent_null_safety_scanner_selftests
contract_init "PowerShell Get-Content null-safety contracts"

# Iterate every tracked .ps1 / .psm1. NOTE: this differs DELIBERATELY from the
# pure-index scan in scripts/ps1-array-unrolling-contracts.test.sh. Here, when a
# path is MODIFIED in the working tree (`git diff --quiet` is non-zero), we scan
# its WORKING-TREE bytes with an explicit CRLF strip; only a PRISTINE path is
# read from the INDEX (`git show ":$path"`). Rationale: this lets an in-progress
# UNSTAGED fix pass locally (e.g. an already-fixed-but-unstaged dev.ps1.test.ps1
# must not be falsely flagged against its stale index blob). Both reads are
# autocrlf-immune (the CRLF strip makes the working-tree read byte-identical to
# the index read for committed content), and for an unmodified path the two
# sources are identical, so the verdict for committed content never changes.
# CI runs on the committed checkout (no local modifications), so CI scans the
# committed bytes — which are the AUTHORITATIVE verdict for what lands.
while IFS= read -r path; do
    [[ -z "$path" ]] && continue
    if [[ -f "$path" ]] && ! git diff --quiet -- "$path" 2>/dev/null; then
        # Modified in the working tree: scan on-disk bytes, LF-normalized.
        mapfile -t lines < <(sed 's/\r$//' "$path")
    else
        # Pristine (or unreadable working copy): scan index bytes verbatim.
        mapfile -t lines < <(git show ":$path" 2>/dev/null || true)
    fi
    record_ps1_getcontent_null_safety_violations "$path" "${lines[@]}"
done < <(git ls-files '*.ps1' '*.psm1')

contract_finish
