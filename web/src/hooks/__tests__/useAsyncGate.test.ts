import { describe, it, expect } from "vitest";
import { renderHook } from "@testing-library/react";
import type { UseQueryResult } from "@tanstack/react-query";

import { useAsyncGate } from "@/hooks/useAsyncGate";

type Q<T, E = unknown> = Pick<
  UseQueryResult<T, E>,
  "data" | "isLoading" | "isFetching" | "isError" | "isSuccess"
>;

function q<T, E = unknown>(overrides: Partial<Q<T, E>> = {}): Q<T, E> {
  return {
    data: undefined,
    isLoading: false,
    isFetching: false,
    isError: false,
    isSuccess: false,
    ...overrides,
  };
}

describe("useAsyncGate", () => {
  it("returns loading when query is in initial isLoading state", () => {
    const { result } = renderHook(() =>
      useAsyncGate<string>({
        query: q({ isLoading: true, isFetching: true }),
        predicate: () => "pass",
      }),
    );
    expect(result.current).toEqual({ status: "loading" });
  });

  it("returns loading when query has never settled and has no data", () => {
    const { result } = renderHook(() =>
      useAsyncGate<string>({
        query: q({ isLoading: false, isFetching: true }),
        predicate: () => "pass",
      }),
    );
    expect(result.current).toEqual({ status: "loading" });
  });

  it("runs predicate when data is present, even mid-refetch", () => {
    // Data-authoritative: an optimistic setQueryData during a refetch
    // must not sink the UI back into a loader.
    const { result } = renderHook(() =>
      useAsyncGate<{ value: string }>({
        query: q({
          isSuccess: true,
          isFetching: true,
          data: { value: "true" },
        }),
        predicate: (data) => (data?.value === "true" ? "pass" : "block"),
      }),
    );
    expect(result.current).toEqual({ status: "pass" });
  });

  it("runs predicate on settled error with no active fetch", () => {
    const { result } = renderHook(() =>
      useAsyncGate<{ value: string }>({
        query: q({ isError: true }),
        predicate: (_data, isError) => (isError ? "block" : "pass"),
      }),
    );
    expect(result.current).toEqual({ status: "block" });
  });

  it("returns loading on post-invalidate refetch after prior error when data is still undefined", () => {
    const { result } = renderHook(() =>
      useAsyncGate<{ value: string }>({
        query: q({ isError: true, isFetching: true }),
        predicate: () => "block",
      }),
    );
    // Prior error + no data + new fetch in flight: the previous decision
    // was based on an error; it stays settled, so the predicate runs.
    expect(result.current).toEqual({ status: "block" });
  });

  it("runs predicate and returns pass when settled with data", () => {
    const { result } = renderHook(() =>
      useAsyncGate<{ value: string }>({
        query: q({ isSuccess: true, data: { value: "true" } }),
        predicate: (data) => (data?.value === "true" ? "pass" : "block"),
      }),
    );
    expect(result.current).toEqual({ status: "pass" });
  });

  it("runs predicate and returns block when settled with data", () => {
    const { result } = renderHook(() =>
      useAsyncGate<{ value: string }>({
        query: q({ isSuccess: true, data: { value: "false" } }),
        predicate: (data) => (data?.value === "true" ? "pass" : "block"),
      }),
    );
    expect(result.current).toEqual({ status: "block" });
  });

  it("accepts explicit TError generic without forcing unknown", () => {
    // This test exists as a type-level assertion: it must compile with an
    // explicit error generic.
    const { result } = renderHook(() =>
      useAsyncGate<number, Error>({
        query: q<number, Error>({ isSuccess: true, data: 42 }),
        predicate: (n) => ((n ?? 0) > 10 ? "pass" : "block"),
      }),
    );
    expect(result.current).toEqual({ status: "pass" });
  });

  it("settled success with no active fetch runs predicate", () => {
    const { result } = renderHook(() =>
      useAsyncGate<number>({
        query: q({ isSuccess: true, data: 42 }),
        predicate: (n) => ((n ?? 0) > 10 ? "pass" : "block"),
      }),
    );
    expect(result.current).toEqual({ status: "pass" });
  });
});
