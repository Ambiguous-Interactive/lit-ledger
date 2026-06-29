import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { LibraryMembershipRole } from "@lit-ledger/domain";
import { ShieldCheck, Users } from "lucide-react";

import DataErrorState from "@/components/DataErrorState";
import EmptyState from "@/components/EmptyState";
import PageShell from "@/components/page-shell";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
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
import {
  getLibraries,
  getLibraryMemberships,
  upsertLibraryMembership,
} from "@/lib/api";

const editableRoles: LibraryMembershipRole[] = [
  "library_admin",
  "contributor",
  "reader",
  "revoked",
];

function roleLabel(role: string): string {
  switch (role) {
    case "library_admin":
      return "Library admin";
    case "contributor":
      return "Contributor";
    case "reader":
      return "Reader";
    case "revoked":
      return "Revoked";
    default:
      return role;
  }
}

function statusLabel(status: string): string {
  return status.charAt(0).toUpperCase() + status.slice(1);
}

function MembershipsLoading() {
  return (
    <div
      role="status"
      aria-label="Loading memberships"
      aria-busy="true"
      data-testid="memberships-loading"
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

function Memberships() {
  const queryClient = useQueryClient();
  const [selectedLibraryId, setSelectedLibraryId] = useState<number | null>(
    null,
  );
  const [draftRoles, setDraftRoles] = useState<
    Record<number, LibraryMembershipRole>
  >({});

  const librariesQuery = useQuery({
    queryKey: ["libraries", { limit: 100 }],
    queryFn: () => getLibraries({ limit: 100 }),
  });

  const libraries = librariesQuery.data?.data ?? [];

  const selectedLibrary =
    libraries.find((library) => library.id === selectedLibraryId) ??
    libraries[0] ??
    null;
  const membershipLibraryId = selectedLibrary?.id;

  const membershipsQuery = useQuery({
    queryKey: ["library-memberships", membershipLibraryId],
    queryFn: () =>
      getLibraryMemberships({ libraryId: membershipLibraryId ?? 0 }),
    enabled: membershipLibraryId !== undefined,
  });

  const memberships = membershipsQuery.data?.data ?? [];

  const updateMembershipMutation = useMutation({
    mutationFn: upsertLibraryMembership,
    onSuccess: (_result, variables) => {
      setDraftRoles((current) => {
        const next = { ...current };
        delete next[variables.userId];
        return next;
      });
      void queryClient.invalidateQueries({
        queryKey: ["library-memberships", variables.libraryId],
      });
    },
  });

  return (
    <PageShell
      kind="memberships"
      data-testid="memberships-root"
      eyebrow="Library admin"
      title="Memberships"
      description="Review library memberships and roles before changing access."
    >
      {librariesQuery.isLoading ? (
        <MembershipsLoading />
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
      ) : (
        <div className="space-y-4" data-testid="memberships-body">
          <FormField id="managed-library" label="Managed library">
            <Select
              value={selectedLibrary?.id.toString() ?? ""}
              onChange={(event) =>
                setSelectedLibraryId(Number(event.target.value))
              }
            >
              {libraries.map((library) => (
                <option key={library.id} value={library.id}>
                  {library.name}
                </option>
              ))}
            </Select>
          </FormField>

          {membershipsQuery.isLoading || selectedLibrary === null ? (
            <MembershipsLoading />
          ) : membershipsQuery.isError ? (
            <DataErrorState
              message="Couldn't load memberships."
              onRetry={() => membershipsQuery.refetch()}
            />
          ) : memberships.length === 0 ? (
            <EmptyState
              icon={Users}
              title="No memberships yet"
              description="Members added to this library will appear here."
            />
          ) : (
            <Table
              aria-label={`Memberships for ${selectedLibrary.name}`}
              data-testid="memberships-table"
            >
              <TableHeader>
                <TableRow>
                  <TableHead>Member</TableHead>
                  <TableHead>Email</TableHead>
                  <TableHead>Current role</TableHead>
                  <TableHead>Change role</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead>Updated</TableHead>
                  <TableHead className="text-right">Actions</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {memberships.map((membership) => {
                  const draftRole =
                    draftRoles[membership.userId] ?? membership.role;
                  const changed = draftRole !== membership.role;
                  const pendingVariables = updateMembershipMutation.variables;
                  const isSaving =
                    updateMembershipMutation.isPending &&
                    pendingVariables?.userId === membership.userId;

                  return (
                    <TableRow key={membership.userId}>
                      <TableCell className="font-medium">
                        {membership.userDisplayName}
                      </TableCell>
                      <TableCell>
                        {membership.userEmail ?? (
                          <span className="text-muted-foreground">
                            No email
                          </span>
                        )}
                      </TableCell>
                      <TableCell>
                        <Badge variant="secondary">
                          {roleLabel(membership.role)}
                        </Badge>
                      </TableCell>
                      <TableCell>
                        <Select
                          aria-label={`Role for ${membership.userDisplayName} (user ${membership.userId})`}
                          value={draftRole}
                          onChange={(event) =>
                            setDraftRoles((current) => ({
                              ...current,
                              [membership.userId]: event.target
                                .value as LibraryMembershipRole,
                            }))
                          }
                          className="min-w-40"
                          disabled={isSaving}
                        >
                          {editableRoles.map((role) => (
                            <option key={role} value={role}>
                              {roleLabel(role)}
                            </option>
                          ))}
                        </Select>
                      </TableCell>
                      <TableCell>
                        {statusLabel(membership.userStatus)}
                      </TableCell>
                      <TableCell>
                        {new Date(membership.updatedAt).toLocaleDateString()}
                      </TableCell>
                      <TableCell className="text-right">
                        <Button
                          type="button"
                          size="sm"
                          onClick={() =>
                            updateMembershipMutation.mutate({
                              libraryId: membership.libraryId,
                              userId: membership.userId,
                              role: draftRole,
                            })
                          }
                          disabled={!changed || isSaving}
                          aria-label={`Save role for ${membership.userDisplayName} (user ${membership.userId})`}
                        >
                          {isSaving ? "Saving" : "Save"}
                        </Button>
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          )}
        </div>
      )}
    </PageShell>
  );
}

export default Memberships;
