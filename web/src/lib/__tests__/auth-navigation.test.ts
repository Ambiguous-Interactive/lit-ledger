import { describe, expect, it } from "vitest";

import {
  authDestinationFromState,
  authStateForDestination,
  consumeOidcReturnDestination,
  persistOidcReturnDestination,
} from "@/lib/auth-navigation";

describe("auth-navigation", () => {
  it("builds destinations with pathname, query, and hash", () => {
    expect(
      authDestinationFromState({
        from: { pathname: "/books", search: "?q=dune", hash: "#row-7" },
      }),
    ).toBe("/books?q=dune#row-7");
  });

  it("normalizes missing query/hash prefixes", () => {
    expect(
      authDestinationFromState({
        from: { pathname: "/books", search: "q=dune", hash: "row-7" },
      }),
    ).toBe("/books?q=dune#row-7");
  });

  it.each([
    null,
    {},
    { from: { pathname: "" } },
    { from: { pathname: "https://evil.example.test/phish" } },
    { from: { pathname: "//evil.example.test/phish" } },
  ])("falls back for unsafe or missing state %#", (state) => {
    expect(authDestinationFromState(state)).toBe("/");
  });

  it("round-trips a destination through router state", () => {
    expect(
      authDestinationFromState(authStateForDestination("/books?q=dune#row-7")),
    ).toBe("/books?q=dune#row-7");
  });

  it("persists and consumes OIDC destinations by authorization state", () => {
    persistOidcReturnDestination(
      "https://idp.example.test/authorize?state=oidc-state",
      "/books?q=dune#row-7",
    );

    expect(consumeOidcReturnDestination("oidc-state")).toBe(
      "/books?q=dune#row-7",
    );
    expect(consumeOidcReturnDestination("oidc-state")).toBeNull();
  });

  it("rejects cross-origin persisted OIDC destinations", () => {
    sessionStorage.setItem(
      "lit-ledger.oidcReturnDestination.oidc-state",
      "https://evil.example.test/phish",
    );

    expect(consumeOidcReturnDestination("oidc-state")).toBeNull();
  });
});
