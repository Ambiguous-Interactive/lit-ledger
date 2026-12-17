import { afterEach, describe, expect, it, vi } from "vitest";

import { renderWithProviders, screen } from "@/test/test-utils";
import Observability from "@/pages/Observability";

const mocks = vi.hoisted(() => ({
  useRealtimeInvalidate: vi.fn(),
}));

vi.mock("@/hooks/useRealtimeInvalidate", () => ({
  useRealtimeInvalidate: mocks.useRealtimeInvalidate,
}));

vi.mock("@/components/observability/RequestRatePanel", () => ({
  RequestRatePanel: () => (
    <section data-testid="request-rate-panel">Request rate</section>
  ),
}));

vi.mock("@/components/observability/LatencyPanel", () => ({
  LatencyPanel: () => <section data-testid="latency-panel">Latency</section>,
}));

vi.mock("@/components/observability/LogsPanel", () => ({
  LogsPanel: () => <section data-testid="logs-panel">Logs</section>,
}));

vi.mock("@/components/observability/QueueDepthPanel", () => ({
  QueueDepthPanel: () => (
    <section data-testid="queue-depth-panel">Queue depth</section>
  ),
}));

vi.mock("@/components/observability/DependencyHealthPanel", () => ({
  DependencyHealthPanel: () => (
    <section data-testid="dependency-health-panel">Dependency health</section>
  ),
}));

vi.mock("@/components/observability/EventTailPanel", () => ({
  EventTailPanel: () => (
    <section data-testid="event-tail-panel">Event tail</section>
  ),
}));

describe("Observability page", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("renders inside the production page shell", () => {
    const { container } = renderWithProviders(<Observability />);

    const shell = screen.getByTestId("observability-root");
    expect(shell).toHaveAttribute("data-page-shell", "observability");
    expect(
      container.querySelector('[data-page-header="observability"]'),
    ).toBeInTheDocument();
    expect(screen.getByText("Operations telemetry")).toHaveClass("ll-eyebrow");
    expect(
      screen.getByRole("heading", { name: "Observability" }),
    ).toHaveClass("ll-serif");
    expect(mocks.useRealtimeInvalidate).toHaveBeenCalledWith([
      "system",
      "otel",
      "jobs",
      "deps",
    ]);
  });

  it("renders all dashboard panels", () => {
    renderWithProviders(<Observability />);

    expect(screen.getByTestId("request-rate-panel")).toBeInTheDocument();
    expect(screen.getByTestId("latency-panel")).toBeInTheDocument();
    expect(screen.getByTestId("logs-panel")).toBeInTheDocument();
    expect(screen.getByTestId("queue-depth-panel")).toBeInTheDocument();
    expect(screen.getByTestId("dependency-health-panel")).toBeInTheDocument();
    expect(screen.getByTestId("event-tail-panel")).toBeInTheDocument();
  });
});
