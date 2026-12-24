import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { InvitationRole, LibraryMembershipRole } from "@lit-ledger/domain";
import { MailPlus, ShieldCheck, UserPlus, Users } from "lucide-react";

import DataErrorState from "@/components/DataErrorState";
import EmptyState from "@/components/EmptyState";
import PageShell from "@/components/page-shell";
import { Badge } from "@/components/ui/badge";
import { Banner } from "@/components/ui/banner";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormField } from "@/components/ui/form-field";
import { Input } from "@/components/ui/input";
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
import {
  createMemberReport,
  getLibraries,
  getLibraryMembershipCandidates,
  getLibraryMemberships,
  upsertLibraryMembership,
} from "@/lib/api";
import { createInvitation, getAuthStatus } from "@/lib/auth-api";
import { useAuth } from "@/lib/auth-context";

const editableRoles: LibraryMembershipRole[] = [
  "library_admin",
  "contributor",
  "reader",
  "revoked",
];

const grantRoles = editableRoles.filter((role) => role !== "revoked");

const inviteRoles: InvitationRole[] = [
  "library_admin",
  "contributor",
  "reader",
];

// Mutations have no query signal to reuse; a never-aborted controller's
// signal keeps the contract-client transport identical to queries.
const mutationSignal = new AbortController().signal;

interface CreatedInviteTokenState {
  token: string;
  libraryScope: string;
}

interface MemberReportTarget {
  userId: number;
  displayName: string;
}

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

function InvitationLink({ token }: { token: string }) {
  const [copyStatus, setCopyStatus] = useState("");
  const link = new URL("/invite", window.location.origin);
  link.hash = new URLSearchParams({ token }).toString();

  async function copyLink() {
    try {
      await navigator.clipboard.writeText(link.href);
      setCopyStatus("Invitation link copied.");
    } catch {
      setCopyStatus("Select and copy the invitation link manually.");
    }
  }

  return (
    <div className="mt-3 space-y-2">
      <FormField id="membership-invite-link" label="Invitation link">
        <Input value={link.href} readOnly />
      </FormField>
      <Button type="button" variant="outline" onClick={() => void copyLink()}>
        Copy invitation link
      </Button>
      <div role="status" className="text-sm text-muted-foreground">
        {copyStatus}
      </div>
    </div>
  );
}

function Memberships() {
  const auth = useAuth();
  const queryClient = useQueryClient();
  const [selectedLibraryId, setSelectedLibraryId] = useState<number | null>(
    null,
  );
  const [draftRoles, setDraftRoles] = useState<
    Record<number, LibraryMembershipRole>
  >({});
  const [inviteEmail, setInviteEmail] = useState("");
  const [inviteRole, setInviteRole] = useState<InvitationRole>("reader");
  const [requireOidc, setRequireOidc] = useState(true);
  const [createdInviteToken, setCreatedInviteToken] =
    useState<CreatedInviteTokenState | null>(null);
  const [existingUserId, setExistingUserId] = useState("");
  const [existingUserRole, setExistingUserRole] =
    useState<LibraryMembershipRole>("reader");
  const [candidateQuery, setCandidateQuery] = useState("");
  const [selectedCandidateName, setSelectedCandidateName] = useState("");
  const [reportTarget, setReportTarget] = useState<MemberReportTarget | null>(
    null,
  );
  const [reportReason, setReportReason] = useState("");
  const [reportedMemberName, setReportedMemberName] = useState("");

  const librariesQuery = useQuery({
    queryKey: ["libraries", { limit: 100 }],
    queryFn: () => getLibraries({ limit: 100 }),
  });

  const libraries = librariesQuery.data?.data ?? [];
  const authStatus = useQuery({
    queryKey: ["auth", "status"],
    queryFn: () => getAuthStatus(),
    retry: false,
    staleTime: 0,
  });
  const inviteOptionsReady = authStatus.isSuccess && !authStatus.isFetching;
  const oidcEnabled = authStatus.data?.oidcEnabled === true;
  const manageableLibraries = libraries.filter(
    (library) =>
      auth.isInstanceAdmin ||
      auth.principal?.libraryRoles[String(library.id)] === "library_admin",
  );

  const selectedLibrary =
    manageableLibraries.find((library) => library.id === selectedLibraryId) ??
    manageableLibraries[0] ??
    null;
  const membershipLibraryId = selectedLibrary?.id;

  const membershipsQuery = useQuery({
    queryKey: ["library-memberships", membershipLibraryId],
    queryFn: () =>
      getLibraryMemberships({ libraryId: membershipLibraryId ?? 0 }),
    enabled: membershipLibraryId !== undefined,
  });

  const memberships = membershipsQuery.data?.data ?? [];

  const trimmedCandidateQuery = candidateQuery.trim();
  const candidatesQuery = useQuery({
    queryKey: [
      "library-membership-candidates",
      membershipLibraryId,
      trimmedCandidateQuery,
    ],
    queryFn: () =>
      getLibraryMembershipCandidates({
        libraryId: membershipLibraryId ?? 0,
        query: trimmedCandidateQuery,
        limit: 10,
      }),
    enabled:
      membershipLibraryId !== undefined && trimmedCandidateQuery.length >= 2,
  });
  const membershipCandidates = candidatesQuery.data?.data ?? [];
  const candidateStatusText =
    trimmedCandidateQuery.length < 2
      ? ""
      : candidatesQuery.isLoading
        ? "Searching"
        : candidatesQuery.isError
          ? ""
          : membershipCandidates.length === 0
            ? "No users found"
            : `${membershipCandidates.length} ${
                membershipCandidates.length === 1 ? "user" : "users"
              } found`;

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

  const createInviteMutation = useMutation({
    mutationFn: (variables: {
      targetEmail: string;
      libraryScope: string;
      role: InvitationRole;
      requireOidc?: boolean;
    }) => createInvitation(variables),
    onSuccess: (result, variables) => {
      setCreatedInviteToken({
        token: result.invitationToken,
        libraryScope: variables.libraryScope,
      });
      setInviteEmail("");
    },
  });

  const addExistingMutation = useMutation({
    mutationFn: upsertLibraryMembership,
    onSuccess: (_result, variables) => {
      setExistingUserId("");
      setCandidateQuery("");
      setSelectedCandidateName("");
      void queryClient.invalidateQueries({
        queryKey: ["library-memberships", variables.libraryId],
      });
      queryClient.removeQueries({
        queryKey: ["library-membership-candidates"],
      });
    },
  });

  const createMemberReportMutation = useMutation({
    mutationFn: (variables: {
      libraryId: number;
      userId: number;
      displayName: string;
      reason: string;
    }) =>
      createMemberReport(
        {
          libraryId: variables.libraryId,
          userId: variables.userId,
          reason: variables.reason,
        },
        mutationSignal,
      ),
    onSuccess: (_result, variables) => {
      // The success banner names the completed request's subject.
      setReportedMemberName(variables.displayName);
      // Clear the draft only if it is still the completed request's
      // target and library: a newer draft (another member, or another
      // library after a switch) stays untouched by the older request.
      if (
        reportTarget?.userId === variables.userId &&
        selectedLibrary?.id === variables.libraryId
      ) {
        setReportTarget(null);
        setReportReason("");
      }
    },
  });

  const trimmedReportReason = reportReason.trim();

  const canCreateInvitationsForSelectedLibrary =
    selectedLibrary !== null &&
    (auth.isInstanceAdmin ||
      auth.principal?.libraryRoles?.[String(selectedLibrary.id)] ===
        "library_admin");
  const existingUserNumericId = Number(existingUserId);
  const canSubmitExistingUser =
    /^\d+$/.test(existingUserId) &&
    Number.isSafeInteger(existingUserNumericId) &&
    existingUserNumericId > 0;
  const trimmedInviteEmail = inviteEmail.trim();
  const selectedLibraryScope =
    selectedLibrary === null ? null : `library:${selectedLibrary.id}`;
  const isMembershipWorkflowPending =
    updateMembershipMutation.isPending ||
    createInviteMutation.isPending ||
    addExistingMutation.isPending;
  const visibleInviteToken =
    selectedLibraryScope !== null &&
    createdInviteToken?.libraryScope === selectedLibraryScope
      ? createdInviteToken.token
      : null;

  return (
    <PageShell
      kind="memberships"
      data-testid="memberships-root"
      eyebrow="Library admin"
      title="Memberships"
      description="Review library memberships and roles before changing access."
    >
      {librariesQuery.isLoading || auth.status === "loading" ? (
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
      ) : manageableLibraries.length === 0 ? (
        <EmptyState
          icon={ShieldCheck}
          title="No membership administration"
          description="Libraries where you can manage members will appear here."
        />
      ) : (
        <div className="space-y-4" data-testid="memberships-body">
          <FormField id="managed-library" label="Managed library">
            <Select
              value={selectedLibrary?.id.toString() ?? ""}
              onChange={(event) => {
                setSelectedLibraryId(Number(event.target.value));
                setCreatedInviteToken(null);
                setExistingUserId("");
                setCandidateQuery("");
                setSelectedCandidateName("");
                setInviteEmail("");
                setDraftRoles({});
                setReportTarget(null);
                setReportReason("");
                setReportedMemberName("");
                updateMembershipMutation.reset();
                createInviteMutation.reset();
                addExistingMutation.reset();
                createMemberReportMutation.reset();
              }}
              disabled={isMembershipWorkflowPending}
            >
              {manageableLibraries.map((library) => (
                <option key={library.id} value={library.id}>
                  {library.name}
                </option>
              ))}
            </Select>
          </FormField>

          {selectedLibrary !== null && (
            <section
              aria-labelledby="membership-add-existing-heading"
              data-testid="membership-add-existing-panel"
              className="rounded-md border border-border bg-card p-4 shadow-[var(--shadow-1)]"
            >
              <div className="mb-4 flex items-center gap-2">
                <UserPlus
                  aria-hidden="true"
                  className="size-4 text-muted-foreground"
                />
                <h2
                  id="membership-add-existing-heading"
                  className="text-base font-semibold text-foreground"
                >
                  Add existing user
                </h2>
              </div>
              <form
                className="space-y-3"
                onSubmit={(event) => {
                  event.preventDefault();
                  if (!canSubmitExistingUser) {
                    return;
                  }
                  addExistingMutation.mutate({
                    libraryId: selectedLibrary.id,
                    userId: existingUserNumericId,
                    role: existingUserRole,
                  });
                }}
              >
                <FormField
                  id="membership-existing-user-search"
                  label="Find user"
                >
                  <Input
                    id="membership-existing-user-search"
                    type="search"
                    value={candidateQuery}
                    onChange={(event) => {
                      setCandidateQuery(event.target.value);
                      setExistingUserId("");
                      setSelectedCandidateName("");
                      addExistingMutation.reset();
                    }}
                    disabled={addExistingMutation.isPending}
                  />
                </FormField>
                <div
                  data-testid="membership-candidate-results"
                  className={
                    trimmedCandidateQuery.length >= 2
                      ? "rounded-md border border-border bg-background p-2"
                      : "sr-only"
                  }
                >
                  <div
                    role="status"
                    aria-atomic="true"
                    data-testid="membership-candidate-status"
                    className={
                      candidateStatusText === ""
                        ? "sr-only"
                        : "px-2 py-1 text-sm text-muted-foreground"
                    }
                  >
                    {candidateStatusText}
                  </div>
                  {trimmedCandidateQuery.length >= 2 &&
                    (candidatesQuery.isError ? (
                      <Banner tone="error" title="User search failed">
                        {candidatesQuery.error instanceof Error
                          ? candidatesQuery.error.message
                          : "Couldn't search users."}
                      </Banner>
                    ) : !candidatesQuery.isLoading &&
                      membershipCandidates.length > 0 ? (
                      <ul className="divide-y divide-border">
                        {membershipCandidates.map((candidate) => (
                          <li
                            key={candidate.userId}
                            className="flex flex-col gap-2 py-2 sm:flex-row sm:items-center sm:justify-between"
                          >
                            <div className="min-w-0">
                              <div className="truncate text-sm font-medium text-foreground">
                                {candidate.userDisplayName}
                              </div>
                              <div className="truncate text-xs text-muted-foreground">
                                {candidate.userEmail ?? "No email"} - user{" "}
                                {candidate.userId}
                              </div>
                            </div>
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              disabled={addExistingMutation.isPending}
                              onClick={() => {
                                setExistingUserId(String(candidate.userId));
                                setSelectedCandidateName(
                                  candidate.userDisplayName,
                                );
                                addExistingMutation.reset();
                              }}
                              aria-label={`Use ${candidate.userDisplayName} (user ${candidate.userId})`}
                            >
                              Use
                            </Button>
                          </li>
                        ))}
                      </ul>
                    ) : null)}
                </div>
                {selectedCandidateName !== "" && (
                  <Banner tone="info" title="Selected user">
                    {selectedCandidateName}
                  </Banner>
                )}
                <div className="grid gap-3 md:grid-cols-[12rem_12rem_auto]">
                  <FormField id="membership-existing-user-id" label="User ID">
                    <Input
                      id="membership-existing-user-id"
                      type="number"
                      min={1}
                      step={1}
                      inputMode="numeric"
                      value={existingUserId}
                      onChange={(event) => {
                        setExistingUserId(event.target.value);
                        setSelectedCandidateName("");
                        addExistingMutation.reset();
                      }}
                      required
                      disabled={addExistingMutation.isPending}
                    />
                  </FormField>
                  <FormField id="membership-existing-role" label="Role">
                    <Select
                      id="membership-existing-role"
                      value={existingUserRole}
                      onChange={(event) => {
                        setExistingUserRole(
                          event.target.value as LibraryMembershipRole,
                        );
                        addExistingMutation.reset();
                      }}
                      disabled={addExistingMutation.isPending}
                    >
                      {grantRoles.map((role) => (
                        <option key={role} value={role}>
                          {roleLabel(role)}
                        </option>
                      ))}
                    </Select>
                  </FormField>
                  <div className="flex items-end">
                    <Button
                      type="submit"
                      disabled={
                        addExistingMutation.isPending || !canSubmitExistingUser
                      }
                    >
                      {addExistingMutation.isPending ? "Adding" : "Add"}
                    </Button>
                  </div>
                </div>
              </form>
              {addExistingMutation.isError && (
                <Banner tone="error" title="Couldn't add user" className="mt-3">
                  {addExistingMutation.error instanceof Error
                    ? addExistingMutation.error.message
                    : "The user could not be added to this library."}
                </Banner>
              )}
            </section>
          )}

          {canCreateInvitationsForSelectedLibrary && (
            <section
              aria-labelledby="membership-invite-heading"
              data-testid="membership-invite-panel"
              className="rounded-md border border-border bg-card p-4 shadow-[var(--shadow-1)]"
            >
              <div className="mb-4 flex items-center gap-2">
                <MailPlus
                  aria-hidden="true"
                  className="size-4 text-muted-foreground"
                />
                <h2
                  id="membership-invite-heading"
                  className="text-base font-semibold text-foreground"
                >
                  Invite member
                </h2>
              </div>
              <form
                className="grid gap-3 md:grid-cols-[minmax(0,1fr)_12rem_auto]"
                onSubmit={(event) => {
                  event.preventDefault();
                  if (
                    !inviteOptionsReady ||
                    trimmedInviteEmail === "" ||
                    selectedLibraryScope === null
                  ) {
                    return;
                  }
                  createInviteMutation.mutate({
                    targetEmail: trimmedInviteEmail,
                    libraryScope: selectedLibraryScope,
                    role: inviteRole,
                    ...(oidcEnabled && requireOidc
                      ? { requireOidc: true }
                      : {}),
                  });
                }}
              >
                <FormField id="membership-invite-email" label="Email">
                  <Input
                    id="membership-invite-email"
                    type="email"
                    value={inviteEmail}
                    onChange={(event) => {
                      setInviteEmail(event.target.value);
                      setCreatedInviteToken(null);
                      createInviteMutation.reset();
                    }}
                    required
                    disabled={createInviteMutation.isPending}
                  />
                </FormField>
                <FormField id="membership-invite-role" label="Role">
                  <Select
                    id="membership-invite-role"
                    value={inviteRole}
                    onChange={(event) => {
                      setInviteRole(event.target.value as InvitationRole);
                      setCreatedInviteToken(null);
                      createInviteMutation.reset();
                    }}
                    disabled={createInviteMutation.isPending}
                  >
                    {inviteRoles.map((role) => (
                      <option key={role} value={role}>
                        {roleLabel(role)}
                      </option>
                    ))}
                  </Select>
                </FormField>
                <div className="flex items-end">
                  <Button
                    type="submit"
                    disabled={
                      !inviteOptionsReady ||
                      createInviteMutation.isPending ||
                      trimmedInviteEmail === ""
                    }
                  >
                    {createInviteMutation.isPending ? "Creating" : "Create"}
                  </Button>
                </div>
                {oidcEnabled && (
                  <div className="flex items-center gap-2 md:col-span-3">
                    <Checkbox
                      id="membership-invite-require-oidc"
                      checked={requireOidc}
                      onCheckedChange={(checked) => {
                        setRequireOidc(checked === true);
                        setCreatedInviteToken(null);
                        createInviteMutation.reset();
                      }}
                      disabled={createInviteMutation.isPending}
                    />
                    <label
                      htmlFor="membership-invite-require-oidc"
                      className="text-sm"
                    >
                      Require single sign-on with this email address
                    </label>
                  </div>
                )}
              </form>
              {authStatus.isError && (
                <Banner
                  tone="error"
                  title="Couldn't load invitation sign-in options"
                  className="mt-3"
                >
                  <Button
                    type="button"
                    variant="outline"
                    disabled={authStatus.isFetching}
                    onClick={() => void authStatus.refetch()}
                  >
                    Try again
                  </Button>
                </Banner>
              )}
              {createInviteMutation.isError && (
                <Banner tone="error" title="Invitation failed" className="mt-3">
                  {createInviteMutation.error instanceof Error
                    ? createInviteMutation.error.message
                    : "Couldn't create invitation."}
                </Banner>
              )}
              {visibleInviteToken && (
                <>
                  <FormField
                    id="membership-invite-token"
                    label="Invitation token"
                    className="mt-3"
                  >
                    <Input
                      value={visibleInviteToken}
                      readOnly
                      data-testid="membership-invite-token"
                    />
                  </FormField>
                  <InvitationLink
                    key={visibleInviteToken}
                    token={visibleInviteToken}
                  />
                </>
              )}
            </section>
          )}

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
                        <div className="flex justify-end gap-2">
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
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            disabled={createMemberReportMutation.isPending}
                            onClick={() => {
                              setReportTarget({
                                userId: membership.userId,
                                displayName: membership.userDisplayName,
                              });
                              setReportReason("");
                              setReportedMemberName("");
                              createMemberReportMutation.reset();
                            }}
                            data-testid={`membership-report-${membership.userId}`}
                            aria-label={`Report ${membership.userDisplayName} (user ${membership.userId}) to library admins`}
                          >
                            Report
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          )}

          {reportedMemberName !== "" && (
            <Banner
              tone="info"
              title="Report sent"
              data-testid="member-report-success"
            >
              {reportedMemberName} was reported to the library admins for
              review.
            </Banner>
          )}
        </div>
      )}

      <Dialog
        open={reportTarget !== null}
        onOpenChange={(open) => {
          if (!open) {
            setReportTarget(null);
            setReportReason("");
            createMemberReportMutation.reset();
          }
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Report to library admins</DialogTitle>
            <DialogDescription>
              {reportTarget
                ? `Tell the ${selectedLibrary?.name ?? "library"} admins why ${reportTarget.displayName} should be reviewed.`
                : "Tell the library admins what happened."}
            </DialogDescription>
          </DialogHeader>
          <FormField id="member-report-reason" label="Reason" required>
            <Textarea
              id="member-report-reason"
              value={reportReason}
              onChange={(event) => {
                setReportReason(event.target.value);
                createMemberReportMutation.reset();
              }}
              disabled={createMemberReportMutation.isPending}
              placeholder="What happened?"
            />
          </FormField>
          {createMemberReportMutation.isError && (
            <Banner tone="error" title="Couldn't send report">
              {createMemberReportMutation.error instanceof Error
                ? createMemberReportMutation.error.message
                : "The report could not be sent."}
            </Banner>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={createMemberReportMutation.isPending}
              onClick={() => {
                setReportTarget(null);
                setReportReason("");
                createMemberReportMutation.reset();
              }}
            >
              Cancel
            </Button>
            <Button
              type="button"
              disabled={
                createMemberReportMutation.isPending ||
                trimmedReportReason === ""
              }
              onClick={() => {
                if (reportTarget === null || trimmedReportReason === "") {
                  return;
                }
                createMemberReportMutation.mutate({
                  libraryId: selectedLibrary?.id ?? 0,
                  userId: reportTarget.userId,
                  displayName: reportTarget.displayName,
                  reason: trimmedReportReason,
                });
              }}
              data-testid="member-report-send"
            >
              {createMemberReportMutation.isPending ? "Sending" : "Send report"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </PageShell>
  );
}

export default Memberships;
