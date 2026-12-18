import { useLocalSearchParams } from "expo-router";
import * as React from "react";

import InviteRedeemScreen from "../../src/invite/InviteRedeemScreen";

/**
 * The `litledger://invite/<token>` deep link lands here (M4a): expo-router
 * reads the scheme host as the first path segment, so the URL's `invite/<token>`
 * matches this route. The link may carry the family server as `?server=<url>`;
 * otherwise the invitee enters it on the screen. A cold start that races the
 * OS link delivery arrives without a token, and the screen asks for a fresh
 * link instead of guessing.
 */
export default function InviteRoute(): React.JSX.Element {
  const params = useLocalSearchParams<{
    token?: string | string[];
    server?: string | string[];
  }>();
  return (
    <InviteRedeemScreen
      invitationToken={firstParam(params.token)}
      initialServerUrl={firstParam(params.server)}
    />
  );
}

function firstParam(value: string | string[] | undefined): string | null {
  if (typeof value === "string" && value !== "") {
    return value;
  }
  if (Array.isArray(value)) {
    const first = value[0];
    if (typeof first === "string" && first !== "") {
      return first;
    }
  }
  return null;
}
