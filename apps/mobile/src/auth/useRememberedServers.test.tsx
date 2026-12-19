// @vitest-environment jsdom
import type { JSX as ReactJSX } from "react";
import * as React from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useRememberedServers } from "./useRememberedServers";

const secureStore = vi.hoisted(() => {
  const values = new Map<string, string>();
  return {
    values,
    getItemAsync: vi.fn(async (key: string) => values.get(key) ?? null),
    setItemAsync: vi.fn(async (key: string, value: string) => {
      values.set(key, value);
    }),
    deleteItemAsync: vi.fn(async (key: string) => {
      values.delete(key);
    }),
  };
});

vi.mock("expo-secure-store", () => ({
  getItemAsync: secureStore.getItemAsync,
  setItemAsync: secureStore.setItemAsync,
  deleteItemAsync: secureStore.deleteItemAsync,
}));

let container: HTMLElement;
let root: Root;

function Probe({
  seen,
}: {
  seen: (servers: string[]) => void;
}): ReactJSX.Element {
  const servers = useRememberedServers();
  React.useEffect(() => {
    seen(servers);
  }, [seen, servers]);
  return <div>{servers.join(",")}</div>;
}

beforeEach(() => {
  (
    globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
  ).IS_REACT_ACT_ENVIRONMENT = true;
  secureStore.values.clear();
  secureStore.getItemAsync.mockClear();
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(async () => {
  await React.act(async () => root.unmount());
  container.remove();
});

describe("useRememberedServers", () => {
  it("loads the remembered servers once on mount", async () => {
    secureStore.values.set(
      "lit-ledger.mobile.servers.v1",
      JSON.stringify([
        "https://library.example.com",
        "https://other.example.com",
      ]),
    );
    const seen: string[][] = [];

    await React.act(async () => {
      root.render(<Probe seen={(servers) => seen.push(servers)} />);
    });

    await vi.waitFor(() => {
      expect(seen[seen.length - 1]).toEqual([
        "https://library.example.com",
        "https://other.example.com",
      ]);
    });
    // One SecureStore read, not one per render.
    expect(secureStore.getItemAsync).toHaveBeenCalledTimes(1);
  });

  it("starts empty and stays empty without a saved record", async () => {
    const seen: string[][] = [];

    await React.act(async () => {
      root.render(<Probe seen={(servers) => seen.push(servers)} />);
    });

    expect(seen.every((servers) => servers.length === 0)).toBe(true);
  });
});
