import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  issueOPDSCredential,
  listLibraries,
  listOPDSCredentials,
  revokeOPDSCredential,
} from "@lit-ledger/api-client";
import type {
  IssuedOPDSCredential,
  LibraryPayload,
  OPDSCredential,
} from "@lit-ledger/domain";
import DataErrorState from "@/components/DataErrorState";
import PageShell from "@/components/page-shell";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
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
import { sessionAPIOptions } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";

const pageSize = 20;

async function loadLibraries(signal: AbortSignal): Promise<LibraryPayload[]> {
  const libraries: LibraryPayload[] = [];
  for (;;) {
    const response = await listLibraries(
      { limit: 1000, offset: libraries.length },
      sessionAPIOptions(signal),
    );
    libraries.push(...response.data);
    if (response.data.length === 0 || libraries.length >= response.meta.total)
      return libraries;
  }
}

function ReadingDeviceManager({
  scope,
}: {
  scope: { id: number; signal: AbortSignal };
}) {
  const queryClient = useQueryClient();
  const credentialKey = ["opds-credentials", scope.id] as const;
  const [offset, setOffset] = useState(0);
  const librariesQuery = useQuery({
    queryKey: ["opds-credential-libraries", scope.id],
    queryFn: ({ signal }) =>
      loadLibraries(AbortSignal.any([signal, scope.signal])),
  });
  const credentialsQuery = useQuery({
    queryKey: [...credentialKey, offset],
    queryFn: ({ signal }) =>
      listOPDSCredentials(
        { limit: pageSize, offset },
        sessionAPIOptions(AbortSignal.any([signal, scope.signal])),
      ),
    staleTime: 0,
  });
  const [libraryId, setLibraryId] = useState("");
  const [label, setLabel] = useState("");
  const [progressSync, setProgressSync] = useState(false);
  const [issued, setIssued] = useState<IssuedOPDSCredential>();
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState<{ text: string; error?: boolean }>();
  const [revokeTarget, setRevokeTarget] = useState<OPDSCredential>();
  const revokeTrigger = useRef<HTMLButtonElement>(null);
  const cancelRevoke = useRef<HTMLButtonElement>(null);
  const nameField = useRef<HTMLInputElement>(null);
  const status = useRef<HTMLParagraphElement>(null);
  const lifetime = useRef<AbortController>(null);

  useLayoutEffect(() => {
    const controller = new AbortController();
    lifetime.current = controller;
    return () => controller.abort();
  }, []);
  useEffect(() => {
    if (message) status.current?.focus();
  }, [message]);
  useLayoutEffect(() => {
    if (revokeTarget) cancelRevoke.current?.focus();
  }, [revokeTarget]);

  const libraries = librariesQuery.data ?? [];
  const activeLibrary =
    librariesQuery.isSuccess &&
    libraries.some((library) => String(library.id) === libraryId);
  const credentials = credentialsQuery.data?.data ?? [];
  const total = credentialsQuery.data?.meta.total ?? 0;
  // The issued URL already ends in /opds and preserves the operator's origin spelling.
  const catalogUrl = issued
    ? (issued.catalogUrl ?? `${window.location.origin}/opds`)
    : "";

  async function run(
    operation: (signal: AbortSignal) => Promise<void>,
    waiting: string,
    error: string,
  ) {
    if (pending || !lifetime.current) return;
    const signal = AbortSignal.any([scope.signal, lifetime.current.signal]);
    if (signal.aborted) return;
    setMessage({ text: waiting });
    setPending(true);
    try {
      await operation(signal);
    } catch {
      if (!signal.aborted) setMessage({ text: error, error: true });
    } finally {
      if (!signal.aborted) {
        setPending(false);
        void queryClient.invalidateQueries({ queryKey: credentialKey });
      }
    }
  }

  function closeRevoke() {
    setRevokeTarget(undefined);
    revokeTrigger.current?.focus();
  }

  return (
    <>
      <Card>
        <CardHeader>
          <CardTitle>Create an OPDS credential</CardTitle>
        </CardHeader>
        <CardContent>
          {librariesQuery.isError ? (
            <DataErrorState
              message="Couldn't load your libraries."
              onRetry={() => librariesQuery.refetch()}
              compact
            />
          ) : librariesQuery.isPending ? (
            <p role="status">Loading libraries…</p>
          ) : libraries.length === 0 ? (
            <p>You need access to a library to connect a reading device.</p>
          ) : (
            <form
              className="grid max-w-xl gap-4"
              onSubmit={(event) => {
                event.preventDefault();
                if (!activeLibrary || !label.trim()) return;
                void run(
                  async (signal) => {
                    setIssued(undefined);
                    setOffset(0);
                    const { data } = await issueOPDSCredential(
                      {
                        libraryId: Number(libraryId),
                        label: label.trim(),
                        ...(progressSync ? { progressSync: true } : {}),
                      },
                      sessionAPIOptions(signal),
                    );
                    signal.throwIfAborted();
                    setIssued(data);
                    setLabel("");
                    setProgressSync(false);
                    setMessage({
                      text: "Credential created. Save the password now.",
                    });
                  },
                  "Creating credential…",
                  "Couldn't create the credential. Check the list before trying again.",
                );
              }}
            >
              <FormField id="opds-library" label="Library" required>
                <Select
                  value={libraryId}
                  onChange={(event) => setLibraryId(event.target.value)}
                  disabled={pending}
                >
                  <option value="">Choose a library</option>
                  {libraries.map((library) => (
                    <option key={library.id} value={library.id}>
                      {library.name}
                    </option>
                  ))}
                </Select>
              </FormField>
              <FormField id="opds-label" label="Credential name" required>
                <Input
                  ref={nameField}
                  autoComplete="off"
                  value={label}
                  maxLength={120}
                  onChange={(event) => setLabel(event.target.value)}
                  disabled={pending}
                  placeholder="KOReader"
                />
              </FormField>
              <label className="flex items-center gap-2 text-sm">
                <input
                  type="checkbox"
                  checked={progressSync}
                  onChange={(event) => setProgressSync(event.target.checked)}
                  disabled={pending}
                />
                Sync reading positions in KOReader
              </label>
              <Button
                type="submit"
                className="justify-self-start"
                disabled={pending || !activeLibrary || !label.trim()}
              >
                Create credential
              </Button>
            </form>
          )}
          {message && (
            <p
              ref={status}
              tabIndex={-1}
              role={message.error ? "alert" : "status"}
              className="mt-4 text-sm"
            >
              {message.text}
            </p>
          )}
          {issued && (
            <div className="mt-4 max-w-xl space-y-3">
              <p className="text-sm">
                Use Catalog URL to add the full EPUB catalog in KOReader. To
                browse curated collections, add Collections URL as a separate
                catalog with the same username and password.
              </p>
              <FormField id="opds-url" label="Catalog URL">
                <Input value={catalogUrl} readOnly />
              </FormField>
              <FormField
                id="opds-download-sync-url"
                label="KOReader download sync URL"
                description="Use this newest-first URL when you enable Sync catalog in KOReader."
              >
                <Input value={`${catalogUrl}?sort=recent`} readOnly />
              </FormField>
              <FormField id="opds-collections-url" label="Collections URL">
                <Input value={`${catalogUrl}/browse`} readOnly />
              </FormField>
              <FormField id="opds-username" label="OPDS username">
                <Input value={issued.username} readOnly />
              </FormField>
              <FormField id="opds-password" label="OPDS password">
                <Input value={issued.token} readOnly autoComplete="off" />
              </FormField>
              {issued.progressSync && (
                <>
                  <FormField
                    id="koreader-sync-url"
                    label="Progress sync server"
                  >
                    <Input value={`${catalogUrl}/kosync`} readOnly />
                  </FormField>
                  <p className="text-sm">
                    In KOReader’s Progress sync settings, use this custom server
                    and log in with the username and password above. Choose
                    Binary matching and download the same EPUB on both devices.
                  </p>
                </>
              )}
              <Button
                variant="outline"
                onClick={() => {
                  setIssued(undefined);
                  setMessage(undefined);
                  nameField.current?.focus();
                }}
              >
                Done
              </Button>
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Your OPDS credentials</CardTitle>
        </CardHeader>
        <CardContent>
          {credentialsQuery.isError ? (
            <DataErrorState
              message="Couldn't load your credentials."
              onRetry={() => credentialsQuery.refetch()}
              compact
            />
          ) : credentialsQuery.isPending ? (
            <p role="status">Loading credentials…</p>
          ) : credentials.length === 0 ? (
            <p>
              {offset === 0
                ? "No OPDS credentials yet."
                : "No credentials on this page."}
            </p>
          ) : (
            <ul role="list" className="divide-y divide-border">
              {credentials.map((credential) => (
                <li
                  key={credential.id}
                  className="flex flex-wrap items-center justify-between gap-2 py-2"
                >
                  <div className="min-w-0 break-words">
                    <p className="font-medium">{credential.label}</p>
                    <p className="text-sm text-muted-foreground">
                      {libraries.find(
                        (library) => library.id === credential.libraryId,
                      )?.name ?? `Library ${credential.libraryId}`}
                    </p>
                    <p className="break-all text-sm text-muted-foreground">
                      Credential ID {credential.id}
                    </p>
                    {credential.progressSync && (
                      <p className="text-sm text-muted-foreground">
                        KOReader progress sync
                      </p>
                    )}
                  </div>
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={pending}
                    aria-label={`Revoke ${credential.label} (${credential.id})`}
                    onClick={(event) => {
                      revokeTrigger.current = event.currentTarget;
                      setRevokeTarget(credential);
                    }}
                  >
                    Revoke
                  </Button>
                </li>
              ))}
            </ul>
          )}
          {(offset > 0 || total > pageSize) && (
            <div className="mt-3 flex gap-2">
              <Button
                variant="outline"
                size="sm"
                disabled={offset === 0 || pending}
                onClick={() => setOffset(offset - pageSize)}
              >
                Previous
              </Button>
              <Button
                variant="outline"
                size="sm"
                disabled={offset + pageSize >= total || pending}
                onClick={() => setOffset(offset + pageSize)}
              >
                Next
              </Button>
            </div>
          )}
        </CardContent>
      </Card>

      <Dialog
        open={!!revokeTarget}
        onOpenChange={(open) => {
          if (!open) closeRevoke();
        }}
      >
        {revokeTarget && (
          <DialogContent>
            <DialogHeader>
              <DialogTitle>Revoke credential?</DialogTitle>
              <DialogDescription>
                Devices using {revokeTarget.label} (
                <span className="break-all">{revokeTarget.id}</span>) will lose
                access to the catalog and downloads.
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button
                ref={cancelRevoke}
                variant="outline"
                onClick={closeRevoke}
              >
                Cancel
              </Button>
              <Button
                variant="destructive"
                onClick={() => {
                  const target = revokeTarget;
                  setRevokeTarget(undefined);
                  void run(
                    async (signal) => {
                      await revokeOPDSCredential(
                        { credentialId: target.id },
                        sessionAPIOptions(signal),
                      );
                      signal.throwIfAborted();
                      if (issued?.id === target.id) setIssued(undefined);
                      if (credentials.length === 1 && offset > 0)
                        setOffset(offset - pageSize);
                      setMessage({ text: "Credential revoked." });
                    },
                    "Revoking credential…",
                    "Couldn't confirm revocation. Check the credential list.",
                  );
                }}
              >
                Revoke credential
              </Button>
            </DialogFooter>
          </DialogContent>
        )}
      </Dialog>
    </>
  );
}

export default function ReadingDevices() {
  const { authorizationScope } = useAuth();
  return (
    <PageShell
      kind="reading-devices"
      title="Reading devices"
      description="Give KOReader and other OPDS readers access to clean EPUBs in one library."
    >
      {authorizationScope && (
        <ReadingDeviceManager
          key={authorizationScope.id}
          scope={authorizationScope}
        />
      )}
    </PageShell>
  );
}
