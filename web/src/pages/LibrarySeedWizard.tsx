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
    <div
      data-testid="library-seed-wizard-root"
      className="flex min-h-screen flex-col items-center justify-center bg-background px-4 py-12 text-foreground"
    >
      <div className="w-full max-w-3xl space-y-8">
        <div className="flex flex-col items-center gap-4 text-center">
          <div className="flex h-16 w-16 items-center justify-center rounded-full bg-primary/10">
            <Sparkles className="h-8 w-8 text-primary" />
          </div>
          <div className="space-y-2">
            <h1 className="text-3xl font-bold tracking-tight">
              Welcome to your library
            </h1>
            <p className="mx-auto max-w-md text-lg text-muted-foreground">
              Choose how you'd like to get started.
            </p>
          </div>
        </div>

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
                  <div className="flex h-12 w-12 shrink-0 items-center justify-center rounded-md bg-primary/10 text-primary">
                    {thisPending ? (
                      <Loader2 className="h-6 w-6 animate-spin" />
                    ) : (
                      <Icon className="h-6 w-6" />
                    )}
                  </div>
                  <div className="flex-1 space-y-1">
                    <CardTitle className="text-lg">{offer.title}</CardTitle>
                    <CardDescription>{offer.description}</CardDescription>
                  </div>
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
    </div>
  );
}

export default LibrarySeedWizard;
