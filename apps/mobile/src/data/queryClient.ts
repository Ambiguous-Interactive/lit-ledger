import { ApiError } from "@lit-ledger/api-client";
import { QueryClient } from "@tanstack/react-query";

const MAX_QUERY_RETRIES = 2;

/**
 * Creates the app's query cache. Queries stay fresh for 30 seconds, then
 * refetch when the app returns to the foreground. A 4xx answer is final, so
 * only network failures, timeouts, rate limits and 5xx answers retry.
 */
export function createMobileQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 30_000,
        retry: (failureCount, error) =>
          failureCount < MAX_QUERY_RETRIES && isRetryable(error),
      },
      mutations: { retry: false },
    },
  });
}

function isRetryable(error: unknown): boolean {
  if (!(error instanceof ApiError)) {
    return true;
  }
  return error.status === 408 || error.status === 429 || error.status >= 500;
}
