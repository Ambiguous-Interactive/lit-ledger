import * as React from "react";

import { readRememberedServers } from "./storage";

/**
 * The servers this device has signed in to, most recent first, read once
 * when the sign-in screen mounts. The sign-in screen seeds its server field
 * and its saved-server chips from this list.
 */
export function useRememberedServers(): string[] {
  const [servers, setServers] = React.useState<string[]>([]);
  React.useEffect(() => {
    let mounted = true;
    void readRememberedServers()
      .then((remembered) => {
        if (mounted) {
          setServers(remembered);
        }
      })
      .catch(() => {
        // A SecureStore read failure leaves the saved-server list empty;
        // the user can still type the server by hand.
      });
    return () => {
      mounted = false;
    };
  }, []);
  return servers;
}
