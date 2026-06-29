import { useState } from "react";
import { Link } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowLeftRight } from "lucide-react";
import PageShell from "@/components/page-shell";
import { Banner } from "@/components/ui/banner";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import DataErrorState from "@/components/DataErrorState";
import EmptyState from "@/components/EmptyState";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";
import { getLoans, returnLoan } from "@/lib/api";
import { cn } from "@/lib/utils";
import { formatDate, loanTypeBadgeVariant, isLoanActive } from "@/lib/format";
import type { Loan } from "@/lib/types";

function isOverdue(loan: Loan): boolean {
  if (!isLoanActive(loan) || !loan.expectedReturnDate) return false;
  return new Date(loan.expectedReturnDate) < new Date();
}

function LoansTableSkeleton() {
  return (
    <div
      role="status"
      aria-label="Loading active loans"
      aria-busy="true"
      data-testid="loans-loading"
      className="space-y-3"
    >
      <Skeleton className="h-10 w-full" />
      {Array.from({ length: 5 }).map((_, i) => (
        <Skeleton key={i} className="h-12 w-full" />
      ))}
    </div>
  );
}

function Loans() {
  const queryClient = useQueryClient();
  // Realtime invalidation: `loans` events fire on check-out / return /
  // edit; `books` events matter because each row links to a book and the
  // page surfaces book identity through the loan record. Either topic's
  // event causes the active-loans list to refetch — no polling.
  useRealtimeInvalidate(["loans", "books"]);
  const [returningLoanId, setReturningLoanId] = useState<number | null>(null);

  const loansQuery = useQuery({
    queryKey: ["loans"],
    queryFn: () => getLoans(),
  });

  const returnMutation = useMutation({
    mutationFn: (loanId: number) => returnLoan(loanId),
    onMutate: (loanId) => {
      setReturningLoanId(loanId);
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["loans"] });
    },
    onSettled: () => {
      setReturningLoanId(null);
    },
  });

  const allLoans = loansQuery.data?.data ?? [];

  return (
    <PageShell
      kind="loans"
      data-testid="loans-root"
      eyebrow="Loan tracking"
      title="Active Loans"
      description={
        !loansQuery.isLoading && !loansQuery.isError ? (
          <>
            {allLoans.length} active {allLoans.length === 1 ? "loan" : "loans"}.{" "}
            Returned loans can be viewed on individual contact pages.
          </>
        ) : undefined
      }
    >
      <div data-testid="loans-body">
        {/* Content */}
        {loansQuery.isLoading ? (
          <LoansTableSkeleton />
        ) : loansQuery.isError ? (
          <DataErrorState
            message="Couldn't load loans."
            onRetry={() => loansQuery.refetch()}
          />
        ) : allLoans.length === 0 ? (
          <EmptyState icon={ArrowLeftRight} title="No active loans" />
        ) : (
          <Table aria-label="Active loans" data-testid="loans-table">
            <TableHeader>
              <TableRow>
                <TableHead>Type</TableHead>
                <TableHead>Book #</TableHead>
                <TableHead>Contact</TableHead>
                <TableHead>Date Out</TableHead>
                <TableHead>Expected Return</TableHead>
                <TableHead>Status</TableHead>
                <TableHead className="text-right">Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {allLoans.map((loan) => {
                const overdue = isOverdue(loan);
                const isReturning = returningLoanId === loan.id;

                return (
                  <TableRow
                    key={loan.id}
                    className={cn(
                      overdue && "border-l-2 border-l-warning bg-warning-bg/50",
                    )}
                  >
                    <TableCell>
                      <Badge variant={loanTypeBadgeVariant(loan.type)}>
                        {loan.type}
                      </Badge>
                    </TableCell>
                    <TableCell className="font-mono text-xs">
                      #{loan.bookInstanceId}
                    </TableCell>
                    <TableCell>
                      <Link
                        to={`/contacts/${loan.contactId}`}
                        className="text-primary underline-offset-4 hover:underline"
                      >
                        Contact #{loan.contactId}
                      </Link>
                    </TableCell>
                    <TableCell>{formatDate(loan.dateOut)}</TableCell>
                    <TableCell>
                      {loan.expectedReturnDate
                        ? formatDate(loan.expectedReturnDate)
                        : "--"}
                    </TableCell>
                    <TableCell>
                      {overdue ? (
                        <Badge variant="destructive">Overdue</Badge>
                      ) : (
                        <Badge className="border-transparent bg-success-bg text-foreground">
                          Active
                        </Badge>
                      )}
                    </TableCell>
                    <TableCell className="text-right">
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={isReturning}
                        onClick={() => returnMutation.mutate(loan.id)}
                      >
                        {isReturning ? "Returning..." : "Mark Returned"}
                      </Button>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        )}
      </div>

      {returnMutation.isError && (
        <Banner
          tone="error"
          title="Failed to mark loan as returned. Please try again."
        />
      )}
    </PageShell>
  );
}

export default Loans;
