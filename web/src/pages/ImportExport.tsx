import { useState, useCallback, useRef } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  Upload,
  Download,
  FileText,
  Table2,
  FileJson,
  BookOpen,
  Trash2,
  Loader2,
  History,
  ArrowUpFromLine,
} from "lucide-react";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  CardDescription,
} from "@/components/ui/card";
import { Banner } from "@/components/ui/banner";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Select } from "@/components/ui/select";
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
  importCSV,
  importLibraryThing,
  importJSON,
  getImportHistory,
  deleteImportHistory,
  exportJsonUrl,
  exportCsvUrl,
} from "@/lib/api";
import { downloadMediaFile } from "@/lib/authed-media";
import { useAuth } from "@/lib/auth-context";
import { formatDate } from "@/lib/format";
import type { ImportHistory } from "@/lib/types";
import { useRealtimeInvalidate } from "@/hooks/useRealtimeInvalidate";

const INTERNAL_FIELDS = [
  { value: "", label: "Skip" },
  { value: "title", label: "Title" },
  { value: "author", label: "Author" },
  { value: "isbn", label: "ISBN" },
  { value: "description", label: "Description" },
  { value: "language", label: "Language" },
  { value: "publicationDate", label: "Publication Date" },
  { value: "pageCount", label: "Page Count" },
  { value: "tags", label: "Tags" },
  { value: "categories", label: "Categories" },
];

const AUTO_MAP: Record<string, string> = {
  title: "title",
  name: "title",
  "book title": "title",
  author: "author",
  authors: "author",
  "author name": "author",
  isbn: "isbn",
  isbn10: "isbn",
  isbn13: "isbn",
  description: "description",
  summary: "description",
  language: "language",
  lang: "language",
  "publication date": "publicationDate",
  "pub date": "publicationDate",
  published: "publicationDate",
  year: "publicationDate",
  "page count": "pageCount",
  pages: "pageCount",
  "number of pages": "pageCount",
  tags: "tags",
  tag: "tags",
  categories: "categories",
  category: "categories",
  genre: "categories",
  genres: "categories",
};

function autoDetectMapping(headers: string[]): Record<string, string> {
  const mapping: Record<string, string> = {};
  for (const header of headers) {
    const normalized = header.trim().toLowerCase();
    if (AUTO_MAP[normalized]) {
      mapping[header] = AUTO_MAP[normalized];
    } else {
      mapping[header] = "";
    }
  }
  return mapping;
}

function parseCSVHeaders(text: string): string[] {
  const firstLine = text.split("\n")[0];
  if (!firstLine) return [];
  // Simple CSV header parse - handles quoted and unquoted
  const headers: string[] = [];
  let current = "";
  let inQuotes = false;
  for (let i = 0; i < firstLine.length; i++) {
    const ch = firstLine[i];
    if (ch === '"') {
      inQuotes = !inQuotes;
    } else if (ch === "," && !inQuotes) {
      headers.push(current.trim());
      current = "";
    } else {
      current += ch;
    }
  }
  headers.push(current.trim());
  return headers.filter((h) => h.length > 0);
}

const HISTORY_PER_PAGE = 10;

function statusBadgeVariant(
  status: string,
): "default" | "secondary" | "destructive" | "outline" {
  switch (status) {
    case "completed":
      return "default";
    case "running":
      return "secondary";
    case "failed":
      return "destructive";
    default:
      return "outline";
  }
}

function statusColor(status: string): string {
  switch (status) {
    case "completed":
      return "bg-success-bg text-foreground hover:bg-success-bg";
    case "running":
      return "bg-warning-bg text-foreground hover:bg-warning-bg";
    case "failed":
      return "bg-destructive/10 text-foreground hover:bg-destructive/10";
    default:
      return "";
  }
}

function importHistoryRowName(item: ImportHistory): string {
  return item.filename?.trim() || `${item.source} import`;
}

function importHistoryStatusLabel(item: ImportHistory): string {
  const rowName = importHistoryRowName(item);
  return `Import history ${rowName} status ${item.status} (import ${item.id})`;
}

function importHistoryDeleteLabel(item: ImportHistory): string {
  return `Delete import record ${importHistoryRowName(item)} (import ${item.id})`;
}

interface ImportCardResult {
  result?: ImportHistory;
  error?: string;
}

// ---- LibraryThing Import Card ----

function LibraryThingImportCard() {
  const queryClient = useQueryClient();
  const [file, setFile] = useState<File | null>(null);
  const [outcome, setOutcome] = useState<ImportCardResult>({});
  const inputRef = useRef<HTMLInputElement>(null);

  const mutation = useMutation({
    mutationFn: (f: File) => importLibraryThing(f),
    onSuccess: (data) => {
      setOutcome({ result: data.data });
      setFile(null);
      if (inputRef.current) inputRef.current.value = "";
      void queryClient.invalidateQueries({ queryKey: ["importHistory"] });
    },
    onError: (err: Error) => {
      setOutcome({ error: err.message });
    },
  });

  const handleDrop = useCallback((e: React.DragEvent) => {
    e.preventDefault();
    const dropped = e.dataTransfer.files[0];
    if (dropped) {
      setFile(dropped);
      setOutcome({});
    }
  }, []);

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center gap-2">
          <BookOpen className="h-5 w-5 text-primary" />
          <CardTitle>LibraryThing TSV</CardTitle>
        </div>
        <CardDescription>
          Import your LibraryThing export file (tab-separated values).
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {/*
          The dropzone div carries only drag-drop handlers to forward file
          payloads to the real <input type="file"> below. The input IS the
          interactive element for keyboard users (it receives focus and
          opens the OS file picker on Enter/Space); the outer div is a
          visual affordance for mouse drag-drop. See .llm/skills/web-accessibility/SKILL.md.
        */}
        {/* oxlint-disable-next-line jsx-a11y/no-static-element-interactions */}
        <div
          className="flex flex-col items-center justify-center gap-2 rounded-lg border-2 border-dashed border-border p-6 text-sm text-muted-foreground transition-colors hover:border-primary/50"
          onDragOver={(e) => e.preventDefault()}
          onDrop={handleDrop}
        >
          <Upload className="h-8 w-8" />
          <p>Drag and drop a TSV file here, or click to browse</p>
          <input
            ref={inputRef}
            type="file"
            accept=".tsv,.txt"
            aria-label="Choose LibraryThing TSV file"
            className="absolute inset-0 cursor-pointer opacity-0"
            style={{ position: "relative" }}
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) {
                setFile(f);
                setOutcome({});
              }
            }}
          />
          {file && <p className="font-medium text-foreground">{file.name}</p>}
        </div>

        <Button
          onClick={() => file && mutation.mutate(file)}
          disabled={!file || mutation.isPending}
          className="w-full"
        >
          {mutation.isPending ? (
            <>
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              Importing...
            </>
          ) : (
            <>
              <Upload className="mr-2 h-4 w-4" />
              Import LibraryThing
            </>
          )}
        </Button>

        <ImportOutcome outcome={outcome} />
      </CardContent>
    </Card>
  );
}

// ---- CSV Import Card ----

function CSVImportCard() {
  const queryClient = useQueryClient();
  const [file, setFile] = useState<File | null>(null);
  const [headers, setHeaders] = useState<string[]>([]);
  const [mapping, setMapping] = useState<Record<string, string>>({});
  const [outcome, setOutcome] = useState<ImportCardResult>({});
  const inputRef = useRef<HTMLInputElement>(null);

  const readHeaders = useCallback((f: File) => {
    const reader = new FileReader();
    reader.onload = (e) => {
      const text = e.target?.result as string;
      if (text) {
        const parsed = parseCSVHeaders(text);
        setHeaders(parsed);
        setMapping(autoDetectMapping(parsed));
      }
    };
    // Read only the first 4KB to get the header row
    reader.readAsText(f.slice(0, 4096));
  }, []);

  const handleFile = useCallback(
    (f: File) => {
      setFile(f);
      setOutcome({});
      readHeaders(f);
    },
    [readHeaders],
  );

  const mutation = useMutation({
    mutationFn: ({ f, m }: { f: File; m: Record<string, string> }) => {
      // Filter out empty (skipped) mappings
      const filtered: Record<string, string> = {};
      for (const [k, v] of Object.entries(m)) {
        if (v) filtered[k] = v;
      }
      return importCSV(f, filtered);
    },
    onSuccess: (data) => {
      setOutcome({ result: data.data });
      setFile(null);
      setHeaders([]);
      setMapping({});
      if (inputRef.current) inputRef.current.value = "";
      void queryClient.invalidateQueries({ queryKey: ["importHistory"] });
    },
    onError: (err: Error) => {
      setOutcome({ error: err.message });
    },
  });

  const handleDrop = useCallback(
    (e: React.DragEvent) => {
      e.preventDefault();
      const dropped = e.dataTransfer.files[0];
      if (dropped) handleFile(dropped);
    },
    [handleFile],
  );

  const updateMapping = useCallback((header: string, value: string) => {
    setMapping((prev) => ({ ...prev, [header]: value }));
  }, []);

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center gap-2">
          <Table2 className="h-5 w-5 text-primary" />
          <CardTitle>CSV File</CardTitle>
        </div>
        <CardDescription>
          Import books from a CSV file with custom column mapping.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {/* Dropzone div — see the TSV dropzone comment above for rationale. */}
        {/* oxlint-disable-next-line jsx-a11y/no-static-element-interactions */}
        <div
          className="flex flex-col items-center justify-center gap-2 rounded-lg border-2 border-dashed border-border p-6 text-sm text-muted-foreground transition-colors hover:border-primary/50"
          onDragOver={(e) => e.preventDefault()}
          onDrop={handleDrop}
        >
          <Upload className="h-8 w-8" />
          <p>Drag and drop a CSV file here, or click to browse</p>
          <input
            ref={inputRef}
            type="file"
            accept=".csv"
            aria-label="Choose CSV import file"
            className="absolute inset-0 cursor-pointer opacity-0"
            style={{ position: "relative" }}
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) handleFile(f);
            }}
          />
          {file && <p className="font-medium text-foreground">{file.name}</p>}
        </div>

        {headers.length > 0 && (
          <div className="space-y-3">
            <h4 className="text-sm font-medium">Column Mapping</h4>
            <p className="text-xs text-muted-foreground">
              Map each CSV column to a library field, or skip columns you don't
              need.
            </p>
            <div className="space-y-2">
              {headers.map((header) => (
                <div key={header} className="flex items-center gap-3">
                  <span
                    className="w-40 shrink-0 truncate text-sm font-medium"
                    title={header}
                  >
                    {header}
                  </span>
                  <span className="text-muted-foreground">→</span>
                  <Select
                    aria-label={`Map CSV column ${header}`}
                    value={mapping[header] || ""}
                    onChange={(e) => updateMapping(header, e.target.value)}
                    className="flex-1"
                  >
                    {INTERNAL_FIELDS.map((field) => (
                      <option key={field.value} value={field.value}>
                        {field.label}
                      </option>
                    ))}
                  </Select>
                </div>
              ))}
            </div>
          </div>
        )}

        <Button
          onClick={() => file && mutation.mutate({ f: file, m: mapping })}
          disabled={!file || mutation.isPending}
          className="w-full"
        >
          {mutation.isPending ? (
            <>
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              Importing...
            </>
          ) : (
            <>
              <Upload className="mr-2 h-4 w-4" />
              Import CSV
            </>
          )}
        </Button>

        <ImportOutcome outcome={outcome} />
      </CardContent>
    </Card>
  );
}

// ---- JSON Import Card ----

function JSONImportCard() {
  const queryClient = useQueryClient();
  const [file, setFile] = useState<File | null>(null);
  const [outcome, setOutcome] = useState<ImportCardResult>({});
  const inputRef = useRef<HTMLInputElement>(null);

  const mutation = useMutation({
    mutationFn: (f: File) => importJSON(f),
    onSuccess: (data) => {
      setOutcome({ result: data.data });
      setFile(null);
      if (inputRef.current) inputRef.current.value = "";
      void queryClient.invalidateQueries({ queryKey: ["importHistory"] });
    },
    onError: (err: Error) => {
      setOutcome({ error: err.message });
    },
  });

  const handleDrop = useCallback((e: React.DragEvent) => {
    e.preventDefault();
    const dropped = e.dataTransfer.files[0];
    if (dropped) {
      setFile(dropped);
      setOutcome({});
    }
  }, []);

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center gap-2">
          <FileJson className="h-5 w-5 text-primary" />
          <CardTitle>JSON Backup</CardTitle>
        </div>
        <CardDescription>
          Restore books from a previously exported JSON backup file.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {/* Dropzone div — see the TSV dropzone comment above for rationale. */}
        {/* oxlint-disable-next-line jsx-a11y/no-static-element-interactions */}
        <div
          className="flex flex-col items-center justify-center gap-2 rounded-lg border-2 border-dashed border-border p-6 text-sm text-muted-foreground transition-colors hover:border-primary/50"
          onDragOver={(e) => e.preventDefault()}
          onDrop={handleDrop}
        >
          <Upload className="h-8 w-8" />
          <p>Drag and drop a JSON file here, or click to browse</p>
          <input
            ref={inputRef}
            type="file"
            accept=".json"
            aria-label="Choose JSON import file"
            className="absolute inset-0 cursor-pointer opacity-0"
            style={{ position: "relative" }}
            onChange={(e) => {
              const f = e.target.files?.[0];
              if (f) {
                setFile(f);
                setOutcome({});
              }
            }}
          />
          {file && <p className="font-medium text-foreground">{file.name}</p>}
        </div>

        <Button
          onClick={() => file && mutation.mutate(file)}
          disabled={!file || mutation.isPending}
          className="w-full"
        >
          {mutation.isPending ? (
            <>
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              Importing...
            </>
          ) : (
            <>
              <Upload className="mr-2 h-4 w-4" />
              Import JSON
            </>
          )}
        </Button>

        <ImportOutcome outcome={outcome} />
      </CardContent>
    </Card>
  );
}

// ---- Import Outcome Display ----

function ImportOutcome({ outcome }: { outcome: ImportCardResult }) {
  if (outcome.error) {
    return <Banner tone="error" title={outcome.error} />;
  }

  if (outcome.result) {
    const r = outcome.result;
    return (
      <Banner tone="success" title={`Import ${r.status}`}>
        <p className="text-xs">
          {r.recordCount} record{r.recordCount !== 1 ? "s" : ""} imported
          {r.filename ? ` from ${r.filename}` : ""}
        </p>
        {r.errors && (
          <p className="mt-1 text-xs text-destructive">{r.errors}</p>
        )}
      </Banner>
    );
  }

  return null;
}

// ---- Export Section ----

function ExportSection() {
  const { authorizationScope } = useAuth();
  // Exports need a bearer session, so a browser-issued `<a href download>`
  // navigation always 401s — fetch the bytes and save them from a blob.
  const exportMutation = useMutation({
    mutationFn: ({
      path,
      filename,
      signal,
    }: {
      path: string;
      filename: string;
      signal?: AbortSignal;
    }) => downloadMediaFile(path, filename, signal),
  });

  return (
    <div className="space-y-4">
      <div className="flex items-center gap-2">
        <Download className="h-5 w-5 text-primary" />
        <h2 className="text-lg font-semibold">Export</h2>
      </div>
      {exportMutation.isError && (
        <Banner tone="error" title="Failed to download export">
          {exportMutation.error.message ?? "Unknown error"}
        </Banner>
      )}
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        <Card>
          <CardHeader>
            <div className="flex items-center gap-2">
              <FileJson className="h-5 w-5 text-primary" />
              <CardTitle>JSON Export</CardTitle>
            </div>
            <CardDescription>
              Download your entire library as a JSON file. Ideal for backups and
              restoring data later.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Button
              className="w-full"
              disabled={exportMutation.isPending}
              onClick={() =>
                exportMutation.mutate({
                  path: exportJsonUrl(),
                  filename: "lit-ledger-export.json",
                })
              }
            >
              <Download className="mr-2 h-4 w-4" />
              Download JSON
            </Button>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <div className="flex items-center gap-2">
              <BookOpen className="h-5 w-5 text-primary" aria-hidden="true" />
              <CardTitle>StoryGraph</CardTitle>
            </div>
            <CardDescription>
              Transfer books with a reading status and your reviews. Ratings
              transfer for books marked read. Upload under Import Goodreads in
              StoryGraph.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Button
              className="w-full"
              disabled={exportMutation.isPending || !authorizationScope}
              onClick={() => {
                if (!authorizationScope) return;
                exportMutation.mutate({
                  path: "/api/profile/export/storygraph",
                  filename: "lit-ledger-storygraph.csv",
                  signal: authorizationScope.signal,
                });
              }}
            >
              <Download className="mr-2 h-4 w-4" aria-hidden="true" />
              Download StoryGraph CSV
            </Button>
            {exportMutation.isPending &&
              exportMutation.variables.path ===
                "/api/profile/export/storygraph" && (
                <p role="status" className="mt-2 text-sm text-muted-foreground">
                  Preparing reading history…
                </p>
              )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <div className="flex items-center gap-2">
              <FileText className="h-5 w-5 text-primary" />
              <CardTitle>CSV Export</CardTitle>
            </div>
            <CardDescription>
              Download your library as a CSV file. Useful for spreadsheets and
              other tools.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Button
              className="w-full"
              disabled={exportMutation.isPending}
              onClick={() =>
                exportMutation.mutate({
                  path: exportCsvUrl(),
                  filename: "lit-ledger-export.csv",
                })
              }
            >
              <Download className="mr-2 h-4 w-4" />
              Download CSV
            </Button>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

// ---- Import History Section ----

function ImportHistorySection() {
  const queryClient = useQueryClient();
  const [page, setPage] = useState(0);

  const { data, isLoading, isError, refetch } = useQuery({
    queryKey: ["importHistory", page],
    queryFn: () =>
      getImportHistory({
        limit: HISTORY_PER_PAGE,
        offset: page * HISTORY_PER_PAGE,
      }),
  });

  const deleteMutation = useMutation({
    mutationFn: deleteImportHistory,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["importHistory"] });
    },
  });

  const history = data?.data ?? [];
  const total = data?.meta.total ?? 0;
  const totalPages = Math.ceil(total / HISTORY_PER_PAGE);

  return (
    <div className="space-y-4">
      <div className="flex items-center gap-2">
        <History className="h-5 w-5 text-primary" />
        <h2 className="text-lg font-semibold">Import History</h2>
      </div>

      <Card>
        <CardContent className="p-0">
          {isLoading ? (
            <div className="flex items-center justify-center py-12">
              <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
            </div>
          ) : isError ? (
            <div className="p-6">
              <DataErrorState
                message="Couldn't load import history."
                onRetry={() => refetch()}
              />
            </div>
          ) : history.length === 0 ? (
            <div className="py-12 text-center text-sm text-muted-foreground">
              No import history yet.
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Date</TableHead>
                  <TableHead>Source</TableHead>
                  <TableHead>Filename</TableHead>
                  <TableHead className="text-right">Records</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead className="w-10" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {history.map((item) => (
                  <TableRow key={item.id}>
                    <TableCell className="whitespace-nowrap">
                      {formatDate(item.importedAt)}
                    </TableCell>
                    <TableCell className="capitalize">{item.source}</TableCell>
                    <TableCell
                      className="max-w-[200px] truncate"
                      title={item.filename}
                    >
                      {item.filename || "—"}
                    </TableCell>
                    <TableCell className="text-right">
                      {item.recordCount ?? "—"}
                    </TableCell>
                    <TableCell>
                      <Badge
                        variant={statusBadgeVariant(item.status)}
                        className={statusColor(item.status)}
                        aria-label={importHistoryStatusLabel(item)}
                      >
                        {item.status}
                      </Badge>
                    </TableCell>
                    <TableCell>
                      <Button
                        variant="ghost"
                        size="icon"
                        onClick={() => deleteMutation.mutate(item.id)}
                        disabled={deleteMutation.isPending}
                        aria-label={importHistoryDeleteLabel(item)}
                      >
                        <Trash2 className="h-4 w-4 text-muted-foreground hover:text-destructive" />
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      {totalPages > 1 && (
        <div className="flex items-center justify-center gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={() => setPage((p) => Math.max(0, p - 1))}
            disabled={page === 0}
          >
            Previous
          </Button>
          <span className="text-sm text-muted-foreground">
            Page {page + 1} of {totalPages}
          </span>
          <Button
            variant="outline"
            size="sm"
            onClick={() => setPage((p) => Math.min(totalPages - 1, p + 1))}
            disabled={page >= totalPages - 1}
          >
            Next
          </Button>
        </div>
      )}
    </div>
  );
}

// ---- Main Page ----

function ImportExport() {
  // Import jobs publish on the `jobs` topic; the bulk-import worker
  // emits per-row `books` updates as records land. Invalidating both
  // keeps the import-history table and any embedded book counts fresh
  // while a job runs without burning a polling budget.
  useRealtimeInvalidate(["jobs", "books"]);

  return (
    <div className="space-y-8">
      <div className="flex items-center gap-3">
        <ArrowUpFromLine className="h-6 w-6 text-primary" />
        <h1 className="text-2xl font-bold">Import / Export</h1>
      </div>

      {/* Import Section */}
      <div className="space-y-4">
        <div className="flex items-center gap-2">
          <Upload className="h-5 w-5 text-primary" />
          <h2 className="text-lg font-semibold">Import</h2>
        </div>
        <div className="grid gap-4 lg:grid-cols-3">
          <LibraryThingImportCard />
          <CSVImportCard />
          <JSONImportCard />
        </div>
      </div>

      {/* Export Section */}
      <ExportSection />

      {/* Import History Section */}
      <ImportHistorySection />
    </div>
  );
}

export default ImportExport;
