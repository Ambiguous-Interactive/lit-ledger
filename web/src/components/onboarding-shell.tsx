import type { ReactNode } from "react";
import type { LucideIcon } from "lucide-react";
import { BookOpen } from "lucide-react";

import { normalizeRenderableSlot } from "@/lib/renderable-slot";
import { cn } from "@/lib/utils";

interface OnboardingShellProps {
  kind: string;
  children: ReactNode;
  header?: ReactNode;
  className?: string;
  contentClassName?: string;
  "data-testid"?: string;
}

export function OnboardingShell({
  kind,
  children,
  header,
  className,
  contentClassName,
  "data-testid": testId,
}: OnboardingShellProps) {
  return (
    <div
      data-testid={testId}
      data-onboarding-shell={kind}
      className={cn("min-h-screen bg-background text-foreground", className)}
    >
      <div className="mx-auto flex min-h-screen w-full max-w-6xl flex-col px-4 py-6 sm:px-6 lg:px-8">
        <div className="flex items-center gap-3 self-center md:self-start">
          <span className="flex size-10 items-center justify-center rounded-md border border-border bg-accent text-primary">
            <BookOpen className="size-5" aria-hidden="true" />
          </span>
          <span className="ll-eyebrow">Lit Ledger</span>
        </div>
        {header}
        <main
          className={cn(
            "flex flex-1 items-center justify-center py-8",
            contentClassName,
          )}
        >
          {children}
        </main>
      </div>
    </div>
  );
}

interface OnboardingStepIntroProps {
  icon: LucideIcon;
  title: string;
  description: ReactNode;
  meta?: ReactNode;
  size?: "default" | "large";
}

export function OnboardingStepIntro({
  icon: Icon,
  title,
  description,
  meta,
  size = "default",
}: OnboardingStepIntroProps) {
  const large = size === "large";
  const renderedMeta = normalizeRenderableSlot(meta);

  return (
    <div className="flex flex-col items-center gap-4 text-center">
      <div
        className={cn(
          "flex items-center justify-center rounded-md border border-border bg-accent text-primary shadow-[var(--shadow-1)]",
          large ? "size-20" : "size-16",
        )}
      >
        <Icon aria-hidden="true" className={large ? "size-10" : "size-8"} />
      </div>
      <div className="space-y-2">
        <h1
          className={cn(
            "ll-serif font-medium leading-tight text-foreground",
            large ? "text-3xl" : "text-2xl",
          )}
        >
          {title}
        </h1>
        <div
          className={cn(
            "mx-auto text-muted-foreground",
            large ? "max-w-lg text-lg" : "max-w-md",
          )}
        >
          {description}
        </div>
      </div>
      {renderedMeta !== null ? (
        <div data-onboarding-step-meta="true">{renderedMeta}</div>
      ) : null}
    </div>
  );
}
