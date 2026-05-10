import { useState } from "react";
import { Link } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  Sparkles,
  Brain,
  Loader2,
  CheckCircle2,
  XCircle,
  BookOpen,
  Zap,
  X,
  AlertCircle,
  RefreshCw,
  Trophy,
  UserPlus,
  Library,
  Users,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import {
  getLLMStatus,
  getLLMStats,
  embedAllBooks,
  getRecentRecommendations,
  dismissRecommendation,
  discoverAwards,
  listAwardLists,
  getRecommendationProviders,
} from "@/lib/api";
import type {
  LLMStatus,
  Recommendation,
  EngineResult,
  AwardSummary,
  RecommendationProvider,
} from "@/lib/types";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";

function StatusCard({
  status,
  isLoading,
}: {
  status?: LLMStatus;
  isLoading: boolean;
}) {
  if (isLoading) {
    return (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Brain className="h-5 w-5" />
            LLM Status
          </CardTitle>
        </CardHeader>
        <CardContent>
          <div className="flex flex-col gap-2">
            <Skeleton className="h-4 w-48" />
            <Skeleton className="h-4 w-32" />
          </div>
        </CardContent>
      </Card>
    );
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Brain className="h-5 w-5" />
          LLM Status
        </CardTitle>
      </CardHeader>
      <CardContent>
        <div className="flex flex-col gap-3">
          <div className="flex items-center gap-2">
            {status?.available ? (
              <CheckCircle2 className="h-4 w-4 text-success" />
            ) : (
              <XCircle className="h-4 w-4 text-destructive" />
            )}
            <span className="text-sm font-medium">
              {status?.available ? "Connected" : "Not available"}
            </span>
          </div>
          {status?.url && (
            <div className="text-sm text-muted-foreground">
              URL: {status.url}
            </div>
          )}
          {status?.activeModel && (
            <div className="flex items-center gap-2">
              <Badge variant="secondary">{status.activeModel}</Badge>
              <span className="text-xs text-muted-foreground">Generation</span>
            </div>
          )}
          {status?.embedModel && (
            <div className="flex items-center gap-2">
              <Badge variant="outline">{status.embedModel}</Badge>
              <span className="text-xs text-muted-foreground">Embeddings</span>
            </div>
          )}
          {status?.error && (
            <div className="flex items-center gap-2 rounded-md bg-destructive/10 p-2 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 shrink-0" />
              {status.error}
            </div>
          )}
          {status?.models && status.models.length > 0 && (
            <div className="text-sm text-muted-foreground">
              Available models: {status.models.join(", ")}
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  );
}

function EmbeddingStatsCard() {
  const queryClient = useQueryClient();

  const { data: stats, isLoading } = useQuery({
    queryKey: ["llm", "stats"],
    queryFn: getLLMStats,
  });

  const embedMutation = useMutation({
    mutationFn: embedAllBooks,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["llm", "stats"] });
    },
  });

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Zap className="h-5 w-5" />
          Embeddings
        </CardTitle>
      </CardHeader>
      <CardContent>
        <div className="flex flex-col gap-3">
          {isLoading ? (
            <Skeleton className="h-4 w-32" />
          ) : (
            <>
              <div className="text-sm">
                <span className="font-semibold">
                  {stats?.data.embeddedBooks ?? 0}
                </span>{" "}
                books embedded
              </div>
              {stats?.data.model && (
                <div className="text-sm text-muted-foreground">
                  Model: {stats.data.model}
                </div>
              )}
            </>
          )}
          <Button
            onClick={() => embedMutation.mutate()}
            disabled={embedMutation.isPending}
            size="sm"
            variant="secondary"
          >
            {embedMutation.isPending ? (
              <>
                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                Embedding...
              </>
            ) : (
              <>
                <RefreshCw className="mr-2 h-4 w-4" />
                Embed All Books
              </>
            )}
          </Button>
          {embedMutation.isSuccess && (
            <div className="flex items-center gap-2 text-sm text-success">
              <CheckCircle2 className="h-4 w-4" />
              Embedded {embedMutation.data.data.embedded} new books
            </div>
          )}
          {embedMutation.isError && (
            <div className="text-sm text-destructive">
              {embedMutation.error.message}
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  );
}

function RecommendationCard({
  rec,
  onDismiss,
}: {
  rec: Recommendation;
  onDismiss: (id: number) => void;
}) {
  return (
    <Card className="group relative transition-shadow hover:shadow-md">
      <button
        onClick={() => onDismiss(rec.id)}
        className="absolute right-2 top-2 rounded-full p-1 text-muted-foreground opacity-0 transition-opacity hover:bg-muted hover:text-foreground group-hover:opacity-100 focus-visible:opacity-100"
        aria-label="Dismiss recommendation"
      >
        <X className="h-4 w-4" />
      </button>
      <CardContent className="pt-6">
        <div className="flex flex-col gap-2">
          <div className="flex items-start gap-3">
            <BookOpen className="mt-0.5 h-5 w-5 shrink-0 text-primary" />
            <div className="min-w-0 flex-1">
              <h3 className="font-semibold leading-snug">{rec.title}</h3>
              {rec.author && (
                <p className="text-sm text-muted-foreground">by {rec.author}</p>
              )}
            </div>
          </div>
          {rec.reason && (
            <p className="text-sm text-muted-foreground">{rec.reason}</p>
          )}
          <div className="flex items-center gap-2">
            <Badge variant={rec.source === "llm" ? "default" : "secondary"}>
              {rec.source === "llm" ? (
                <>
                  <Sparkles className="mr-1 h-3 w-3" />
                  LLM
                </>
              ) : (
                <>
                  <Zap className="mr-1 h-3 w-3" />
                  Similar
                </>
              )}
            </Badge>
            <span className="text-xs text-muted-foreground">
              {Math.round(rec.confidence * 100)}% confidence
            </span>
            {rec.bookId > 0 && (
              <Link
                to={`/books/${rec.bookId}`}
                className="ml-auto text-xs text-primary hover:underline"
              >
                View source book
              </Link>
            )}
          </div>
        </div>
      </CardContent>
    </Card>
  );
}

function AwardResultCard({ result }: { result: EngineResult }) {
  return (
    <Card className="transition-shadow hover:shadow-md">
      <CardContent className="pt-6">
        <div className="flex flex-col gap-2">
          <div className="flex items-start gap-3">
            <Trophy className="mt-0.5 h-5 w-5 shrink-0 text-amber-500" />
            <div className="min-w-0 flex-1">
              <h3 className="font-semibold leading-snug">{result.title}</h3>
              {result.author && (
                <p className="text-sm text-muted-foreground">
                  by {result.author}
                </p>
              )}
            </div>
          </div>
          {result.reason && (
            <p className="text-sm text-muted-foreground">{result.reason}</p>
          )}
          <div className="flex items-center gap-2">
            <Badge variant="secondary">
              <Trophy className="mr-1 h-3 w-3" />
              {result.source}
            </Badge>
            <span className="text-xs text-muted-foreground">
              {Math.round(result.score * 100)}% match
            </span>
          </div>
        </div>
      </CardContent>
    </Card>
  );
}

function AwardWinnersTab() {
  const { data: awardListsData, isLoading: listsLoading } = useQuery({
    queryKey: ["discover", "awards", "lists"],
    queryFn: listAwardLists,
  });

  const { data: awardsData, isLoading: awardsLoading } = useQuery({
    queryKey: ["discover", "awards"],
    queryFn: () => discoverAwards({ limit: 20 }),
  });

  const awardLists: AwardSummary[] = awardListsData?.data ?? [];
  const awards: EngineResult[] = awardsData?.data ?? [];

  return (
    <div className="flex flex-col gap-6">
      {/* Award List Summaries */}
      <div>
        <h2 className="mb-3 text-lg font-semibold">Award Lists</h2>
        {listsLoading ? (
          <div className="flex flex-wrap gap-2">
            {Array.from({ length: 4 }).map((_, i) => (
              <Skeleton key={i} className="h-8 w-32" />
            ))}
          </div>
        ) : awardLists.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            No award lists available.
          </p>
        ) : (
          <div className="flex flex-wrap gap-2">
            {awardLists.map((list) => (
              <Badge
                key={list.name}
                variant="outline"
                className="px-3 py-1.5 text-sm"
              >
                <Trophy className="mr-1.5 h-3.5 w-3.5 text-amber-500" />
                {list.name}
                <span className="ml-1.5 text-muted-foreground">
                  ({list.bookCount})
                </span>
              </Badge>
            ))}
          </div>
        )}
      </div>

      {/* Award-winning books not in library */}
      <div>
        <h2 className="mb-4 text-lg font-semibold">
          Award Winners Not in Your Library
        </h2>
        {awardsLoading ? (
          <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
            {Array.from({ length: 6 }).map((_, i) => (
              <Card key={i}>
                <CardContent className="pt-6">
                  <div className="flex flex-col gap-2">
                    <Skeleton className="h-5 w-3/4" />
                    <Skeleton className="h-4 w-1/2" />
                    <Skeleton className="h-4 w-full" />
                  </div>
                </CardContent>
              </Card>
            ))}
          </div>
        ) : awards.length === 0 ? (
          <Card>
            <CardContent className="flex flex-col items-center gap-4 py-12">
              <Trophy className="h-12 w-12 text-muted-foreground/50" />
              <div className="text-center">
                <h3 className="font-semibold">No award discoveries</h3>
                <p className="text-sm text-muted-foreground">
                  Award-winning books that are not already in your library will
                  appear here. Add more books to improve discovery.
                </p>
              </div>
            </CardContent>
          </Card>
        ) : (
          <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
            {awards.map((result, i) => (
              <AwardResultCard key={`${result.title}-${i}`} result={result} />
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

function RecommendToFriendTab() {
  return (
    <div className="flex flex-col gap-6">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <UserPlus className="h-5 w-5" />
            Recommend Books to Friends
          </CardTitle>
        </CardHeader>
        <CardContent>
          <div className="flex flex-col gap-4">
            <p className="text-sm text-muted-foreground">
              Share your favorite books with friends and contacts. You can
              recommend any book from its detail page along with a personal note.
            </p>
            <div className="flex flex-col gap-3 rounded-md border border-border p-4">
              <h3 className="text-sm font-semibold">How it works</h3>
              <ol className="flex flex-col gap-2 text-sm text-muted-foreground">
                <li className="flex items-start gap-2">
                  <span className="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-primary text-xs text-primary-foreground">
                    1
                  </span>
                  Browse your library and find a book you want to recommend
                </li>
                <li className="flex items-start gap-2">
                  <span className="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-primary text-xs text-primary-foreground">
                    2
                  </span>
                  Open the book's detail page and click "Recommend"
                </li>
                <li className="flex items-start gap-2">
                  <span className="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-primary text-xs text-primary-foreground">
                    3
                  </span>
                  Choose a contact and add a personal note
                </li>
              </ol>
            </div>
            <div className="flex flex-wrap gap-3">
              <Button asChild variant="default" size="sm">
                <Link to="/library">
                  <Library className="mr-2 h-4 w-4" />
                  Browse Library
                </Link>
              </Button>
              <Button asChild variant="outline" size="sm">
                <Link to="/contacts">
                  <Users className="mr-2 h-4 w-4" />
                  Manage Contacts
                </Link>
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}

// "ai" is the historical key for the LLM provider tab; kept stable to avoid
// query-state churn (URL params and local state are keyed on this value).
type TabKey = "ai" | "awards" | "friend";

// ALL_ENGINES is the sentinel id used for the merged-results tab that
// fans the request out to every registered provider.
const ALL_ENGINES = "all";

function Recommendations() {
  // Recommendations derive from books (similar-to / award winners are
  // generated against the live library). When a `books` event arrives we
  // invalidate the recommendation queries so newly-added or newly-enriched
  // books surface in the LLM and award panels without polling.
  useRealtimeInvalidate(["books"]);

  const [tab, setTab] = useState<TabKey>("ai");
  const [engine, setEngine] = useState<string>(ALL_ENGINES);
  const [page, setPage] = useState(0);
  const queryClient = useQueryClient();
  const limit = 12;

  const { data: providersData } = useQuery({
    queryKey: ["recommendations", "providers"],
    queryFn: getRecommendationProviders,
    enabled: tab === "ai",
  });
  const providers: RecommendationProvider[] = providersData?.data ?? [];

  const { data: status, isLoading: statusLoading } = useQuery({
    queryKey: ["llm", "status"],
    queryFn: getLLMStatus,
    enabled: tab === "ai",
  });

  const { data: recsData, isLoading: recsLoading } = useQuery({
    queryKey: ["recommendations", "recent", page, engine],
    queryFn: () =>
      getRecentRecommendations({
        limit,
        offset: page * limit,
        engine,
      }),
    enabled: tab === "ai",
  });

  const dismissMutation = useMutation({
    mutationFn: dismissRecommendation,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["recommendations"] });
    },
  });

  const recs = recsData?.data ?? [];
  const total = recsData?.meta.total ?? 0;
  const totalPages = Math.ceil(total / limit);

  return (
    <div className="flex flex-col gap-6">
      <div>
        <h1 className="text-2xl font-bold">Recommendations</h1>
        <p className="text-muted-foreground">
          Discover new books through award lists, AI engines, and personal
          recommendations
        </p>
      </div>

      {/* Section Tabs */}
      <div className="flex items-center gap-1 rounded-md border border-border p-0.5" role="tablist" aria-label="Recommendation sources">
        <Button
          id="tab-ai"
          role="tab"
          aria-selected={tab === "ai"}
          aria-controls="tabpanel-ai"
          variant={tab === "ai" ? "secondary" : "ghost"}
          size="sm"
          onClick={() => { setTab("ai"); setPage(0); }}
        >
          <Sparkles className="mr-2 h-4 w-4" />
          AI (LLM)
        </Button>
        <Button
          id="tab-awards"
          role="tab"
          aria-selected={tab === "awards"}
          aria-controls="tabpanel-awards"
          variant={tab === "awards" ? "secondary" : "ghost"}
          size="sm"
          onClick={() => { setTab("awards"); setPage(0); }}
        >
          <Trophy className="mr-2 h-4 w-4" />
          Award Winners
        </Button>
        <Button
          id="tab-friend"
          role="tab"
          aria-selected={tab === "friend"}
          aria-controls="tabpanel-friend"
          variant={tab === "friend" ? "secondary" : "ghost"}
          size="sm"
          onClick={() => { setTab("friend"); setPage(0); }}
        >
          <UserPlus className="mr-2 h-4 w-4" />
          Recommend to a Friend
        </Button>
      </div>

      {/* AI (LLM) provider tab */}
      {tab === "ai" && (
        <div role="tabpanel" id="tabpanel-ai" aria-labelledby="tab-ai">
          {/* Status and Stats Cards */}
          <div className="grid gap-4 md:grid-cols-2">
            <StatusCard status={status?.data} isLoading={statusLoading} />
            <EmbeddingStatsCard />
          </div>

          {/* Engine switcher — one tab per registered Provider plus an
              "All" tab that fans out across every available engine. The
              list comes from GET /api/recommendations/providers so new
              engines show up without a frontend change. Disabled providers
              (available=false) are rendered as non-clickable tabs with a
              tooltip explaining why. */}
          <div
            className="mt-4 flex flex-wrap items-center gap-1 rounded-md border border-border p-0.5"
            role="tablist"
            aria-label="Recommendation engine"
          >
            <Button
              id="engine-tab-all"
              role="tab"
              aria-selected={engine === ALL_ENGINES}
              aria-controls="tabpanel-ai"
              variant={engine === ALL_ENGINES ? "secondary" : "ghost"}
              size="sm"
              onClick={() => {
                setEngine(ALL_ENGINES);
                setPage(0);
              }}
            >
              All
            </Button>
            {providers.map((p) => (
              <Button
                key={p.id}
                id={`engine-tab-${p.id}`}
                role="tab"
                aria-selected={engine === p.id}
                aria-controls="tabpanel-ai"
                aria-disabled={!p.available}
                variant={engine === p.id ? "secondary" : "ghost"}
                size="sm"
                disabled={!p.available}
                title={
                  p.available
                    ? p.displayName
                    : `${p.displayName} is not available. Check the engine's configuration.`
                }
                onClick={() => {
                  if (!p.available) return;
                  setEngine(p.id);
                  setPage(0);
                }}
              >
                {p.displayName}
              </Button>
            ))}
          </div>

          {/* Recent Recommendations */}
          <div className="mt-6">
            <h2 className="mb-4 text-lg font-semibold">
              Recent Recommendations
            </h2>
            {recsLoading ? (
              <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
                {Array.from({ length: 6 }).map((_, i) => (
                  <Card key={i}>
                    <CardContent className="pt-6">
                      <div className="flex flex-col gap-2">
                        <Skeleton className="h-5 w-3/4" />
                        <Skeleton className="h-4 w-1/2" />
                        <Skeleton className="h-4 w-full" />
                      </div>
                    </CardContent>
                  </Card>
                ))}
              </div>
            ) : recs.length === 0 ? (
              <Card>
                <CardContent className="flex flex-col items-center gap-4 py-12">
                  <Sparkles className="h-12 w-12 text-muted-foreground/50" />
                  <div className="text-center">
                    <h3 className="font-semibold">No recommendations yet</h3>
                    <p className="text-sm text-muted-foreground">
                      Generate recommendations from a book's detail page, or
                      embed your library to enable similarity-based suggestions.
                    </p>
                  </div>
                </CardContent>
              </Card>
            ) : (
              <>
                {dismissMutation.isError && (
                  <div className="mb-4 flex items-center gap-2 rounded-md bg-destructive/10 p-3 text-sm text-destructive">
                    <AlertCircle className="h-4 w-4 shrink-0" />
                    Failed to dismiss recommendation:{" "}
                    {dismissMutation.error.message}
                  </div>
                )}
                <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
                  {recs.map((rec) => (
                    <RecommendationCard
                      key={rec.id}
                      rec={rec}
                      onDismiss={(id) => dismissMutation.mutate(id)}
                    />
                  ))}
                </div>

                {/* Pagination */}
                {totalPages > 1 && (
                  <div className="mt-4 flex items-center justify-center gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => setPage((p) => Math.max(0, p - 1))}
                      disabled={page === 0}
                    >
                      Previous
                    </Button>
                    <span className="text-sm text-muted-foreground">
                      Page {page + 1} of {totalPages}
                    </span>
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() =>
                        setPage((p) => Math.min(totalPages - 1, p + 1))
                      }
                      disabled={page >= totalPages - 1}
                    >
                      Next
                    </Button>
                  </div>
                )}
              </>
            )}
          </div>
        </div>
      )}

      {/* Award Winners Tab */}
      {tab === "awards" && (
        <div role="tabpanel" id="tabpanel-awards" aria-labelledby="tab-awards">
          <AwardWinnersTab />
        </div>
      )}

      {/* Recommend to a Friend Tab */}
      {tab === "friend" && (
        <div role="tabpanel" id="tabpanel-friend" aria-labelledby="tab-friend">
          <RecommendToFriendTab />
        </div>
      )}
    </div>
  );
}

export default Recommendations;
