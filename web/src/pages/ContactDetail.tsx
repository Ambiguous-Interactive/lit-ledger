import { useState } from "react";
import { useParams, Link } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Mail, Phone, MapPin, Pencil } from "lucide-react";
import { Button, buttonVariants } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  CardDescription,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Skeleton } from "@/components/ui/skeleton";
import { Separator } from "@/components/ui/separator";
import DataErrorState from "@/components/DataErrorState";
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

function ContactDetailSkeleton() {
  return (
    <div className="space-y-6">
      <div className="flex items-center gap-4">
        <Skeleton className="h-9 w-9" />
        <Skeleton className="h-8 w-48" />
      </div>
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
  );
}

function ContactDetail() {
  const { id } = useParams<{ id: string }>();
  const contactId = Number(id);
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
    queryKey: ["contacts", contactId, "loans"],
    queryFn: () => getContactLoans(contactId),
    enabled: !isNaN(contactId),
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
      void queryClient.invalidateQueries({
        queryKey: ["contacts", contactId, "loans"],
      });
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
      <div className="space-y-4">
        <Link
          to="/contacts"
          className={buttonVariants({ variant: "ghost", size: "sm" })}
        >
          <ArrowLeft className="h-4 w-4" />
          Back to Contacts
        </Link>
        <DataErrorState
          message="Couldn't load contact details."
          onRetry={() => contactQuery.refetch()}
        />
      </div>
    );
  }

  const contact = contactQuery.data?.data;
  if (!contact) {
    return (
      <div className="space-y-4">
        <Link
          to="/contacts"
          className={buttonVariants({ variant: "ghost", size: "sm" })}
        >
          <ArrowLeft className="h-4 w-4" />
          Back to Contacts
        </Link>
        <p className="text-sm text-muted-foreground">Contact not found.</p>
      </div>
    );
  }

  const loans = loansQuery.data?.data ?? [];

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-3">
          <Link
            to="/contacts"
            className={buttonVariants({ variant: "ghost", size: "icon" })}
            aria-label="Back to Contacts"
          >
            <ArrowLeft className="h-4 w-4" />
            <span className="sr-only">Back to Contacts</span>
          </Link>
          <div>
            <h1 className="text-3xl font-bold text-foreground">
              {contact.name}
            </h1>
            <div className="mt-1 flex flex-wrap items-center gap-2">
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
          </div>
        </div>

        <Button variant="outline" onClick={openEditDialog}>
          <Pencil className="h-4 w-4" />
          Edit
        </Button>

        <Dialog open={editDialogOpen} onOpenChange={setEditDialogOpen}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Edit Contact</DialogTitle>
              <DialogDescription>
                Update the contact information.
              </DialogDescription>
            </DialogHeader>
            <form onSubmit={handleEditSubmit} className="space-y-4">
              <div className="space-y-2">
                <label htmlFor="edit-name" className="text-sm font-medium">
                  Name <span className="text-destructive">*</span>
                </label>
                <Input
                  id="edit-name"
                  required
                  value={editForm.name}
                  onChange={(e) =>
                    setEditForm((prev) => ({ ...prev, name: e.target.value }))
                  }
                />
              </div>
              <div className="space-y-2">
                <label htmlFor="edit-email" className="text-sm font-medium">
                  Email
                </label>
                <Input
                  id="edit-email"
                  type="email"
                  value={editForm.email}
                  onChange={(e) =>
                    setEditForm((prev) => ({ ...prev, email: e.target.value }))
                  }
                />
              </div>
              <div className="space-y-2">
                <label htmlFor="edit-phone" className="text-sm font-medium">
                  Phone
                </label>
                <Input
                  id="edit-phone"
                  type="tel"
                  value={editForm.phone}
                  onChange={(e) =>
                    setEditForm((prev) => ({ ...prev, phone: e.target.value }))
                  }
                />
              </div>
              <div className="space-y-2">
                <label htmlFor="edit-address" className="text-sm font-medium">
                  Address
                </label>
                <Input
                  id="edit-address"
                  value={editForm.address}
                  onChange={(e) =>
                    setEditForm((prev) => ({
                      ...prev,
                      address: e.target.value,
                    }))
                  }
                />
              </div>
              <div className="space-y-2">
                <label htmlFor="edit-notes" className="text-sm font-medium">
                  Notes
                </label>
                <Textarea
                  id="edit-notes"
                  value={editForm.notes}
                  onChange={(e) =>
                    setEditForm((prev) => ({ ...prev, notes: e.target.value }))
                  }
                />
              </div>
              {updateMutation.isError && (
                <p className="text-sm text-destructive">
                  Failed to update contact. Please try again.
                </p>
              )}
              <DialogFooter>
                <Button type="submit" disabled={updateMutation.isPending}>
                  {updateMutation.isPending ? "Saving..." : "Save Changes"}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>
      </div>

      {/* Contact Info Card */}
      <Card>
        <CardHeader>
          <CardTitle>Contact Information</CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <p className="text-sm font-medium text-muted-foreground">Name</p>
              <p className="text-sm">{contact.name}</p>
            </div>
            {contact.email && (
              <div>
                <p className="text-sm font-medium text-muted-foreground">
                  Email
                </p>
                <p className="flex items-center gap-1.5 text-sm">
                  <Mail className="h-3.5 w-3.5 text-muted-foreground" />
                  {contact.email}
                </p>
              </div>
            )}
            {contact.phone && (
              <div>
                <p className="text-sm font-medium text-muted-foreground">
                  Phone
                </p>
                <p className="flex items-center gap-1.5 text-sm">
                  <Phone className="h-3.5 w-3.5 text-muted-foreground" />
                  {contact.phone}
                </p>
              </div>
            )}
            {contact.address && (
              <div>
                <p className="text-sm font-medium text-muted-foreground">
                  Address
                </p>
                <p className="flex items-center gap-1.5 text-sm">
                  <MapPin className="h-3.5 w-3.5 text-muted-foreground" />
                  {contact.address}
                </p>
              </div>
            )}
          </div>
          {contact.notes && (
            <>
              <Separator />
              <div>
                <p className="text-sm font-medium text-muted-foreground">
                  Notes
                </p>
                <p className="mt-1 whitespace-pre-wrap text-sm">
                  {contact.notes}
                </p>
              </div>
            </>
          )}
        </CardContent>
      </Card>

      {/* Loans Section */}
      <Card>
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
        <CardContent>
          {loansQuery.isLoading ? (
            <div className="space-y-3">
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
            <p className="py-6 text-center text-sm text-muted-foreground">
              No loans for this contact.
            </p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Type</TableHead>
                  <TableHead>Book Instance ID</TableHead>
                  <TableHead>Date Out</TableHead>
                  <TableHead>Expected Return</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead className="text-right">Actions</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {loans.map((loan) => {
                  const active = isLoanActive(loan);
                  const isReturning = returningLoanId === loan.id;

                  return (
                    <TableRow key={loan.id}>
                      <TableCell>
                        <Badge variant={loanTypeBadgeVariant(loan.type)}>
                          {loan.type}
                        </Badge>
                      </TableCell>
                      <TableCell>{loan.bookInstanceId}</TableCell>
                      <TableCell>{formatDate(loan.dateOut)}</TableCell>
                      <TableCell>
                        {loan.expectedReturnDate
                          ? formatDate(loan.expectedReturnDate)
                          : "--"}
                      </TableCell>
                      <TableCell>
                        {active ? (
                          <Badge className="border-transparent bg-success-bg text-foreground">
                            Active
                          </Badge>
                        ) : (
                          <Badge variant="secondary">Returned</Badge>
                        )}
                      </TableCell>
                      <TableCell className="text-right">
                        {active && (
                          <Button
                            variant="outline"
                            size="sm"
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
            <p className="mt-3 text-sm text-destructive">
              Failed to mark loan as returned. Please try again.
            </p>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

export default ContactDetail;
