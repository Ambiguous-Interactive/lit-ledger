import { EventSource } from "eventsource";
import { fetchApiResponse } from "./api";

/** Open a same-origin API stream using the ordinary bearer-session fetch. */
export function openEventSource(url: URL): EventSource {
  const endpoint = url.pathname.slice("/api".length) + url.search;
  return new EventSource(url, {
    fetch: (_, init) =>
      fetchApiResponse(
        endpoint,
        { ...init, mode: "same-origin", redirect: "error" },
        { boundHeaders: true },
      ),
  });
}
