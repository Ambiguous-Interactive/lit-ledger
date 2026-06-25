import { createElement } from "react";

export const OBSERVABILITY_SERIES_COLORS = [
  "var(--ll-chart-1)",
  "var(--ll-chart-2)",
  "var(--ll-chart-3)",
  "var(--ll-chart-4)",
  "var(--ll-chart-5)",
  "var(--ll-chart-6)",
] as const;

export const OBSERVABILITY_STROKE_PATTERNS = [
  "",
  "5 3",
  "2 2",
  "8 2 2 2",
  "10 3 2 3",
  "1 4",
  "12 2 4 2",
] as const;

export const OBSERVABILITY_ERROR_FILL = "var(--ll-chart-danger)";

interface LegendLineSwatchProps {
  color: string;
  dash?: string;
  testId?: string;
  width: number;
}

export function LegendLineSwatch({
  color,
  dash,
  testId,
  width,
}: LegendLineSwatchProps) {
  return createElement(
    "svg",
    {
      "aria-hidden": true,
      className: "h-3 w-9 shrink-0 overflow-visible",
      "data-testid": testId,
      focusable: "false",
      viewBox: "0 0 36 12",
    },
    createElement("line", {
      x1: "0",
      y1: "6",
      x2: "36",
      y2: "6",
      stroke: color,
      strokeDasharray: dash || undefined,
      strokeLinecap: "butt",
      strokeWidth: width,
    }),
  );
}
