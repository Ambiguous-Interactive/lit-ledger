import { useState } from "react";
import { Link } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { UserPlus, Users, Mail, Phone, Search } from "lucide-react";
import PageShell from "@/components/page-shell";
import { Banner } from "@/components/ui/banner";
import { Button, buttonVariants } from "@/components/ui/button";
import { KV, KVList } from "@/components/ui/kv";
import {
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { FormField } from "@/components/ui/form-field";
import { Skeleton } from "@/components/ui/skeleton";
import DataErrorState from "@/components/DataErrorState";
import EmptyState from "@/components/EmptyState";
import {
  Dialog,
  DialogTrigger,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
import { getContacts, createContact } from "@/lib/api";
import type { CreateContactRequest } from "@/lib/types";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";

const PAGE_LIMIT = 20;

const emptyForm: CreateContactRequest = {
  name: "",
  email: "",
  phone: "",
  address: "",
  notes: "",
};

function ContactCardSkeleton() {
  return (
    <Card>
      <CardHeader>
        <Skeleton className="h-6 w-40" />
      </CardHeader>
      <CardContent className="space-y-2">
        <Skeleton className="h-4 w-48" />
        <Skeleton className="h-4 w-36" />
        <Skeleton className="h-4 w-56" />
      </CardContent>
      <CardFooter>
        <Skeleton className="h-9 w-24" />
      </CardFooter>
    </Card>
  );
}

function Contacts() {
  const queryClient = useQueryClient();
  // Realtime invalidation: contact rows refresh when a contact changes
  // OR when a loan changes (each contact card shows derived loan info via
  // its detail page; surfacing changes promptly avoids stale counts when
  // a user returns a loan in another tab). No polling.
  useRealtimeInvalidate(["contacts", "loans"]);
  const [searchFilter, setSearchFilter] = useState("");
  const [dialogOpen, setDialogOpen] = useState(false);
  const [page, setPage] = useState(0);
  const [formData, setFormData] = useState<CreateContactRequest>({
    ...emptyForm,
  });
  const normalizedFilter = searchFilter.trim().toLowerCase();
  const isFiltering = normalizedFilter.length > 0;
  const offset = page * PAGE_LIMIT;

  const contactsQuery = useQuery({
    queryKey: [
      "contacts",
      {
        limit: isFiltering ? 100 : PAGE_LIMIT,
        offset: isFiltering ? 0 : offset,
      },
    ],
    queryFn: () =>
      getContacts({
        limit: isFiltering ? 100 : PAGE_LIMIT,
        offset: isFiltering ? 0 : offset,
      }),
    placeholderData: (previousData, previousQuery) => {
      const previousParams = previousQuery?.queryKey[1] as
        | { limit?: number; offset?: number }
        | undefined;
      return !isFiltering && previousParams?.limit === PAGE_LIMIT
        ? previousData
        : undefined;
    },
  });

  const createMutation = useMutation({
    mutationFn: (data: CreateContactRequest) => createContact(data),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["contacts"] });
      setDialogOpen(false);
      setFormData({ ...emptyForm });
    },
  });

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    createMutation.mutate(formData);
  };

  const handleDialogOpenChange = (open: boolean) => {
    setDialogOpen(open);
    if (!open) {
      setFormData({ ...emptyForm });
      createMutation.reset();
    }
  };

  const contacts = contactsQuery.data?.data ?? [];
  const currentTotal = contactsQuery.data?.meta.total ?? 0;
  const paginationTotal = isFiltering ? 0 : currentTotal;
  const hasNextPage = offset + PAGE_LIMIT < paginationTotal;
  const hasPrevPage = page > 0;
  const showPagination = !isFiltering && paginationTotal > PAGE_LIMIT;
  const paginationStart = offset + 1;
  const paginationEnd = Math.min(offset + PAGE_LIMIT, paginationTotal);

  const filteredContacts = isFiltering
    ? contacts.filter((contact) =>
        contact.name.toLowerCase().includes(normalizedFilter),
      )
    : contacts;

  return (
    <PageShell
      kind="contacts"
      data-testid="contacts-root"
      eyebrow="Contact management"
      title="Contacts"
      actions={
        <Dialog open={dialogOpen} onOpenChange={handleDialogOpenChange}>
          <DialogTrigger asChild>
            <Button>
              <UserPlus className="h-4 w-4" />
              Add Contact
            </Button>
          </DialogTrigger>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Add Contact</DialogTitle>
              <DialogDescription>
                Add a new contact to your library network.
              </DialogDescription>
            </DialogHeader>
            <form onSubmit={handleSubmit} className="space-y-4">
              <FormField id="contact-name" label="Name" required>
                <Input
                  placeholder="Full name"
                  value={formData.name}
                  onChange={(e) =>
                    setFormData((prev) => ({ ...prev, name: e.target.value }))
                  }
                />
              </FormField>
              <FormField id="contact-email" label="Email">
                <Input
                  type="email"
                  placeholder="email@example.com"
                  value={formData.email}
                  onChange={(e) =>
                    setFormData((prev) => ({ ...prev, email: e.target.value }))
                  }
                />
              </FormField>
              <FormField id="contact-phone" label="Phone">
                <Input
                  type="tel"
                  placeholder="(555) 123-4567"
                  value={formData.phone}
                  onChange={(e) =>
                    setFormData((prev) => ({ ...prev, phone: e.target.value }))
                  }
                />
              </FormField>
              <FormField id="contact-address" label="Address">
                <Input
                  placeholder="Street address"
                  value={formData.address}
                  onChange={(e) =>
                    setFormData((prev) => ({
                      ...prev,
                      address: e.target.value,
                    }))
                  }
                />
              </FormField>
              <FormField id="contact-notes" label="Notes">
                <Textarea
                  placeholder="Any additional notes..."
                  value={formData.notes}
                  onChange={(e) =>
                    setFormData((prev) => ({ ...prev, notes: e.target.value }))
                  }
                />
              </FormField>
              {createMutation.isError && (
                <Banner
                  tone="error"
                  title="Failed to create contact. Please try again."
                />
              )}
              <DialogFooter>
                <Button type="submit" disabled={createMutation.isPending}>
                  {createMutation.isPending ? "Adding..." : "Add Contact"}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>
      }
    >
      {/* Search */}
      <form
        role="search"
        aria-label="Filter contacts"
        data-testid="contacts-filter-form"
        className="max-w-sm"
        onSubmit={(e) => e.preventDefault()}
      >
        <FormField
          id="contacts-filter"
          label={
            <span className="inline-flex items-center gap-1.5">
              <Search aria-hidden="true" className="h-3.5 w-3.5" />
              Filter contacts
            </span>
          }
        >
          <Input
            type="search"
            placeholder="Filter contacts by name..."
            value={searchFilter}
            onChange={(e) => setSearchFilter(e.target.value)}
          />
        </FormField>
      </form>

      {/* Content */}
      <div data-testid="contacts-body">
        {contactsQuery.isLoading || contactsQuery.isPlaceholderData ? (
          <div
            role="status"
            aria-label="Loading contacts"
            aria-busy="true"
            data-testid="contacts-loading"
            className="grid grid-cols-[repeat(auto-fill,minmax(280px,1fr))] gap-4"
          >
            {Array.from({ length: 4 }).map((_, i) => (
              <ContactCardSkeleton key={i} />
            ))}
          </div>
        ) : contactsQuery.isError ? (
          <DataErrorState
            message="Couldn't load contacts."
            onRetry={() => contactsQuery.refetch()}
          />
        ) : contacts.length === 0 ? (
          <div className="flex flex-col items-center gap-2">
            <EmptyState
              icon={Users}
              title="No contacts yet"
              description="Add your first contact to get started."
            />
            <Button onClick={() => setDialogOpen(true)}>
              <UserPlus className="h-4 w-4" />
              Add Contact
            </Button>
          </div>
        ) : filteredContacts.length === 0 ? (
          <EmptyState icon={Search} title="No contacts match your search" />
        ) : (
          <div
            role="list"
            aria-label="Contacts"
            data-testid="contacts-grid"
            className="grid grid-cols-[repeat(auto-fill,minmax(280px,1fr))] gap-4"
          >
            {filteredContacts.map((contact) => {
              const hasContactDetails =
                Boolean(contact.email) ||
                Boolean(contact.phone) ||
                Boolean(contact.notes);

              return (
                <Card key={contact.id} role="listitem">
                  <CardHeader>
                    <CardTitle className="text-lg">{contact.name}</CardTitle>
                  </CardHeader>
                  {hasContactDetails && (
                    <CardContent>
                      <KVList
                        aria-label={`${contact.name} contact details`}
                        data-testid={`contact-card-details-${contact.id}`}
                        className="gap-2"
                      >
                        {contact.email && (
                          <KV
                            label={
                              <span className="inline-flex items-center gap-1.5">
                                <Mail className="h-3.5 w-3.5 shrink-0" />
                                Email
                              </span>
                            }
                            value={
                              <span className="block truncate">
                                {contact.email}
                              </span>
                            }
                            className="grid-cols-[auto_minmax(0,1fr)] gap-2 py-0"
                            valueClassName="text-left text-muted-foreground"
                          />
                        )}
                        {contact.phone && (
                          <KV
                            label={
                              <span className="inline-flex items-center gap-1.5">
                                <Phone className="h-3.5 w-3.5 shrink-0" />
                                Phone
                              </span>
                            }
                            value={
                              <span
                                className="block truncate"
                                title={contact.phone}
                              >
                                {contact.phone}
                              </span>
                            }
                            className="grid-cols-[auto_minmax(0,1fr)] gap-2 py-0"
                            valueClassName="text-left text-muted-foreground"
                          />
                        )}
                        {contact.notes && (
                          <KV
                            label="Notes"
                            value={
                              <span className="line-clamp-2">
                                {contact.notes}
                              </span>
                            }
                            className="grid-cols-[auto_minmax(0,1fr)] gap-2 py-0"
                            valueClassName="text-left text-muted-foreground"
                          />
                        )}
                      </KVList>
                    </CardContent>
                  )}
                  <CardFooter>
                    <Link
                      to={`/contacts/${contact.id}`}
                      aria-label={`View details for ${contact.name}`}
                      className={buttonVariants({
                        variant: "outline",
                        size: "sm",
                      })}
                    >
                      View Details
                    </Link>
                  </CardFooter>
                </Card>
              );
            })}
          </div>
        )}
      </div>

      {/* Pagination (hidden when filtering) */}
      {showPagination && (
        <nav
          aria-label="Contacts pagination"
          data-testid="contacts-pagination"
          aria-busy={contactsQuery.isFetching}
          className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between"
        >
          <p
            role="status"
            data-testid="contacts-pagination-status"
            className="text-sm text-muted-foreground"
          >
            Showing {paginationStart}&ndash;{paginationEnd} of {paginationTotal}{" "}
            contacts
          </p>
          <div
            role="group"
            aria-label="Contacts pagination actions"
            className="flex flex-wrap gap-2"
          >
            <Button
              variant="outline"
              size="sm"
              disabled={contactsQuery.isFetching || !hasPrevPage}
              onClick={() => setPage((p) => p - 1)}
            >
              Previous
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={contactsQuery.isFetching || !hasNextPage}
              onClick={() => setPage((p) => p + 1)}
            >
              Next
            </Button>
          </div>
        </nav>
      )}
    </PageShell>
  );
}

export default Contacts;
