import { describe, expect, it } from "vitest";

import { createKeyedOnce } from "./keyedOnce";

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((onResolve, onReject) => {
    resolve = onResolve;
    reject = onReject;
  });
  return { promise, resolve, reject };
}

describe("createKeyedOnce", () => {
  it("runs one operation for concurrent calls with the same key", async () => {
    const run = createKeyedOnce<string>();
    const pending = deferred<string>();
    let starts = 0;
    const operation = () => {
      starts += 1;
      return pending.promise;
    };

    const first = run("state-1", operation);
    const second = run("state-1", operation);
    pending.resolve("signed in");

    await expect(Promise.all([first, second])).resolves.toEqual([
      "signed in",
      "signed in",
    ]);
    expect(starts).toBe(1);
  });

  it("gives a call after a success the same result without running again", async () => {
    const run = createKeyedOnce<number>();
    let starts = 0;
    const operation = () => Promise.resolve(++starts);

    await expect(run("state-1", operation)).resolves.toBe(1);
    await expect(run("state-1", operation)).resolves.toBe(1);
    expect(starts).toBe(1);
  });

  it("gives every concurrent caller the failure, then frees the key", async () => {
    const run = createKeyedOnce<string>();
    const pending = deferred<string>();
    let starts = 0;
    const failing = () => {
      starts += 1;
      return pending.promise;
    };

    const first = run("state-1", failing);
    const second = run("state-1", failing);
    pending.reject(new Error("callback refused"));

    await expect(first).rejects.toThrow("callback refused");
    await expect(second).rejects.toThrow("callback refused");
    expect(starts).toBe(1);
    await expect(
      run("state-1", () => Promise.resolve("retried")),
    ).resolves.toBe("retried");
  });

  it("runs operations for different keys independently", async () => {
    const run = createKeyedOnce<string>();
    const slow = deferred<string>();

    const first = run("state-1", () => slow.promise);
    const second = run("state-2", () => Promise.resolve("other"));

    await expect(second).resolves.toBe("other");
    slow.resolve("first");
    await expect(first).resolves.toBe("first");
  });

  it("turns a synchronous throw into a rejection that frees the key", async () => {
    const run = createKeyedOnce<string>();

    await expect(
      run("state-1", () => {
        throw new Error("no pending sign-in");
      }),
    ).rejects.toThrow("no pending sign-in");
    await expect(run("state-1", () => Promise.resolve("ok"))).resolves.toBe(
      "ok",
    );
  });
});
