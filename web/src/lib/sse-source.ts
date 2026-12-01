import { EventSource } from "eventsource";
import { fetchApiResponse } from "./api";
import { getPendingAuthRefresh } from "./auth-token";
import { fetchSessionRead } from "./session-read";

/** Open a same-origin API stream using the ordinary bearer-session fetch. */
export function openEventSource(url: URL): EventSource {
  const endpoint = url.pathname.slice("/api".length) + url.search;
  return new EventSource(url, {
    fetch: async (_, init) => {
      // A reconnect during renewal must wait for the replacement bearer.
      const refresh = getPendingAuthRefresh();
      if (refresh) await refresh;

      const signal = init.signal as AbortSignal;
      signal.throwIfAborted();
      return fetchApiResponse(
        endpoint,
        { ...init, signal, mode: "same-origin", redirect: "error" },
        (input, options) => fetchSessionRead(input, options, { stream: true }),
      );
    },
  });
}
