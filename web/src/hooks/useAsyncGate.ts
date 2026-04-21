import type { UseQueryResult } from "@tanstack/react-query";

export type GateDecision = "pass" | "block";

export type GateStatus =
  | { status: "loading" }
  | { status: "pass" }
  | { status: "block" };

export interface UseAsyncGateOptions<TData, TError = unknown> {
  query: Pick<
    UseQueryResult<TData, TError>,
    "data" | "isLoading" | "isFetching" | "isError" | "isSuccess"
  >;
  /**
   * Classify the settled query outcome. Called only when the gate has a
   * trusted basis to decide: either data is present (even during a
   * background refetch) or the query has settled (success or error) with
   * no active in-flight fetch.
   */
  predicate: (data: TData | undefined, isError: boolean) => GateDecision;
}

/**
 * Async route-gate state machine.
 *
 * Decision rules:
 *   - `data` is authoritative. If it is defined, the predicate runs
 *     immediately — even mid-refetch — so an optimistic `setQueryData`
 *     write flips the gate on the next render without a loader intermission.
 *   - Without `data`, block on the initial load window (`isLoading`) and on
 *     any refetch before the query has ever settled. Once settled (success
 *     or error) with no active in-flight fetch, run the predicate.
 *
 * Rationale: the post-`invalidateQueries` window used to show a loader flash
 * for clients whose optimistic cache already made the right answer known.
 * Data-authoritative branching keeps the UI stable and is safe because a
 * stale write is still a trusted client-side commitment — eventual
 * reconciliation arrives through the background refetch.
 */
export function useAsyncGate<TData, TError = unknown>({
  query,
  predicate,
}: UseAsyncGateOptions<TData, TError>): GateStatus {
  const { data, isLoading, isFetching, isError, isSuccess } = query;
  const settled = isSuccess || isError;

  if (data !== undefined) {
    return { status: predicate(data, isError) };
  }

  if (isLoading || (!settled && isFetching)) {
    return { status: "loading" };
  }

  return { status: predicate(data, isError) };
}
