import { useState } from "react";
import { Link } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { UserPlus, Users, Mail, Phone, Search } from "lucide-react";
import { Button, buttonVariants } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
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

  const isFiltering = searchFilter.trim().length > 0;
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
  const total = contactsQuery.data?.meta.total ?? 0;
  const hasNextPage = offset + PAGE_LIMIT < total;
  const hasPrevPage = page > 0;

  const filteredContacts = contacts.filter((contact) =>
    contact.name.toLowerCase().includes(searchFilter.toLowerCase()),
  );

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <h1 className="text-3xl font-bold text-foreground">Contacts</h1>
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
              <div className="space-y-2">
                <label htmlFor="name" className="text-sm font-medium">
                  Name <span className="text-destructive">*</span>
                </label>
                <Input
                  id="name"
                  placeholder="Full name"
                  required
                  value={formData.name}
                  onChange={(e) =>
                    setFormData((prev) => ({ ...prev, name: e.target.value }))
                  }
                />
              </div>
              <div className="space-y-2">
                <label htmlFor="email" className="text-sm font-medium">
                  Email
                </label>
                <Input
                  id="email"
                  type="email"
                  placeholder="email@example.com"
                  value={formData.email}
                  onChange={(e) =>
                    setFormData((prev) => ({ ...prev, email: e.target.value }))
                  }
                />
              </div>
              <div className="space-y-2">
                <label htmlFor="phone" className="text-sm font-medium">
                  Phone
                </label>
                <Input
                  id="phone"
                  type="tel"
                  placeholder="(555) 123-4567"
                  value={formData.phone}
                  onChange={(e) =>
                    setFormData((prev) => ({ ...prev, phone: e.target.value }))
                  }
                />
              </div>
              <div className="space-y-2">
                <label htmlFor="address" className="text-sm font-medium">
                  Address
                </label>
                <Input
                  id="address"
                  placeholder="Street address"
                  value={formData.address}
                  onChange={(e) =>
                    setFormData((prev) => ({
                      ...prev,
                      address: e.target.value,
                    }))
                  }
                />
              </div>
              <div className="space-y-2">
                <label htmlFor="notes" className="text-sm font-medium">
                  Notes
                </label>
                <Textarea
                  id="notes"
                  placeholder="Any additional notes..."
                  value={formData.notes}
                  onChange={(e) =>
                    setFormData((prev) => ({ ...prev, notes: e.target.value }))
                  }
                />
              </div>
              {createMutation.isError && (
                <p className="text-sm text-destructive">
                  Failed to create contact. Please try again.
                </p>
              )}
              <DialogFooter>
                <Button type="submit" disabled={createMutation.isPending}>
                  {createMutation.isPending ? "Adding..." : "Add Contact"}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>
      </div>

      {/* Search */}
      <div className="relative max-w-sm">
        <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          placeholder="Filter contacts by name..."
          className="pl-9"
          value={searchFilter}
          onChange={(e) => setSearchFilter(e.target.value)}
        />
      </div>

      {/* Content */}
      {contactsQuery.isLoading ? (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(280px,1fr))] gap-4">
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
        <div className="grid grid-cols-[repeat(auto-fill,minmax(280px,1fr))] gap-4">
          {filteredContacts.map((contact) => (
            <Card key={contact.id}>
              <CardHeader>
                <CardTitle className="text-lg">{contact.name}</CardTitle>
              </CardHeader>
              <CardContent className="space-y-1.5">
                {contact.email && (
                  <div className="flex items-center gap-2 text-sm text-muted-foreground">
                    <Mail className="h-3.5 w-3.5 shrink-0" />
                    <span className="truncate">{contact.email}</span>
                  </div>
                )}
                {contact.phone && (
                  <div className="flex items-center gap-2 text-sm text-muted-foreground">
                    <Phone className="h-3.5 w-3.5 shrink-0" />
                    <span>{contact.phone}</span>
                  </div>
                )}
                {contact.notes && (
                  <p className="line-clamp-2 text-sm text-muted-foreground">
                    {contact.notes}
                  </p>
                )}
              </CardContent>
              <CardFooter>
                <Link
                  to={`/contacts/${contact.id}`}
                  className={buttonVariants({ variant: "outline", size: "sm" })}
                >
                  View Details
                </Link>
              </CardFooter>
            </Card>
          ))}
        </div>
      )}

      {/* Pagination (hidden when filtering) */}
      {!contactsQuery.isLoading && !isFiltering && total > PAGE_LIMIT && (
        <div className="flex items-center justify-between">
          <p className="text-sm text-muted-foreground">
            Showing {offset + 1}&ndash;{Math.min(offset + PAGE_LIMIT, total)} of{" "}
            {total} contacts
          </p>
          <div className="flex gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={!hasPrevPage}
              onClick={() => setPage((p) => p - 1)}
            >
              Previous
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={!hasNextPage}
              onClick={() => setPage((p) => p + 1)}
            >
              Next
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}

export default Contacts;
