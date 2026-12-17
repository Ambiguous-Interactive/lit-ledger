import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";
import { useMemo, useState } from "react";
import { useParams, Link } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  ArrowLeft,
  ArrowLeftRight,
  Mail,
  Phone,
  MapPin,
  Pencil,
} from "lucide-react";
import PageShell from "@/components/page-shell";
import { Banner } from "@/components/ui/banner";
import { Button, buttonVariants } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { KV, KVList } from "@/components/ui/kv";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  CardDescription,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { FormField } from "@/components/ui/form-field";
import { Skeleton } from "@/components/ui/skeleton";
import DataErrorState from "@/components/DataErrorState";
import EmptyState from "@/components/EmptyState";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import {
  getContact,
  getContactLoans,
  updateContact,
  returnLoan,
} from "@/lib/api";
import { formatDate, loanTypeBadgeVariant, isLoanActive } from "@/lib/format";
import type { CreateContactRequest } from "@/lib/types";
import { cn } from "@/lib/utils";

const loanCellClassName = "p-0 @2xl:px-4 @2xl:py-3";
const compactLoanLabelClassName =
  "block text-xs text-muted-foreground @2xl:hidden";

function ContactDetailBackAction({ iconOnly = false }: { iconOnly?: boolean }) {
  return (
    <Link
      to="/contacts"
      className={buttonVariants({
        variant: "ghost",
        size: iconOnly ? "icon" : "sm",
      })}
      aria-label={iconOnly ? "Back to Contacts" : undefined}
    >
      <ArrowLeft className="h-4 w-4" />
      {iconOnly ? <span className="sr-only">Back to Contacts</span> : null}
      {iconOnly ? null : "Back to Contacts"}
    </Link>
  );
}

function ContactDetailFallbackShell({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <PageShell
      kind="contact-detail"
      data-testid="contact-detail-root"
      eyebrow="Contact detail"
      title={title}
      actions={<ContactDetailBackAction />}
    >
      {children}
    </PageShell>
  );
}

function ContactDetailSkeleton() {
  return (
    <ContactDetailFallbackShell title="Loading contact">
      <div
        aria-busy="true"
        data-testid="contact-detail-loading-skeleton"
        className="space-y-6"
      >
        <Card>
          <CardHeader>
            <Skeleton className="h-6 w-32" />
          </CardHeader>
          <CardContent className="space-y-3">
            <Skeleton className="h-4 w-64" />
            <Skeleton className="h-4 w-48" />
            <Skeleton className="h-4 w-56" />
            <Skeleton className="h-4 w-72" />
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <Skeleton className="h-6 w-24" />
          </CardHeader>
          <CardContent>
            <Skeleton className="h-32 w-full" />
          </CardContent>
        </Card>
      </div>
    </ContactDetailFallbackShell>
  );
}

function ContactDetail() {
  const { id } = useParams<{ id: string }>();
  const contactId = Number(id);
  const contactLoansKey = useMemo(
    () => ["contacts", contactId, "loans"],
    [contactId],
  );
  useRealtimeInvalidate(["loans"], {
    enabled: !isNaN(contactId),
    queryKey: contactLoansKey,
  });
  const queryClient = useQueryClient();
  const [editDialogOpen, setEditDialogOpen] = useState(false);
  const [returningLoanId, setReturningLoanId] = useState<number | null>(null);
  const [editForm, setEditForm] = useState<CreateContactRequest>({
    name: "",
    email: "",
    phone: "",
    address: "",
    notes: "",
  });

  const contactQuery = useQuery({
    queryKey: ["contacts", contactId],
    queryFn: () => getContact(contactId),
    enabled: !isNaN(contactId),
  });

  const loansQuery = useQuery({
    queryKey: contactLoansKey,
    queryFn: () => getContactLoans(contactId),
    enabled: !isNaN(contactId),
    // A different browser can return a loan while this contact is closed.
    refetchOnMount: "always",
  });

  const updateMutation = useMutation({
    mutationFn: (data: CreateContactRequest) => updateContact(contactId, data),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["contacts", contactId] });
      setEditDialogOpen(false);
    },
  });

  const returnMutation = useMutation({
    mutationFn: (loanId: number) => returnLoan(loanId),
    onMutate: (loanId) => {
      setReturningLoanId(loanId);
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["contacts"] });
      void queryClient.invalidateQueries({ queryKey: ["loans"] });
    },
    onSettled: () => {
      setReturningLoanId(null);
    },
  });

  const openEditDialog = () => {
    const contact = contactQuery.data?.data;
    if (contact) {
      setEditForm({
        name: contact.name,
        email: contact.email ?? "",
        phone: contact.phone ?? "",
        address: contact.address ?? "",
        notes: contact.notes ?? "",
      });
    }
    updateMutation.reset();
    setEditDialogOpen(true);
  };

  const handleEditSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    updateMutation.mutate(editForm);
  };

  if (contactQuery.isLoading) {
    return <ContactDetailSkeleton />;
  }

  if (contactQuery.isError) {
    return (
      <ContactDetailFallbackShell title="Contact unavailable">
        <DataErrorState
          message="Couldn't load contact details."
          onRetry={() => contactQuery.refetch()}
        />
      </ContactDetailFallbackShell>
    );
  }

  const contact = contactQuery.data?.data;
  if (!contact) {
    return (
      <ContactDetailFallbackShell title="Contact not found">
        <p className="text-sm text-muted-foreground">Contact not found.</p>
      </ContactDetailFallbackShell>
    );
  }

  const loans = loansQuery.data?.data ?? [];
  const headerDescription =
    contact.email || contact.phone ? (
      <div className="flex flex-wrap items-center gap-2">
        {contact.email && (
          <span className="flex items-center gap-1 text-sm text-muted-foreground">
            <Mail className="h-3.5 w-3.5" />
            {contact.email}
          </span>
        )}
        {contact.phone && (
          <span className="flex items-center gap-1 text-sm text-muted-foreground">
            <Phone className="h-3.5 w-3.5" />
            {contact.phone}
          </span>
        )}
      </div>
    ) : undefined;

  return (
    <PageShell
      kind="contact-detail"
      data-testid="contact-detail-root"
      eyebrow="Contact detail"
      title={contact.name}
      description={headerDescription}
      actions={
        <>
          <ContactDetailBackAction iconOnly />
          <Button variant="outline" onClick={openEditDialog}>
            <Pencil className="h-4 w-4" />
            Edit
          </Button>
        </>
      }
    >
      <Dialog open={editDialogOpen} onOpenChange={setEditDialogOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Edit Contact</DialogTitle>
            <DialogDescription>
              Update the contact information.
            </DialogDescription>
          </DialogHeader>
          <form onSubmit={handleEditSubmit} className="space-y-4">
            <FormField id="contact-edit-name" label="Name" required>
              <Input
                value={editForm.name}
                onChange={(e) =>
                  setEditForm((prev) => ({ ...prev, name: e.target.value }))
                }
              />
            </FormField>
            <FormField id="contact-edit-email" label="Email">
              <Input
                type="email"
                value={editForm.email}
                onChange={(e) =>
                  setEditForm((prev) => ({ ...prev, email: e.target.value }))
                }
              />
            </FormField>
            <FormField id="contact-edit-phone" label="Phone">
              <Input
                type="tel"
                value={editForm.phone}
                onChange={(e) =>
                  setEditForm((prev) => ({ ...prev, phone: e.target.value }))
                }
              />
            </FormField>
            <FormField id="contact-edit-address" label="Address">
              <Input
                value={editForm.address}
                onChange={(e) =>
                  setEditForm((prev) => ({
                    ...prev,
                    address: e.target.value,
                  }))
                }
              />
            </FormField>
            <FormField id="contact-edit-notes" label="Notes">
              <Textarea
                value={editForm.notes}
                onChange={(e) =>
                  setEditForm((prev) => ({ ...prev, notes: e.target.value }))
                }
              />
            </FormField>
            {updateMutation.isError && (
              <Banner
                tone="error"
                title="Failed to update contact. Please try again."
              />
            )}
            <DialogFooter>
              <Button type="submit" disabled={updateMutation.isPending}>
                {updateMutation.isPending ? "Saving..." : "Save Changes"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Contact Info Card */}
      <Card data-testid="contact-info-card">
        <CardHeader>
          <CardTitle role="heading" aria-level={2}>
            Contact Information
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          <KVList
            aria-label="Contact information"
            data-testid="contact-info-list"
          >
            <KV label="Name" value={contact.name} />
            {contact.email && (
              <KV
                label="Email"
                value={
                  <span className="inline-flex max-w-full items-center justify-end gap-1.5">
                    <Mail className="h-3.5 w-3.5 text-muted-foreground" />
                    <span className="truncate">{contact.email}</span>
                  </span>
                }
              />
            )}
            {contact.phone && (
              <KV
                label="Phone"
                value={
                  <span className="inline-flex items-center justify-end gap-1.5">
                    <Phone className="h-3.5 w-3.5 text-muted-foreground" />
                    {contact.phone}
                  </span>
                }
              />
            )}
            {contact.address && (
              <KV
                label="Address"
                value={
                  <span className="inline-flex max-w-full items-center justify-end gap-1.5">
                    <MapPin className="h-3.5 w-3.5 text-muted-foreground" />
                    <span>{contact.address}</span>
                  </span>
                }
              />
            )}
            {contact.notes && (
              <KV
                label="Notes"
                className="border-t border-border-subtle pt-3"
                valueClassName="text-left"
                value={
                  <span className="block whitespace-pre-wrap">
                    {contact.notes}
                  </span>
                }
              />
            )}
          </KVList>
        </CardContent>
      </Card>

      {/* Loans Section */}
      <Card data-testid="contact-loans-card">
        <CardHeader>
          <div className="flex items-start justify-between gap-4">
            <div>
              <CardTitle>Loans</CardTitle>
              <CardDescription>Loan history for this contact.</CardDescription>
            </div>
            <Link
              to="/loans"
              className={buttonVariants({ variant: "link", size: "sm" })}
            >
              View all loans
            </Link>
          </div>
        </CardHeader>
        <CardContent className="@container">
          {loansQuery.isLoading ? (
            <div
              role="status"
              aria-label="Loading contact loans"
              aria-busy="true"
              data-testid="contact-loans-loading"
              className="space-y-3"
            >
              {Array.from({ length: 3 }).map((_, i) => (
                <Skeleton key={i} className="h-10 w-full" />
              ))}
            </div>
          ) : loansQuery.isError ? (
            <DataErrorState
              message="Couldn't load loans."
              onRetry={() => loansQuery.refetch()}
              compact
            />
          ) : loans.length === 0 ? (
            <EmptyState
              icon={ArrowLeftRight}
              title="No loans for this contact."
              compact
            />
          ) : (
            // Keep table navigation when the compact layout uses grid rows.
            <Table
              role="table"
              aria-label="Contact loans"
              data-testid="contact-loans-table"
              className="block @2xl:table"
            >
              <TableHeader role="rowgroup" className="sr-only @2xl:not-sr-only">
                <TableRow role="row">
                  <TableHead scope="col">Type</TableHead>
                  <TableHead scope="col">Book Instance ID</TableHead>
                  <TableHead scope="col">Date Out</TableHead>
                  <TableHead scope="col">Expected Return</TableHead>
                  <TableHead scope="col">Status</TableHead>
                  <TableHead scope="col" className="text-right">
                    Actions
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody role="rowgroup" className="block @2xl:table-row-group">
                {loans.map((loan) => {
                  const active = isLoanActive(loan);
                  const isReturning = returningLoanId === loan.id;

                  return (
                    <TableRow
                      key={loan.id}
                      role="row"
                      className="grid grid-cols-2 items-center gap-x-3 gap-y-2 py-3 @2xl:table-row @2xl:p-0"
                    >
                      <TableCell role="cell" className={loanCellClassName}>
                        <Badge variant={loanTypeBadgeVariant(loan.type)}>
                          {loan.type}
                        </Badge>
                      </TableCell>
                      <TableCell
                        role="cell"
                        className={cn(
                          loanCellClassName,
                          "text-right @2xl:text-left",
                        )}
                      >
                        <span aria-hidden="true" className="@2xl:hidden">
                          Copy{" "}
                        </span>
                        {loan.bookInstanceId}
                      </TableCell>
                      <TableCell role="cell" className={loanCellClassName}>
                        <span
                          aria-hidden="true"
                          className={compactLoanLabelClassName}
                        >
                          Date out
                        </span>
                        {formatDate(loan.dateOut)}
                      </TableCell>
                      <TableCell role="cell" className={loanCellClassName}>
                        <span
                          aria-hidden="true"
                          className={compactLoanLabelClassName}
                        >
                          Due
                        </span>
                        {loan.expectedReturnDate
                          ? formatDate(loan.expectedReturnDate)
                          : "--"}
                      </TableCell>
                      <TableCell role="cell" className={loanCellClassName}>
                        {active ? (
                          <Badge className="border-transparent bg-success-bg text-foreground">
                            Active
                          </Badge>
                        ) : (
                          <Badge variant="secondary">Returned</Badge>
                        )}
                      </TableCell>
                      <TableCell
                        role="cell"
                        className={cn(loanCellClassName, "text-right")}
                      >
                        {active && (
                          <Button
                            variant="outline"
                            size="sm"
                            className="h-11 @2xl:h-8"
                            disabled={isReturning}
                            onClick={() => returnMutation.mutate(loan.id)}
                          >
                            {isReturning ? "Returning..." : "Return"}
                          </Button>
                        )}
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          )}
          {returnMutation.isError && (
            <Banner
              className="mt-3"
              tone="error"
              title="Failed to mark loan as returned. Please try again."
            />
          )}
        </CardContent>
      </Card>
    </PageShell>
  );
}

export default ContactDetail;
