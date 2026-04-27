import { afterEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";

import { useDebouncedValue } from "@/hooks/useDebouncedValue";

afterEach(() => {
  vi.useRealTimers();
});

describe("useDebouncedValue", () => {
  it("settles to the trailing value after the delay window", () => {
    vi.useFakeTimers();
    const { result, rerender } = renderHook(
      ({ value }) => useDebouncedValue(value, 400),
      { initialProps: { value: "a" } },
    );
    expect(result.current).toBe("a");

    rerender({ value: "ab" });
    rerender({ value: "abc" });
    rerender({ value: "abcd" });

    // Before the window elapses the hook still reports the initial value.
    act(() => {
      vi.advanceTimersByTime(399);
    });
    expect(result.current).toBe("a");

    // Once the trailing window elapses we get only the final value.
    act(() => {
      vi.advanceTimersByTime(1);
    });
    expect(result.current).toBe("abcd");
  });

  it("returns the initial value synchronously on first render", () => {
    const { result } = renderHook(() => useDebouncedValue("x", 400));
    expect(result.current).toBe("x");
  });
});
