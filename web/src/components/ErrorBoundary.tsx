/**
 * ErrorBoundary — class component that catches render-time exceptions in
 * its subtree. Hooks-only React still has no functional equivalent for
 * `componentDidCatch`, so this stays a class.
 *
 * Default fallback uses [DataErrorState] so the error UI matches the
 * project's empty/error/loading triad. Hosts can override via the
 * `fallback` render prop to keep error context (e.g. a "Retry"
 * button that also resets a parent query).
 *
 * Resetting: callers that need to clear the boundary state from the
 * outside (e.g. after the user re-runs a request) should pin a `key` to
 * a counter and bump it — React unmounts the boundary on a key change,
 * which discards the captured error. The internal `reset()` method only
 * affects the boundary's own state and is the canonical hook for the
 * fallback's "Retry" button.
 */
import * as React from "react";

import DataErrorState from "@/components/DataErrorState";

export interface ErrorBoundaryProps {
  children: React.ReactNode;
  /**
   * Optional render-prop fallback. Receives the captured error and a
   * `retry` callback that clears the boundary's state, re-rendering
   * children. When omitted, the default `<DataErrorState>` is used.
   */
  fallback?: (error: Error, retry: () => void) => React.ReactNode;
  /** Side-effect hook fired on every catch (logging, telemetry). */
  onError?: (error: Error, info: React.ErrorInfo) => void;
}

interface ErrorBoundaryState {
  error: Error | null;
}

export class ErrorBoundary extends React.Component<
  ErrorBoundaryProps,
  ErrorBoundaryState
> {
  state: ErrorBoundaryState = { error: null };

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return { error };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo): void {
    this.props.onError?.(error, info);
  }

  reset = (): void => {
    this.setState({ error: null });
  };

  render(): React.ReactNode {
    if (this.state.error) {
      if (this.props.fallback) {
        return this.props.fallback(this.state.error, this.reset);
      }
      return (
        <DataErrorState
          message={this.state.error.message}
          onRetry={this.reset}
        />
      );
    }
    return this.props.children;
  }
}
