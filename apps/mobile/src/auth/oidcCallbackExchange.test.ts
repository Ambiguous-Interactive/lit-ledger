import { describe, expect, it } from "vitest";

import {
  oidcCallbackExchangeParams,
  prepareOidcCallbackExchange,
  type OidcCallbackExchangeLock,
} from "./oidcCallbackExchange";

describe("oidcCallbackExchangeParams", () => {
  it("normalizes scalar and array callback params", () => {
    expect(
      oidcCallbackExchangeParams({
        code: ["code-1", "code-2"],
        state: "state-1",
      }),
    ).toEqual({ code: "code-1", state: "state-1" });
  });

  it("treats missing or empty callback params as incomplete", () => {
    expect(oidcCallbackExchangeParams({ code: "", state: "state-1" })).toEqual({
      code: null,
      state: "state-1",
    });
    expect(oidcCallbackExchangeParams({ code: "code-1" })).toEqual({
      code: "code-1",
      state: null,
    });
  });
});

describe("prepareOidcCallbackExchange", () => {
  it("does not lock the exchange until both callback params are present", () => {
    const lock: OidcCallbackExchangeLock = { current: false };

    expect(
      prepareOidcCallbackExchange({ code: "code-1", state: null }, lock),
    ).toEqual({ kind: "missing" });
    expect(lock.current).toBe(false);

    expect(
      prepareOidcCallbackExchange({ code: "code-1", state: "state-1" }, lock),
    ).toEqual({ kind: "ready", code: "code-1", state: "state-1" });
    expect(lock.current).toBe(true);
  });

  it("blocks duplicate exchanges after the first complete callback", () => {
    const lock: OidcCallbackExchangeLock = { current: false };

    expect(
      prepareOidcCallbackExchange({ code: "code-1", state: "state-1" }, lock),
    ).toEqual({ kind: "ready", code: "code-1", state: "state-1" });
    expect(
      prepareOidcCallbackExchange({ code: "code-1", state: "state-1" }, lock),
    ).toEqual({ kind: "already-started" });
  });

  it("keeps the exchange locked if params change while the exchange is in flight", () => {
    const lock: OidcCallbackExchangeLock = { current: false };

    expect(
      prepareOidcCallbackExchange({ code: "code-1", state: "state-1" }, lock),
    ).toEqual({ kind: "ready", code: "code-1", state: "state-1" });
    expect(
      prepareOidcCallbackExchange({ code: "code-1", state: null }, lock),
    ).toEqual({ kind: "already-started" });
  });
});
