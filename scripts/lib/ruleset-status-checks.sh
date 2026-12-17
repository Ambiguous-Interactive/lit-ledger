#!/usr/bin/env bash
# Shared helpers for extracting required status-check contexts from a GitHub
# repository ruleset JSON file. Keep the jq structural checks here so CI
# contracts and the operator mutator fail the same malformed rulesets.

if [[ -n "${__RULESET_STATUS_CHECKS_SOURCED:-}" ]]; then
    return 0
fi
__RULESET_STATUS_CHECKS_SOURCED=1

ruleset_required_check_contexts() {
    local ruleset_json="$1"

    jq -r '
        def fail($message): error($message);

        if (.rules | type) != "array" then
            fail(".rules must be an array")
        else
            .rules[]
            | select(.type == "required_status_checks")
            | if (.parameters | type) != "object" then
                fail("required_status_checks rule must include object .parameters")
              else
                .parameters
              end
            | if (.required_status_checks | type) != "array" then
                fail("required_status_checks rule must include array .parameters.required_status_checks")
              else
                .required_status_checks[]
              end
            | if (.context | type) != "string" then
                fail("required status check entry must include string .context")
              else
                .context
              end
        end
    ' "$ruleset_json"
}
