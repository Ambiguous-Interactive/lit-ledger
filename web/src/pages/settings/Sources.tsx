/**
 * Sources settings page.
 *
 * Renders a unified "Sources" list that combines:
 *   - Every registered SourceConnector (fetched via
 *     GET /api/source-connectors) shown in an "Add source" menu.
 *   - Every user-created SourceConfig (fetched via
 *     GET /api/source-configs) shown as rows with test / sync / delete
 *     affordances.
 *
 * Calibre is intentionally treated specially: its connector lives in the
 * registry so it surfaces in the "Add source" list, but clicking it
 * deep-links to `/calibre/libraries` to preserve the rich per-library UX.
 * Every other connector (LibraryThing today) renders a generic form
 * driven by the connector's SettingsSchema.
 */
import { useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  Plus,
  Loader2,
  Trash2,
  PlayCircle,
  CheckCircle2,
  XCircle,
  Upload,
  AlertCircle,
} from "lucide-react";

import {
  getSourceConnectors,
  getSourceConfigs,
  createSourceConfig,
  deleteSourceConfig,
  testSourceConfig,
  syncSourceConfig,
  importToSourceConfig,
} from "@/lib/api";
import type {
  SourceConfig,
  SourceConnectorDescriptor,
  SourceCapability,
} from "@/lib/types";

import { Button } from "@/components/ui/button";
import FileUploadButton from "@/components/ui/FileUploadButton";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { Select } from "@/components/ui/select";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
} from "@/components/ui/dialog";
import { useAuth } from "@/lib/auth-context";
import { adminLibraryTargets } from "@/lib/library-targets";
import SourceConfigForm from "./SourceConfigForm";

const CALIBRE_SOURCE_ID = "calibre";

function hasCap(
  conn: SourceConnectorDescriptor | undefined,
  cap: SourceCapability,
): boolean {
  return !!conn && conn.capabilities.includes(cap);
}

function sourceConfigStatusLabel(cfg: SourceConfig): string {
  return `Source ${cfg.label} status ${cfg.enabled ? "enabled" : "disabled"} (config ${cfg.id})`;
}

function sourceConfigTestLabel(cfg: SourceConfig): string {
  return `Test ${cfg.label} connection (config ${cfg.id})`;
}

function sourceConfigSyncLabel(cfg: SourceConfig): string {
  return `Sync ${cfg.label} (config ${cfg.id})`;
}

function sourceConfigDeleteLabel(cfg: SourceConfig): string {
  return `Delete ${cfg.label} source (config ${cfg.id})`;
}

export default function Sources() {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const { principal, status: authStatus } = useAuth();
  const libraryTargets = useMemo(
    () => adminLibraryTargets(principal),
    [principal],
  );
  const [addDialog, setAddDialog] = useState(false);
  const [selectedConnector, setSelectedConnector] =
    useState<SourceConnectorDescriptor | null>(null);
  const [libraryId, setLibraryId] = useState<number | undefined>();
  const [toastMsg, setToastMsg] = useState<string | null>(null);

  const connectors = useQuery({
    queryKey: ["source-connectors"],
    queryFn: getSourceConnectors,
  });
  const configs = useQuery({
    queryKey: ["source-configs"],
    queryFn: getSourceConfigs,
  });

  const connectorMap = new Map<string, SourceConnectorDescriptor>();
  (connectors.data?.data ?? []).forEach((c) => connectorMap.set(c.id, c));

  const deleteMut = useMutation({
    mutationFn: (id: number) => deleteSourceConfig(id),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["source-configs"] });
    },
  });
  const testMut = useMutation({
    mutationFn: (id: number) => testSourceConfig(id),
    onSuccess: (res) => {
      setToastMsg(
        res.data.ok ? "Connection OK" : `Failed: ${res.data.message}`,
      );
    },
  });
  const syncMut = useMutation({
    mutationFn: (id: number) => syncSourceConfig(id),
    onSuccess: (res) => {
      setToastMsg(
        `Synced: +${res.data.added} added, ~${res.data.updated} updated`,
      );
      void qc.invalidateQueries({ queryKey: ["source-configs"] });
    },
  });
  const importMut = useMutation({
    mutationFn: ({ id, file }: { id: number; file: File }) =>
      importToSourceConfig(id, file),
    onSuccess: (res) => {
      setToastMsg(`Imported: +${res.data.added}`);
      void qc.invalidateQueries({ queryKey: ["source-configs"] });
    },
  });

  function handleAddChoice(conn: SourceConnectorDescriptor) {
    setAddDialog(false);
    if (conn.id === CALIBRE_SOURCE_ID) {
      void navigate("/calibre/libraries");
      return;
    }
    setSelectedConnector(conn);
  }

  const selectedLibraryId =
    libraryId !== undefined &&
    libraryTargets.some((target) => target.id === libraryId)
      ? libraryId
      : libraryTargets[0]?.id;
  const targetLibraryId =
    principal?.instanceAdmin === true ? undefined : selectedLibraryId;
  const noLibraryAdminTargets =
    authStatus === "authenticated" &&
    principal?.instanceAdmin !== true &&
    libraryTargets.length === 0;
  const targetReady =
    authStatus === "authenticated" &&
    (principal?.instanceAdmin === true || targetLibraryId !== undefined);

  return (
    <div className="container mx-auto max-w-4xl space-y-6 py-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold">Sources</h1>
          <p className="text-sm text-muted-foreground">
            Configure external data sources that contribute books to your
            library.
          </p>
        </div>
        <Button onClick={() => setAddDialog(true)}>
          <Plus className="mr-2 h-4 w-4" />
          Add source
        </Button>
      </div>

      {toastMsg && (
        <Card>
          <CardContent className="py-2 text-sm">{toastMsg}</CardContent>
        </Card>
      )}

      {configs.isLoading ? (
        <Skeleton className="h-24 w-full" />
      ) : configs.data?.data.length === 0 ? (
        <Card>
          <CardContent className="py-8 text-center text-muted-foreground">
            No sources configured yet. Click &quot;Add source&quot; to get
            started.
          </CardContent>
        </Card>
      ) : (
        <div className="space-y-3">
          {configs.data?.data.map((cfg) => {
            const conn = connectorMap.get(cfg.sourceId);
            return (
              <Card key={cfg.id} data-testid={`source-config-${cfg.id}`}>
                <CardHeader className="flex flex-row items-center justify-between">
                  <div className="flex items-center gap-3">
                    <CardTitle>{cfg.label}</CardTitle>
                    <Badge variant="outline">
                      {conn?.displayName ?? cfg.sourceId}
                    </Badge>
                    {cfg.enabled ? (
                      <Badge
                        variant="default"
                        className="gap-1"
                        aria-label={sourceConfigStatusLabel(cfg)}
                      >
                        <CheckCircle2 className="h-3 w-3" /> Enabled
                      </Badge>
                    ) : (
                      <Badge
                        variant="secondary"
                        className="gap-1"
                        aria-label={sourceConfigStatusLabel(cfg)}
                      >
                        <XCircle className="h-3 w-3" /> Disabled
                      </Badge>
                    )}
                  </div>
                  <div className="flex gap-2">
                    {hasCap(conn, "test_connection") && (
                      <Button
                        variant="outline"
                        size="sm"
                        aria-label={sourceConfigTestLabel(cfg)}
                        onClick={() => testMut.mutate(cfg.id)}
                        disabled={testMut.isPending}
                      >
                        Test
                      </Button>
                    )}
                    {hasCap(conn, "continuous_sync") && (
                      <Button
                        variant="outline"
                        size="sm"
                        aria-label={sourceConfigSyncLabel(cfg)}
                        onClick={() => syncMut.mutate(cfg.id)}
                        disabled={syncMut.isPending}
                      >
                        <PlayCircle className="mr-1 h-3 w-3" /> Sync
                      </Button>
                    )}
                    {hasCap(conn, "one_shot_import") && (
                      <FileUploadButton
                        variant="outline"
                        size="sm"
                        onFileSelected={(f) =>
                          importMut.mutate({ id: cfg.id, file: f })
                        }
                      >
                        <Upload className="h-3 w-3 mr-1" />
                        Import
                        {/* Visible label stays "Import"; the SR-only
                            span adds per-config context so screen-reader
                            users navigating by button can tell the N
                            Import buttons apart. */}
                        <span className="sr-only">
                          {" "}
                          file for {cfg.label} (config {cfg.id})
                        </span>
                      </FileUploadButton>
                    )}
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={sourceConfigDeleteLabel(cfg)}
                      onClick={() => {
                        if (confirm(`Delete "${cfg.label}"?`)) {
                          deleteMut.mutate(cfg.id);
                        }
                      }}
                      disabled={deleteMut.isPending}
                    >
                      <Trash2 className="h-4 w-4" />
                    </Button>
                  </div>
                </CardHeader>
                <CardContent className="text-xs text-muted-foreground">
                  Created {new Date(cfg.createdAt).toLocaleString()}
                </CardContent>
              </Card>
            );
          })}
        </div>
      )}

      {/* Add-source picker */}
      <Dialog open={addDialog} onOpenChange={setAddDialog}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Add source</DialogTitle>
            <DialogDescription>
              Choose which source to connect.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-2">
            {connectors.isLoading && (
              <Loader2 className="h-4 w-4 animate-spin" />
            )}
            {(connectors.data?.data ?? []).map((conn) => (
              <Button
                key={conn.id}
                variant="outline"
                className="justify-start"
                onClick={() => handleAddChoice(conn)}
              >
                {conn.displayName}
                {conn.id === CALIBRE_SOURCE_ID && (
                  <span className="ml-2 text-xs text-muted-foreground">
                    opens /calibre/libraries
                  </span>
                )}
              </Button>
            ))}
          </div>
        </DialogContent>
      </Dialog>

      {/* New-config form */}
      {selectedConnector && (
        <Dialog
          open={!!selectedConnector}
          onOpenChange={(open) => !open && setSelectedConnector(null)}
        >
          <DialogContent>
            <DialogHeader>
              <DialogTitle>
                New {selectedConnector.displayName} source
              </DialogTitle>
            </DialogHeader>
            {libraryTargets.length > 0 && (
              <div className="space-y-1">
                <label
                  htmlFor="source-config-library"
                  className="text-sm font-medium"
                >
                  Library
                </label>
                <Select
                  id="source-config-library"
                  value={String(selectedLibraryId)}
                  onChange={(e) => setLibraryId(Number(e.target.value))}
                >
                  {libraryTargets.map((target) => (
                    <option key={target.id} value={target.id}>
                      {target.label}
                    </option>
                  ))}
                </Select>
              </div>
            )}
            {noLibraryAdminTargets ? (
              <div
                className="flex items-start gap-2 rounded-lg border border-warning/50 bg-warning/10 p-3 text-sm text-warning-foreground"
                role="status"
              >
                <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
                <span>
                  Library admin access is required to create source configs.
                </span>
              </div>
            ) : targetReady ? (
              <SourceConfigForm
                connector={selectedConnector}
                onCancel={() => setSelectedConnector(null)}
                onSubmit={async (label, settings) => {
                  if (!targetReady) {
                    return;
                  }
                  await createSourceConfig({
                    ...(targetLibraryId !== undefined
                      ? { libraryId: targetLibraryId }
                      : {}),
                    sourceId: selectedConnector.id,
                    label,
                    settings,
                    enabled: true,
                  });
                  setSelectedConnector(null);
                  void qc.invalidateQueries({ queryKey: ["source-configs"] });
                }}
              />
            ) : (
              <p className="text-sm text-muted-foreground" role="status">
                Loading library access...
              </p>
            )}
          </DialogContent>
        </Dialog>
      )}

      <div className="mt-6 text-xs text-muted-foreground">
        Looking for Calibre?{" "}
        <Link to="/calibre/libraries">Go to the Calibre libraries page</Link>{" "}
        for the full per-library UI.
      </div>
    </div>
  );
}
