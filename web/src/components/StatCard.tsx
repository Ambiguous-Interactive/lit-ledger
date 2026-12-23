import { Link } from "react-router-dom";
import type { LucideIcon } from "lucide-react";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import DataErrorState from "./DataErrorState";

// Zero-policy props: callers MUST declare their stance on `count === 0` so the
// dashboard's empty-vs-noisy contract is explicit at the call site. See
// `.llm/skills/ui-empty-error-states/SKILL.md` — the companion ESLint rule
// `lit-ledger/stat-card-zero-policy` (Wave 2B) statically enforces a choice.
interface StatCardBaseProps {
  title: string;
  icon: LucideIcon;
  count: number | undefined;
  isLoading: boolean;
  isError: boolean;
  /**
   * Override the default `data-testid="stat-card"`. Passed through to the
   * outermost rendered element so `closest('a')` / `closest('div')` tests
   * keep working regardless of the linkable/static branch.
   */
  "data-testid"?: string;
}

// Discriminated union: callers pick exactly ONE of `hideWhenZero`,
// `showWhenZero`, or neither (implicit-show). The neither branch exists for
// backwards compatibility; ESLint enforces the explicit choice statically.
export type StatCardZeroPolicyProps =
  | { hideWhenZero: true; showWhenZero?: never }
  | { hideWhenZero?: never; showWhenZero: true }
  | { hideWhenZero?: never; showWhenZero?: never };

// Two-member discriminated union: every caller MUST either provide a `to`
// route OR opt out explicitly via `as="static"`. The Dashboard clickability
// contract relies on there being no silent `<div>` fallback — see
// `.llm/skills/ui-ux-patterns-navigation/SKILL.md#clickability-contract`.
export type StatCardProps = (
  | { to: string; as?: never }
  | { to?: never; as: "static" }
) &
  StatCardBaseProps &
  StatCardZeroPolicyProps;

function StatCardBody({
  title,
  icon: Icon,
  count,
  isLoading,
  isError,
}: StatCardBaseProps) {
  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
        <CardTitle className="text-sm font-medium">{title}</CardTitle>
        <Icon className="h-4 w-4 text-muted-foreground" />
      </CardHeader>
      <CardContent>
        {isLoading ? (
          <Skeleton className="h-8 w-16" />
        ) : isError ? (
          <DataErrorState compact />
        ) : (
          <div className="text-3xl font-bold">{count ?? 0}</div>
        )}
      </CardContent>
    </Card>
  );
}

export function StatCard(props: StatCardProps) {
  const { "data-testid": testId = "stat-card" } = props;

  // Hide-when-zero only fires on the resolved-success branch — loading and
  // error states still render so users see progress / failure feedback.
  const isResolvedZero =
    !props.isLoading && !props.isError && (props.count ?? 0) === 0;
  if (props.hideWhenZero && isResolvedZero) {
    return null;
  }

  const body = (
    <StatCardBody
      title={props.title}
      icon={props.icon}
      count={props.count}
      isLoading={props.isLoading}
      isError={props.isError}
    />
  );

  if ("to" in props && props.to) {
    return (
      <Link
        to={props.to}
        data-testid={testId}
        className="block rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2"
      >
        {body}
      </Link>
    );
  }

  // `data-stat-card-static="true"` marks a deliberately non-navigable stat
  // so the `stat-card-link-contract` Vitest suite and downstream a11y tests
  // can distinguish a legitimate `as="static"` opt-out from an accidentally
  // bare fallback. See `.llm/skills/ui-ux-patterns-navigation/SKILL.md#clickability-contract`.
  return (
    <div data-testid={testId} data-stat-card-static="true" className="block">
      {body}
    </div>
  );
}

export default StatCard;
