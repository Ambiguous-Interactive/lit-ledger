import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { ContentReportView, ListResponse } from "@/lib/types";
import { Flag, ShieldCheck } from "lucide-react";
import DataErrorState from "@/components/DataErrorState";
import EmptyState from "@/components/EmptyState";
import PageShell from "@/components/page-shell";
import { Badge } from "@/components/ui/badge";
import { Banner } from "@/components/ui/banner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormField } from "@/components/ui/form-field";
import { Select } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { dismissReport, getLibraries, listReports } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";

const reportsPageSize = 20;

// Mutations have no query signal to reuse; a never-aborted controller's
// signal keeps the contract-client transport identical to queries.
const reportMutationSignal = new AbortController().signal;

/** The row's subject: the flagged book's title, or the flagged member. */
function reportSubject(report: ContentReportView): string {
  return report.bookTitle ?? report.reportedUserName ?? "Unknown report";
}

function ReportsLoading() {
  return (
    <div
      role="status"
      aria-label="Loading reports"
      aria-busy="true"
      data-testid="reports-loading"
      className="space-y-3"
    >
      <Skeleton className="h-11 w-full max-w-sm" />
      <Skeleton className="h-10 w-full" />
      {Array.from({ length: 3 }).map((_, index) => (
        <Skeleton key={index} className="h-12 w-full" />
      ))}
    </div>
  );
}

function Reports() {
  const auth = useAuth();
  const queryClient = useQueryClient();
  const [selectedLibraryId, setSelectedLibraryId] = useState<number | null>(
    null,
  );
  const [page, setPage] = useState(0);
  const [dismissTarget, setDismissTarget] = useState<ContentReportView | null>(
    null,
  );
  const [dismissNote, setDismissNote] = useState("");
  const offset = page * reportsPageSize;

  const librariesQuery = useQuery({
    queryKey: ["libraries", { limit: 100 }],
    queryFn: () => getLibraries({ limit: 100 }),
  });

  const libraries = librariesQuery.data?.data ?? [];
  const manageableLibraries = libraries.filter(
    (library) =>
      auth.isInstanceAdmin ||
      auth.principal?.libraryRoles[String(library.id)] === "library_admin",
  );

  const selectedLibrary =
    manageableLibraries.find((library) => library.id === selectedLibraryId) ??
    manageableLibraries[0] ??
    null;
  const reportsLibraryId = selectedLibrary?.id;

  const reportsQuery = useQuery({
    queryKey: ["reports", reportsLibraryId, offset],
    queryFn: ({ signal }) =>
      listReports(
        { libraryId: reportsLibraryId ?? 0, limit: reportsPageSize, offset },
        signal,
      ),
    enabled: reportsLibraryId !== undefined,
    // Pagination keeps the previous page as placeholder, but a library
    // switch must render loading, never the other library's rows.
    placeholderData: (previousData, previousQuery) =>
      previousQuery?.queryKey[1] === reportsLibraryId
        ? previousData
        : undefined,
  });

  const dismissMutation = useMutation({
    mutationFn: (variables: { id: number; note?: string }) =>
      dismissReport(
        variables.id,
        { note: variables.note },
        reportMutationSignal,
      ),
    onSuccess: (_result, variables) => {
      setDismissTarget((current) =>
        current?.id === variables.id ? null : current,
      );
      setDismissNote("");
      void queryClient.invalidateQueries({ queryKey: ["reports"] }).then(() => {
        // Dismissing a full last page can leave the offset past the final
        // row: when the refreshed page comes back empty, step back one
        // page so the queue never rests on an empty page.
        const refreshed = queryClient.getQueryData<
          ListResponse<ContentReportView>
        >(["reports", reportsLibraryId, offset]);
        if (offset > 0 && refreshed?.data.length === 0) {
          setPage(Math.max(0, page - 1));
        }
      });
    },
  });

  const reports = reportsQuery.data?.data ?? [];
  const total = reportsQuery.data?.meta.total ?? 0;
  const lastPage = Math.max(0, Math.ceil(total / reportsPageSize) - 1);
  const canGoPrevious = page > 0;
  const canGoNext = page < lastPage;
  const rowRange =
    reports.length === 1
      ? offset + 1
      : `${offset + 1}–${offset + reports.length}`;

  return (
    <PageShell
      kind="reports"
      data-testid="reports-root"
      eyebrow="Library admin"
      title="Reports"
      description="Review open reports members filed with your library's admins."
    >
      {librariesQuery.isLoading ? (
        <ReportsLoading />
      ) : librariesQuery.isError ? (
        <DataErrorState
          message="Couldn't load libraries."
          onRetry={() => librariesQuery.refetch()}
        />
      ) : libraries.length === 0 ? (
        <EmptyState
          icon={ShieldCheck}
          title="No managed libraries"
          description="Libraries you can manage will appear here."
        />
      ) : manageableLibraries.length === 0 ? (
        <EmptyState
          icon={ShieldCheck}
          title="No report administration"
          description="Reports from libraries you administer will appear here."
        />
      ) : (
        <div className="space-y-4" data-testid="reports-body">
          <FormField id="managed-library" label="Managed library">
            <Select
              value={selectedLibrary?.id.toString() ?? ""}
              onChange={(event) => {
                setSelectedLibraryId(Number(event.target.value));
                setPage(0);
                setDismissTarget(null);
                setDismissNote("");
                dismissMutation.reset();
              }}
              disabled={dismissMutation.isPending}
            >
              {manageableLibraries.map((library) => (
                <option key={library.id} value={library.id}>
                  {library.name}
                </option>
              ))}
            </Select>
          </FormField>

          {reportsQuery.isLoading || selectedLibrary === null ? (
            <ReportsLoading />
          ) : reportsQuery.isError ? (
            <DataErrorState
              message="Couldn't load reports."
              onRetry={() => reportsQuery.refetch()}
            />
          ) : reports.length === 0 ? (
            <EmptyState
              icon={Flag}
              title="No open reports"
              description="Reports members file with this library will appear here."
            />
          ) : (
            <>
              <p
                className="text-sm text-muted-foreground"
                data-testid="reports-meta"
              >
                Showing {rowRange} of {total} open{" "}
                {total === 1 ? "report" : "reports"}
              </p>
              <Table
                aria-label={`Content reports for ${selectedLibrary.name}`}
                data-testid="reports-table"
              >
                <TableHeader>
                  <TableRow>
                    <TableHead>Reported</TableHead>
                    <TableHead>Reporter</TableHead>
                    <TableHead>Reason</TableHead>
                    <TableHead>Created</TableHead>
                    <TableHead className="text-right">Actions</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {reports.map((report) => (
                    <TableRow key={report.id}>
                      <TableCell className="font-medium">
                        <div className="flex items-center gap-2">
                          <Badge variant="secondary">
                            {report.bookId != null ? "Book" : "Member"}
                          </Badge>
                          <span>{reportSubject(report)}</span>
                        </div>
                      </TableCell>
                      <TableCell>
                        <span className="text-muted-foreground">
                          User {report.reporterUserId}
                        </span>
                      </TableCell>
                      <TableCell className="max-w-96 whitespace-pre-wrap">
                        {report.reason}
                      </TableCell>
                      <TableCell>
                        {new Date(report.createdAt).toLocaleDateString()}
                      </TableCell>
                      <TableCell className="text-right">
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          disabled={dismissMutation.isPending}
                          onClick={() => {
                            setDismissTarget(report);
                            setDismissNote("");
                            dismissMutation.reset();
                          }}
                          data-testid={`reports-dismiss-${report.id}`}
                          aria-label={`Dismiss report for ${reportSubject(report)}`}
                        >
                          Dismiss
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <p
                  className="text-sm text-muted-foreground"
                  aria-live="polite"
                  data-testid="reports-pagination-status"
                >
                  Page {page + 1} of {lastPage + 1}
                </p>
                <div className="flex gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={!canGoPrevious}
                    onClick={() => setPage(page - 1)}
                  >
                    Previous
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={!canGoNext}
                    onClick={() => setPage(page + 1)}
                  >
                    Next
                  </Button>
                </div>
              </div>
            </>
          )}
        </div>
      )}

      <Dialog
        open={dismissTarget !== null}
        onOpenChange={(open) => {
          // While a dismissal is in flight every close path — Escape,
          // overlay click, the header close button — funnels into this
          // guard, so the dialog cannot orphan the pending write.
          if (!open && dismissMutation.isPending) {
            return;
          }
          if (!open) {
            setDismissTarget(null);
            setDismissNote("");
            dismissMutation.reset();
          }
        }}
      >
        <DialogContent closeButtonDisabled={dismissMutation.isPending}>
          <DialogHeader>
            <DialogTitle>Dismiss report</DialogTitle>
            <DialogDescription>
              {dismissTarget
                ? `Close the open report for ${reportSubject(dismissTarget)}? The report stays in the audit trail.`
                : "Close this open report? The report stays in the audit trail."}
            </DialogDescription>
          </DialogHeader>
          <FormField id="report-dismiss-note" label="Note (optional)">
            <Textarea
              id="report-dismiss-note"
              value={dismissNote}
              onChange={(event) => setDismissNote(event.target.value)}
              disabled={dismissMutation.isPending}
              placeholder="Why this report was dismissed"
            />
          </FormField>
          {dismissMutation.isError && (
            <Banner tone="error" title="Couldn't dismiss report">
              {dismissMutation.error instanceof Error
                ? dismissMutation.error.message
                : "The report could not be dismissed."}
            </Banner>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={dismissMutation.isPending}
              onClick={() => {
                setDismissTarget(null);
                setDismissNote("");
                dismissMutation.reset();
              }}
            >
              Cancel
            </Button>
            <Button
              type="button"
              disabled={dismissMutation.isPending}
              onClick={() => {
                if (dismissTarget === null) {
                  return;
                }
                const note = dismissNote.trim();
                dismissMutation.mutate({
                  id: dismissTarget.id,
                  ...(note === "" ? {} : { note }),
                });
              }}
              data-testid="reports-dismiss-confirm"
            >
              {dismissMutation.isPending ? "Dismissing" : "Dismiss report"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </PageShell>
  );
}

export default Reports;
