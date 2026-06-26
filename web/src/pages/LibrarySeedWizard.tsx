import { useNavigate } from "react-router-dom";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  BookOpen,
  Library as LibraryIcon,
  Upload,
  ArrowRight,
  Loader2,
  SkipForward,
  Sparkles,
} from "lucide-react";

import {
  OnboardingShell,
  OnboardingStepIntro,
} from "@/components/onboarding-shell";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import DataErrorState from "@/components/DataErrorState";
import { setConfig } from "@/lib/api";
import {
  clearLibrarySeedTarget,
  rememberLibrarySeedTarget,
} from "@/lib/onboarding";
import { cn } from "@/lib/utils";

// The destination paths are typed as `/${string}` because react-router treats
// any non-prefixed string as relative — the `to` literal type catches the
// mistake at the call site.
type SeedRoute = `/${string}`;

interface SeedOffer {
  id: string;
  title: string;
  description: string;
  icon: typeof BookOpen;
  to: SeedRoute;
}

const OFFERS: readonly SeedOffer[] = [
  {
    id: "manual",
    title: "Add a book manually",
    description:
      "Type in title, author, and a few details. Great for one-off entries or rare finds.",
    icon: BookOpen,
    to: "/books/new",
  },
  {
    id: "calibre",
    title: "Connect a Calibre library",
    description: "Sync from your existing Calibre library.",
    icon: LibraryIcon,
    to: "/calibre/libraries",
  },
  {
    id: "import",
    title: "Import from CSV or JSON",
    description:
      "Bring in books from a LibraryThing export, Goodreads, or generic CSV.",
    icon: Upload,
    to: "/import-export",
  },
];

function LibrarySeedWizard() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  // Both the offer-card and skip flows commit `library_seeded=true` so a
  // back-navigation never re-triggers /onboard once the user has chosen a
  // path. The optimistic `setQueryData` mirrors `SetupWizard.finishMutation`
  // so the gate flips on the next render — without it, the gate could bounce
  // the user back here in the brief window between the PUT response and the
  // background refetch.
  const seedMutation = useMutation({
    mutationFn: async (target: SeedRoute) => {
      rememberLibrarySeedTarget(target);
      await setConfig("library_seeded", "true");
      return target;
    },
    onSuccess: (target) => {
      void navigate(target, { replace: true });
      queryClient.setQueryData(["config", "library_seeded"], {
        data: { key: "library_seeded", value: "true" },
      });
      void queryClient.invalidateQueries({
        queryKey: ["config", "library_seeded"],
      });
      window.setTimeout(clearLibrarySeedTarget, 1000);
    },
    onError: (err: Error) => {
      clearLibrarySeedTarget();
      console.error("Failed to mark library seeded:", err.message);
    },
  });

  const isPending = seedMutation.isPending;
  const pendingTarget = seedMutation.variables;

  return (
    <OnboardingShell
      kind="library-seed"
      data-testid="library-seed-wizard-root"
      contentClassName="py-12"
    >
      <div className="w-full max-w-3xl space-y-8">
        <OnboardingStepIntro
          icon={Sparkles}
          title="Welcome to your library"
          description="Choose how you'd like to get started."
          size="large"
        />

        <div className="grid gap-4">
          {OFFERS.map((offer) => {
            const Icon = offer.icon;
            const thisPending = isPending && pendingTarget === offer.to;
            return (
              <Card
                key={offer.id}
                className={cn(
                  "group cursor-pointer transition-colors hover:border-primary hover:bg-accent/30",
                  isPending && "pointer-events-none opacity-60",
                )}
              >
                <button
                  type="button"
                  data-testid={`seed-offer-${offer.id}`}
                  disabled={isPending}
                  onClick={() => seedMutation.mutate(offer.to)}
                  className="flex w-full cursor-pointer items-center gap-4 p-6 text-left disabled:cursor-not-allowed"
                >
                  <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-md bg-primary/10 text-primary">
                    {thisPending ? (
                      <Loader2 className="h-6 w-6 animate-spin" />
                    ) : (
                      <Icon className="h-6 w-6" />
                    )}
                  </span>
                  <span className="flex-1 space-y-1">
                    <span className="block text-lg font-semibold leading-none">
                      {offer.title}
                    </span>
                    <span className="block text-sm text-muted-foreground">
                      {offer.description}
                    </span>
                  </span>
                  <ArrowRight
                    aria-hidden="true"
                    className="h-5 w-5 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-1 group-hover:text-foreground"
                  />
                </button>
              </Card>
            );
          })}
        </div>

        <Card className="border-dashed">
          <CardHeader className="pb-3">
            <CardTitle className="text-base">Not ready yet?</CardTitle>
            <CardDescription>
              You can always add books from the dashboard or library views.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Button
              type="button"
              variant="outline"
              data-testid="seed-skip-button"
              disabled={isPending}
              onClick={() => seedMutation.mutate("/")}
            >
              {isPending && pendingTarget === "/" ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <SkipForward className="h-4 w-4" />
              )}
              I'll add books later
            </Button>
          </CardContent>
        </Card>

        {seedMutation.isError ? (
          <div data-testid="seed-mutation-error">
            <DataErrorState
              message="Couldn't save your choice. Try again."
              onRetry={() => seedMutation.reset()}
              compact
            />
          </div>
        ) : null}
      </div>
    </OnboardingShell>
  );
}

export default LibrarySeedWizard;
