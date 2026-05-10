import { describe, it, expect, afterEach } from "vitest";
import { cleanup, render } from "@testing-library/react";
import {
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

afterEach(() => {
  cleanup();
});

// Smoke test guards that recharts loads and renders inside a
// ResponsiveContainer with explicit pixel dimensions (JSDOM does not
// lay out 0x0 containers, so percentage sizing renders nothing).
describe("recharts smoke", () => {
  it("renders a LineChart inside a ResponsiveContainer", () => {
    const data = [
      { name: "a", value: 1 },
      { name: "b", value: 2 },
      { name: "c", value: 3 },
    ];
    const { container } = render(
      <ResponsiveContainer width={400} height={200}>
        <LineChart data={data}>
          <CartesianGrid strokeDasharray="3 3" />
          <XAxis dataKey="name" />
          <YAxis />
          <Tooltip />
          <Line type="monotone" dataKey="value" stroke="#8884d8" />
        </LineChart>
      </ResponsiveContainer>,
    );
    const wrapper = container.querySelector(".recharts-responsive-container");
    expect(wrapper).not.toBeNull();
  });
});
