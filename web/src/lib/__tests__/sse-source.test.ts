import { afterEach, expect, it, vi } from "vitest";
import {
  refreshAuthTokenOnce,
  registerAuthHandlers,
  setAuthToken,
} from "@/lib/auth-token";

import { writeStoredSession } from "@/lib/session-storage";

const { openEventSource } =
  await vi.importActual<typeof import("@/lib/sse-source")>("@/lib/sse-source");

afterEach(() => {
  vi.unstubAllGlobals();
});

it("uses the bearer fetch and delivers named SSE messages across chunks", async () => {
  setAuthToken("stream-test-session");
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      const encoder = new TextEncoder();
      for (const chunk of [
        ": keepalive\n\ni",
        "d: 42\nevent: loans\ndata: first ",
        "line\ndata: second line\n\n",
      ]) {
        controller.enqueue(encoder.encode(chunk));
      }
    },
  });
  const fetch = vi
    .fn()
    .mockResolvedValue(
      new Response(body, { headers: { "Content-Type": "text/event-stream" } }),
    );
  vi.stubGlobal("fetch", fetch);

  const url = new URL("/api/events?topics=loans", window.location.origin);
  const source = openEventSource(url);
  try {
    const received = new Promise<MessageEvent<string>>((resolve) => {
      source.addEventListener("loans", (event) => {
        resolve(event as MessageEvent<string>);
      });
    });
    const message = await received;
    expect(message.data).toBe("first line\nsecond line");
    expect(message.lastEventId).toBe("42");

    expect(fetch).toHaveBeenCalledOnce();
    const [path, options] = fetch.mock.calls[0] as [string, RequestInit];
    expect(path).toBe("/api/events?topics=loans");
    expect(options.mode).toBe("same-origin");
    expect(options.redirect).toBe("error");
    const headers = new Headers(options.headers);
    expect(headers.get("Authorization")).toBe("Bearer stream-test-session");
    expect(headers.get("Accept")).toBe("text/event-stream");
    source.close();
    expect(options.signal?.aborted).toBe(true);
  } finally {
    source.close();
  }
});

it("waits for an existing refresh and skips a closed connection", async () => {
  writeStoredSession({ token: "initial-stream-session", loginId: 1 });
  setAuthToken("initial-stream-session", 1);
  let resolve!: () => void;
  const promise = new Promise<void>((done) => {
    resolve = done;
  });
  const refresh = vi.fn(async () => {
    await promise;
    writeStoredSession({ token: "renewed-stream-session", loginId: 1 });
    setAuthToken("renewed-stream-session", 1);
    return "renewed-stream-session";
  });
  registerAuthHandlers({ refresh });
  const flight = refreshAuthTokenOnce();
  const body = new ReadableStream<Uint8Array>();
  const fetch = vi
    .fn<typeof globalThis.fetch>()
    .mockResolvedValue(
      new Response(body, { headers: { "Content-Type": "text/event-stream" } }),
    );
  vi.stubGlobal("fetch", fetch);

  const url = new URL("/api/events?topics=loans", window.location.origin);
  const old = openEventSource(url);
  old.close();
  const current = openEventSource(url);
  try {
    expect(fetch).not.toHaveBeenCalled();
    resolve();
    await flight;
    await vi.waitFor(() => expect(fetch).toHaveBeenCalledOnce());
    expect(refresh).toHaveBeenCalledOnce();
    const [, options] = fetch.mock.calls[0];
    expect(new Headers(options?.headers).get("Authorization")).toBe(
      "Bearer renewed-stream-session",
    );
  } finally {
    resolve();
    current.close();
  }
});
