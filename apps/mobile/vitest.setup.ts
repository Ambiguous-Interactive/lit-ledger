import { vi } from "vitest";

// The real expo/fetch module needs a React Native runtime (__DEV__ and the
// ExpoFetchModule native module). Tests stub globalThis.fetch instead, so
// this mock stands in for Expo's streaming fetch by delegating to that
// stub. A test that asserts on the transport re-mocks the module with its
// own recording fetch.
vi.mock("expo/fetch", () => ({
  fetch: (
    input: Parameters<typeof globalThis.fetch>[0],
    init?: Parameters<typeof globalThis.fetch>[1],
  ) => globalThis.fetch(input, init),
}));
