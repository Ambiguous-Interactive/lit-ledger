export type KeyedOnce<T> = (
  key: string,
  operation: () => Promise<T>,
) => Promise<T>;

/**
 * Returns a runner that starts an operation at most once per key. Every
 * later call for that key, during the operation or after it succeeded, gets
 * the same promise. A failure frees the key, so a later call starts again.
 */
export function createKeyedOnce<T>(): KeyedOnce<T> {
  const operations = new Map<string, Promise<T>>();
  return (key, operation) => {
    const existing = operations.get(key);
    if (existing) {
      return existing;
    }
    const started = Promise.resolve().then(operation);
    operations.set(key, started);
    started.catch(() => {
      if (operations.get(key) === started) {
        operations.delete(key);
      }
    });
    return started;
  };
}
