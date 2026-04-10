import { useState, useEffect, useRef, useCallback, useMemo } from "react";
import { useNavigate } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  BookOpen,
  FolderOpen,
  Upload,
  Key,
  Brain,
  Palette,
  Check,
  ChevronLeft,
  ChevronRight,
  SkipForward,
  Sparkles,
  Loader2,
  AlertCircle,
  CheckCircle2,
  XCircle,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  CardDescription,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import {
  getWizardState,
  updateWizardStep,
  getConfig,
  setConfig,
  createCalibreLibrary,
  importLibraryThing,
  importCSV,
  importJSON,
  getLLMStatus,
} from "@/lib/api";
import {
  builtInThemes,
  applyTheme,
  getDefaultTheme,
  parseTheme,
} from "@/lib/themes";
import type { ThemeDefinition, LLMStatus, ImportHistory } from "@/lib/types";

// ---------------------------------------------------------------------------
// Step definitions
// ---------------------------------------------------------------------------

interface StepDef {
  id: string;
  label: string;
  icon: React.ComponentType<{ className?: string }>;
  optional: boolean;
}

const STEPS: StepDef[] = [
  { id: "welcome", label: "Welcome", icon: BookOpen, optional: false },
  {
    id: "data_directory",
    label: "Data Directory",
    icon: FolderOpen,
    optional: false,
  },
  { id: "calibre", label: "Calibre", icon: BookOpen, optional: true },
  { id: "import", label: "Import", icon: Upload, optional: true },
  { id: "external_apis", label: "External APIs", icon: Key, optional: true },
  { id: "llm", label: "LLM Setup", icon: Brain, optional: true },
  { id: "theme", label: "Theme", icon: Palette, optional: false },
  { id: "complete", label: "Complete", icon: Check, optional: false },
];

// ---------------------------------------------------------------------------
// Progress Stepper
// ---------------------------------------------------------------------------

function ProgressStepper({
  currentIndex,
  completedSteps,
}: {
  currentIndex: number;
  completedSteps: Set<string>;
}) {
  return (
    <div className="w-full px-4 py-6">
      {/* Mobile: text-only indicator */}
      <div className="flex items-center justify-center md:hidden">
        <span className="text-sm font-medium text-foreground">
          Step {currentIndex + 1} of {STEPS.length}
        </span>
        <span className="mx-2 text-muted-foreground">--</span>
        <span className="text-sm text-muted-foreground">
          {STEPS[currentIndex].label}
        </span>
      </div>

      {/* Desktop: full stepper */}
      <div className="hidden md:flex md:items-center md:justify-center">
        {STEPS.map((step, idx) => {
          const isCompleted = completedSteps.has(step.id);
          const isCurrent = idx === currentIndex;
          const isPast = idx < currentIndex;

          return (
            <div key={step.id} className="flex items-center">
              {/* Connector line before (not for first) */}
              {idx > 0 && (
                <div
                  className={cn(
                    "h-0.5 w-8 lg:w-12",
                    isPast || isCurrent ? "bg-primary" : "bg-border",
                  )}
                />
              )}

              {/* Step circle + label */}
              <div className="flex flex-col items-center gap-1">
                <div
                  className={cn(
                    "flex h-8 w-8 items-center justify-center rounded-full border-2 text-xs font-semibold transition-colors",
                    isCompleted
                      ? "border-primary bg-primary text-primary-foreground"
                      : isCurrent
                        ? "border-primary bg-background text-primary"
                        : "border-border bg-background text-muted-foreground",
                  )}
                >
                  {isCompleted ? <Check className="h-4 w-4" /> : idx + 1}
                </div>
                <span
                  className={cn(
                    "max-w-[5rem] truncate text-center text-[10px] leading-tight",
                    isCurrent
                      ? "font-semibold text-foreground"
                      : "text-muted-foreground",
                  )}
                >
                  {step.label}
                </span>
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Step 1: Welcome
// ---------------------------------------------------------------------------

function WelcomeStep({ onNext }: { onNext: () => void }) {
  return (
    <div className="flex flex-col items-center gap-8 text-center">
      <div className="flex h-24 w-24 items-center justify-center rounded-full bg-primary/10">
        <BookOpen className="h-12 w-12 text-primary" />
      </div>
      <div className="space-y-3">
        <h2 className="text-3xl font-bold text-foreground">
          Welcome to Lit Ledger
        </h2>
        <p className="mx-auto max-w-md text-lg text-muted-foreground">
          Your personal library management system. Let's get everything set up
          so you can start cataloguing your collection.
        </p>
      </div>
      <Button size="lg" onClick={onNext} className="mt-4">
        Get Started
        <ChevronRight className="ml-2 h-4 w-4" />
      </Button>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Step 2: Data Directory
// ---------------------------------------------------------------------------

function DataDirectoryStep({
  onNext,
  onBack,
}: {
  onNext: () => void;
  onBack: () => void;
}) {
  const { data, isLoading } = useQuery({
    queryKey: ["config", "data_directory"],
    queryFn: () => getConfig("data_directory"),
    retry: false,
  });

  const dataDir = data?.data?.value ?? "./data";

  return (
    <div className="flex flex-col items-center gap-6">
      <div className="flex h-16 w-16 items-center justify-center rounded-full bg-primary/10">
        <FolderOpen className="h-8 w-8 text-primary" />
      </div>
      <div className="space-y-2 text-center">
        <h2 className="text-2xl font-bold">Data Directory</h2>
        <p className="mx-auto max-w-md text-muted-foreground">
          Your library data is stored in the directory below. You can change
          this by setting the{" "}
          <code className="rounded bg-muted px-1.5 py-0.5 text-sm font-mono">
            DATA_DIR
          </code>{" "}
          environment variable before starting the application.
        </p>
      </div>

      <Card className="w-full max-w-md">
        <CardContent className="flex items-center gap-3 p-6">
          <FolderOpen className="h-5 w-5 shrink-0 text-muted-foreground" />
          {isLoading ? (
            <Loader2 className="h-4 w-4 animate-spin text-muted-foreground" />
          ) : (
            <code className="break-all text-sm font-mono text-foreground">
              {dataDir}
            </code>
          )}
        </CardContent>
      </Card>

      <div className="flex gap-3">
        <Button variant="outline" onClick={onBack}>
          <ChevronLeft className="mr-2 h-4 w-4" />
          Back
        </Button>
        <Button onClick={onNext}>
          Continue
          <ChevronRight className="ml-2 h-4 w-4" />
        </Button>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Step 3: Calibre Integration
// ---------------------------------------------------------------------------

function CalibreStep({
  onNext,
  onSkip,
  onBack,
}: {
  onNext: () => void;
  onSkip: () => void;
  onBack: () => void;
}) {
  const [name, setName] = useState("My Calibre Library");
  const [libraryPath, setLibraryPath] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [success, setSuccess] = useState(false);

  const mutation = useMutation({
    mutationFn: () => createCalibreLibrary({ name, libraryPath }),
    onSuccess: () => {
      setSuccess(true);
      setError(null);
      setTimeout(onNext, 600);
    },
    onError: (err: Error) => {
      setError(err.message);
      setSuccess(false);
    },
  });

  return (
    <div className="flex flex-col items-center gap-6">
      <div className="flex h-16 w-16 items-center justify-center rounded-full bg-primary/10">
        <BookOpen className="h-8 w-8 text-primary" />
      </div>
      <div className="space-y-2 text-center">
        <h2 className="text-2xl font-bold">Calibre Integration</h2>
        <p className="mx-auto max-w-md text-muted-foreground">
          Connect your Calibre library to automatically import and sync your
          ebook collection.
        </p>
        <Badge variant="secondary">Optional</Badge>
      </div>

      <Card className="w-full max-w-md">
        <CardContent className="space-y-4 p-6">
          <div className="space-y-2">
            <label className="text-sm font-medium" htmlFor="calibre-name">
              Library Name
            </label>
            <Input
              id="calibre-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="My Calibre Library"
            />
          </div>
          <div className="space-y-2">
            <label className="text-sm font-medium" htmlFor="calibre-path">
              Library Path
            </label>
            <Input
              id="calibre-path"
              value={libraryPath}
              onChange={(e) => setLibraryPath(e.target.value)}
              placeholder="/path/to/Calibre Library"
            />
            <p className="text-xs text-muted-foreground">
              The full path to your Calibre library directory on the server.
            </p>
          </div>

          {error && (
            <div className="flex items-center gap-2 rounded-md bg-destructive/10 p-3 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 shrink-0" />
              {error}
            </div>
          )}
          {success && (
            <div className="flex items-center gap-2 rounded-md bg-green-600/10 p-3 text-sm text-green-700">
              <CheckCircle2 className="h-4 w-4 shrink-0" />
              Calibre library registered successfully!
            </div>
          )}
        </CardContent>
      </Card>

      <div className="flex gap-3">
        <Button variant="outline" onClick={onBack}>
          <ChevronLeft className="mr-2 h-4 w-4" />
          Back
        </Button>
        <Button variant="ghost" onClick={onSkip}>
          <SkipForward className="mr-2 h-4 w-4" />
          Skip
        </Button>
        <Button
          onClick={() => mutation.mutate()}
          disabled={!libraryPath.trim() || mutation.isPending}
        >
          {mutation.isPending ? (
            <>
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              Saving...
            </>
          ) : (
            <>
              Save & Continue
              <ChevronRight className="ml-2 h-4 w-4" />
            </>
          )}
        </Button>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Step 4: Import Data
// ---------------------------------------------------------------------------

function ImportStep({
  onNext,
  onSkip,
  onBack,
}: {
  onNext: () => void;
  onSkip: () => void;
  onBack: () => void;
}) {
  const [importResult, setImportResult] = useState<ImportHistory | null>(null);
  const [importError, setImportError] = useState<string | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const [importType, setImportType] = useState<
    "librarything" | "csv" | "json" | null
  >(null);

  const ltMutation = useMutation({
    mutationFn: (file: File) => importLibraryThing(file),
    onSuccess: (data) => {
      setImportResult(data.data);
      setImportError(null);
    },
    onError: (err: Error) => {
      setImportError(err.message);
      setImportResult(null);
    },
  });

  const csvMutation = useMutation({
    mutationFn: (file: File) => importCSV(file, {}),
    onSuccess: (data) => {
      setImportResult(data.data);
      setImportError(null);
    },
    onError: (err: Error) => {
      setImportError(err.message);
      setImportResult(null);
    },
  });

  const jsonMutation = useMutation({
    mutationFn: (file: File) => importJSON(file),
    onSuccess: (data) => {
      setImportResult(data.data);
      setImportError(null);
    },
    onError: (err: Error) => {
      setImportError(err.message);
      setImportResult(null);
    },
  });

  const isPending =
    ltMutation.isPending || csvMutation.isPending || jsonMutation.isPending;

  const handleFileSelect = useCallback(
    (type: "librarything" | "csv" | "json") => {
      setImportType(type);
      setImportResult(null);
      setImportError(null);
      fileInputRef.current?.click();
    },
    [],
  );

  const handleFileChange = useCallback(
    (e: React.ChangeEvent<HTMLInputElement>) => {
      const file = e.target.files?.[0];
      if (!file || !importType) return;

      if (importType === "librarything") {
        ltMutation.mutate(file);
      } else if (importType === "csv") {
        csvMutation.mutate(file);
      } else if (importType === "json") {
        jsonMutation.mutate(file);
      }

      // Reset the input so the same file can be re-selected
      e.target.value = "";
    },
    [importType, ltMutation, csvMutation, jsonMutation],
  );

  const acceptMap = {
    librarything: ".tsv,.txt",
    csv: ".csv",
    json: ".json",
  };

  return (
    <div className="flex flex-col items-center gap-6">
      <div className="flex h-16 w-16 items-center justify-center rounded-full bg-primary/10">
        <Upload className="h-8 w-8 text-primary" />
      </div>
      <div className="space-y-2 text-center">
        <h2 className="text-2xl font-bold">Import Existing Data</h2>
        <p className="mx-auto max-w-md text-muted-foreground">
          Import your book collection from another source. You can always import
          more data later from the Import/Export page.
        </p>
        <Badge variant="secondary">Optional</Badge>
      </div>

      <input
        ref={fileInputRef}
        type="file"
        className="hidden"
        accept={importType ? acceptMap[importType] : undefined}
        onChange={handleFileChange}
      />

      <div className="grid w-full max-w-lg gap-3 sm:grid-cols-3">
        <Card
          className="cursor-pointer transition-shadow hover:shadow-md"
          onClick={() => !isPending && handleFileSelect("librarything")}
        >
          <CardContent className="flex flex-col items-center gap-2 p-6 text-center">
            <BookOpen className="h-8 w-8 text-primary" />
            <span className="text-sm font-medium">LibraryThing TSV</span>
          </CardContent>
        </Card>

        <Card
          className="cursor-pointer transition-shadow hover:shadow-md"
          onClick={() => !isPending && handleFileSelect("csv")}
        >
          <CardContent className="flex flex-col items-center gap-2 p-6 text-center">
            <Upload className="h-8 w-8 text-primary" />
            <span className="text-sm font-medium">CSV File</span>
          </CardContent>
        </Card>

        <Card
          className="cursor-pointer transition-shadow hover:shadow-md"
          onClick={() => !isPending && handleFileSelect("json")}
        >
          <CardContent className="flex flex-col items-center gap-2 p-6 text-center">
            <Upload className="h-8 w-8 text-primary" />
            <span className="text-sm font-medium">JSON Backup</span>
          </CardContent>
        </Card>
      </div>

      {isPending && (
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2 className="h-4 w-4 animate-spin" />
          Importing...
        </div>
      )}

      {importError && (
        <div className="flex w-full max-w-lg items-center gap-2 rounded-md bg-destructive/10 p-3 text-sm text-destructive">
          <AlertCircle className="h-4 w-4 shrink-0" />
          {importError}
        </div>
      )}

      {importResult && (
        <div className="flex w-full max-w-lg items-center gap-2 rounded-md bg-green-600/10 p-3 text-sm text-green-700">
          <CheckCircle2 className="h-4 w-4 shrink-0" />
          <span>
            Imported {importResult.recordCount ?? 0} record
            {importResult.recordCount !== 1 ? "s" : ""} from{" "}
            {importResult.source}.
          </span>
        </div>
      )}

      <p className="text-xs text-muted-foreground">
        For advanced import options with column mapping, visit the{" "}
        <span className="font-medium text-primary">Import/Export</span> page
        after setup.
      </p>

      <div className="flex gap-3">
        <Button variant="outline" onClick={onBack}>
          <ChevronLeft className="mr-2 h-4 w-4" />
          Back
        </Button>
        <Button variant="ghost" onClick={onSkip}>
          <SkipForward className="mr-2 h-4 w-4" />
          Skip
        </Button>
        <Button onClick={onNext} disabled={isPending}>
          Continue
          <ChevronRight className="ml-2 h-4 w-4" />
        </Button>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Step 5: External APIs
// ---------------------------------------------------------------------------

function ExternalAPIsStep({
  onNext,
  onSkip,
  onBack,
}: {
  onNext: () => void;
  onSkip: () => void;
  onBack: () => void;
}) {
  const [apiKeyDraft, setApiKeyDraft] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const { data: existing } = useQuery({
    queryKey: ["config", "google_books_api_key"],
    queryFn: () => getConfig("google_books_api_key"),
    retry: false,
  });

  const apiKey = apiKeyDraft ?? existing?.data?.value ?? "";

  const mutation = useMutation({
    mutationFn: () => setConfig("google_books_api_key", apiKey),
    onSuccess: () => {
      setSaved(true);
      setError(null);
      setTimeout(onNext, 600);
    },
    onError: (err: Error) => {
      setError(err.message);
      setSaved(false);
    },
  });

  return (
    <div className="flex flex-col items-center gap-6">
      <div className="flex h-16 w-16 items-center justify-center rounded-full bg-primary/10">
        <Key className="h-8 w-8 text-primary" />
      </div>
      <div className="space-y-2 text-center">
        <h2 className="text-2xl font-bold">External APIs</h2>
        <p className="mx-auto max-w-md text-muted-foreground">
          Configure API keys for metadata enrichment. A Google Books API key
          enables automatic book metadata lookup.
        </p>
        <Badge variant="secondary">Optional</Badge>
      </div>

      <Card className="w-full max-w-md">
        <CardHeader>
          <CardTitle className="text-base">Google Books API Key</CardTitle>
          <CardDescription>
            Get a free API key from the{" "}
            <a
              href="https://console.cloud.google.com/apis/library/books.googleapis.com"
              target="_blank"
              rel="noopener noreferrer"
              className="text-primary underline"
            >
              Google Cloud Console
            </a>
            .
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <Input
            value={apiKey}
            onChange={(e) => {
              setApiKeyDraft(e.target.value);
              setSaved(false);
            }}
            placeholder="AIza..."
            type="password"
          />

          {error && (
            <div className="flex items-center gap-2 rounded-md bg-destructive/10 p-3 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 shrink-0" />
              {error}
            </div>
          )}
          {saved && (
            <div className="flex items-center gap-2 rounded-md bg-green-600/10 p-3 text-sm text-green-700">
              <CheckCircle2 className="h-4 w-4 shrink-0" />
              API key saved!
            </div>
          )}
        </CardContent>
      </Card>

      <div className="flex gap-3">
        <Button variant="outline" onClick={onBack}>
          <ChevronLeft className="mr-2 h-4 w-4" />
          Back
        </Button>
        <Button variant="ghost" onClick={onSkip}>
          <SkipForward className="mr-2 h-4 w-4" />
          Skip
        </Button>
        <Button
          onClick={() => mutation.mutate()}
          disabled={!apiKey.trim() || mutation.isPending}
        >
          {mutation.isPending ? (
            <>
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              Saving...
            </>
          ) : (
            <>
              Save & Continue
              <ChevronRight className="ml-2 h-4 w-4" />
            </>
          )}
        </Button>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Step 6: LLM Setup
// ---------------------------------------------------------------------------

function LLMSetupStep({
  onNext,
  onSkip,
  onBack,
}: {
  onNext: () => void;
  onSkip: () => void;
  onBack: () => void;
}) {
  const { data: statusData, isLoading } = useQuery({
    queryKey: ["llm", "status"],
    queryFn: getLLMStatus,
    retry: false,
  });

  const status: LLMStatus | undefined = statusData?.data;

  const [selectedModelDraft, setSelectedModelDraft] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const selectedModel = selectedModelDraft ?? status?.activeModel ?? "";

  const mutation = useMutation({
    mutationFn: () => setConfig("llm_model", selectedModel),
    onSuccess: () => {
      setSaved(true);
      setError(null);
      setTimeout(onNext, 600);
    },
    onError: (err: Error) => {
      setError(err.message);
      setSaved(false);
    },
  });

  return (
    <div className="flex flex-col items-center gap-6">
      <div className="flex h-16 w-16 items-center justify-center rounded-full bg-primary/10">
        <Brain className="h-8 w-8 text-primary" />
      </div>
      <div className="space-y-2 text-center">
        <h2 className="text-2xl font-bold">LLM Setup</h2>
        <p className="mx-auto max-w-md text-muted-foreground">
          Connect to Ollama for AI-powered recommendations and book metadata
          enhancement.
        </p>
        <Badge variant="secondary">Optional</Badge>
      </div>

      <Card className="w-full max-w-md">
        <CardContent className="space-y-4 p-6">
          {isLoading ? (
            <div className="flex items-center gap-2 text-sm text-muted-foreground">
              <Loader2 className="h-4 w-4 animate-spin" />
              Checking Ollama connection...
            </div>
          ) : (
            <>
              <div className="flex items-center gap-2">
                {status?.available ? (
                  <>
                    <CheckCircle2 className="h-5 w-5 text-green-600" />
                    <span className="font-medium text-foreground">
                      Ollama Connected
                    </span>
                  </>
                ) : (
                  <>
                    <XCircle className="h-5 w-5 text-destructive" />
                    <span className="font-medium text-foreground">
                      Ollama Not Available
                    </span>
                  </>
                )}
              </div>

              {status?.url && (
                <p className="text-sm text-muted-foreground">
                  URL: {status.url}
                </p>
              )}

              {status?.error && (
                <div className="flex items-center gap-2 rounded-md bg-destructive/10 p-3 text-sm text-destructive">
                  <AlertCircle className="h-4 w-4 shrink-0" />
                  {status.error}
                </div>
              )}

              {status?.available &&
                status.models &&
                status.models.length > 0 && (
                  <div className="space-y-2">
                    <label className="text-sm font-medium">
                      Available Models
                    </label>
                    <div className="flex flex-wrap gap-2">
                      {status.models.map((model) => (
                        <Badge
                          key={model}
                          variant={
                            selectedModel === model ? "default" : "outline"
                          }
                          className="cursor-pointer"
                          onClick={() => {
                            setSelectedModelDraft(model);
                            setSaved(false);
                          }}
                        >
                          {model}
                        </Badge>
                      ))}
                    </div>
                    {selectedModel && (
                      <p className="text-xs text-muted-foreground">
                        Selected:{" "}
                        <span className="font-medium">{selectedModel}</span>
                      </p>
                    )}
                  </div>
                )}

              {!status?.available && (
                <p className="text-sm text-muted-foreground">
                  Install Ollama and ensure it's running to enable AI features.
                  You can configure this later in Settings.
                </p>
              )}
            </>
          )}

          {error && (
            <div className="flex items-center gap-2 rounded-md bg-destructive/10 p-3 text-sm text-destructive">
              <AlertCircle className="h-4 w-4 shrink-0" />
              {error}
            </div>
          )}
          {saved && (
            <div className="flex items-center gap-2 rounded-md bg-green-600/10 p-3 text-sm text-green-700">
              <CheckCircle2 className="h-4 w-4 shrink-0" />
              Model preference saved!
            </div>
          )}
        </CardContent>
      </Card>

      <div className="flex gap-3">
        <Button variant="outline" onClick={onBack}>
          <ChevronLeft className="mr-2 h-4 w-4" />
          Back
        </Button>
        <Button variant="ghost" onClick={onSkip}>
          <SkipForward className="mr-2 h-4 w-4" />
          Skip
        </Button>
        {status?.available && selectedModel ? (
          <Button
            onClick={() => mutation.mutate()}
            disabled={mutation.isPending}
          >
            {mutation.isPending ? (
              <>
                <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                Saving...
              </>
            ) : (
              <>
                Save & Continue
                <ChevronRight className="ml-2 h-4 w-4" />
              </>
            )}
          </Button>
        ) : (
          <Button onClick={onNext}>
            Continue
            <ChevronRight className="ml-2 h-4 w-4" />
          </Button>
        )}
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Step 7: Theme Selection
// ---------------------------------------------------------------------------

function ThemeStep({
  onNext,
  onBack,
}: {
  onNext: () => void;
  onBack: () => void;
}) {
  const queryClient = useQueryClient();

  const { data: currentThemeData } = useQuery({
    queryKey: ["config", "theme"],
    queryFn: () => getConfig("theme"),
    retry: false,
  });

  const [defaultTheme] = useState<ThemeDefinition>(() => getDefaultTheme());
  const [selectedThemeDraft, setSelectedThemeDraft] =
    useState<ThemeDefinition | null>(null);
  const [saved, setSaved] = useState(false);
  const persistedTheme = (() => {
    if (currentThemeData?.data?.value) {
      const parsed = parseTheme(currentThemeData.data.value);
      if (parsed) {
        return parsed;
      }
    }
    return defaultTheme;
  })();
  const selectedTheme = selectedThemeDraft ?? persistedTheme;

  const mutation = useMutation({
    mutationFn: () => setConfig("theme", JSON.stringify(selectedTheme)),
    onSuccess: () => {
      setSaved(true);
      queryClient.invalidateQueries({ queryKey: ["config", "theme"] });
      setTimeout(onNext, 400);
    },
  });

  const handleThemeSelect = (theme: ThemeDefinition) => {
    setSelectedThemeDraft(theme);
    setSaved(false);
    // Preview immediately
    applyTheme(theme.colors);
  };

  // Color preview swatch helpers
  const themeIcon = (name: string) => {
    switch (name) {
      case "Autumn":
        return "🍂";
      case "Ocean":
        return "🌊";
      case "Forest":
        return "🌲";
      case "Midnight":
        return "🌙";
      default:
        return "🎨";
    }
  };

  return (
    <div className="flex flex-col items-center gap-6">
      <div className="flex h-16 w-16 items-center justify-center rounded-full bg-primary/10">
        <Palette className="h-8 w-8 text-primary" />
      </div>
      <div className="space-y-2 text-center">
        <h2 className="text-2xl font-bold">Choose Your Theme</h2>
        <p className="mx-auto max-w-md text-muted-foreground">
          Pick a color theme for your library. You can always change this later
          in Settings.
        </p>
      </div>

      <div className="grid w-full max-w-2xl gap-4 sm:grid-cols-2">
        {builtInThemes.map((theme) => {
          const isSelected = selectedTheme.name === theme.name;
          return (
            <Card
              key={theme.name}
              className={cn(
                "cursor-pointer transition-all hover:shadow-md",
                isSelected &&
                "ring-2 ring-primary ring-offset-2 ring-offset-background",
              )}
              onClick={() => handleThemeSelect(theme)}
            >
              <CardContent className="p-4">
                <div className="flex items-center gap-3">
                  <span className="text-2xl">{themeIcon(theme.name)}</span>
                  <div className="flex-1">
                    <div className="flex items-center gap-2">
                      <h3 className="font-semibold">{theme.name}</h3>
                      {isSelected && <Check className="h-4 w-4 text-primary" />}
                    </div>
                    {/* Color preview */}
                    <div className="mt-2 flex gap-1.5">
                      {[
                        theme.colors.primary,
                        theme.colors.secondary,
                        theme.colors.accent,
                        theme.colors.background,
                        theme.colors.foreground,
                      ].map((color, i) => (
                        <div
                          key={i}
                          className="h-6 w-6 rounded-full border border-black/10"
                          style={{ backgroundColor: color }}
                        />
                      ))}
                    </div>
                  </div>
                </div>
              </CardContent>
            </Card>
          );
        })}
      </div>

      <div className="flex gap-3">
        <Button variant="outline" onClick={onBack}>
          <ChevronLeft className="mr-2 h-4 w-4" />
          Back
        </Button>
        <Button onClick={() => mutation.mutate()} disabled={mutation.isPending}>
          {mutation.isPending ? (
            <>
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              Saving...
            </>
          ) : saved ? (
            <>
              <Check className="mr-2 h-4 w-4" />
              Saved!
            </>
          ) : (
            <>
              Save & Continue
              <ChevronRight className="ml-2 h-4 w-4" />
            </>
          )}
        </Button>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Step 8: Complete
// ---------------------------------------------------------------------------

function CompleteStep({
  completedSteps,
  skippedSteps,
  onFinish,
  onBack,
  isFinishing,
}: {
  completedSteps: Set<string>;
  skippedSteps: Set<string>;
  onFinish: () => void;
  onBack: () => void;
  isFinishing: boolean;
}) {
  // All steps except welcome and complete (which are always "done")
  const configurableSteps = STEPS.filter(
    (s) => s.id !== "welcome" && s.id !== "complete",
  );

  return (
    <div className="flex flex-col items-center gap-6">
      <div className="flex h-24 w-24 items-center justify-center rounded-full bg-primary/10">
        <Sparkles className="h-12 w-12 text-primary" />
      </div>
      <div className="space-y-2 text-center">
        <h2 className="text-3xl font-bold">You're All Set!</h2>
        <p className="mx-auto max-w-md text-muted-foreground">
          Here's a summary of your setup. You can always adjust these settings
          later.
        </p>
      </div>

      <Card className="w-full max-w-md">
        <CardContent className="space-y-3 p-6">
          {configurableSteps.map((step) => {
            const StepIcon = step.icon;
            const wasCompleted = completedSteps.has(step.id);
            const wasSkipped = skippedSteps.has(step.id);

            return (
              <div key={step.id} className="flex items-center gap-3">
                <StepIcon className="h-4 w-4 shrink-0 text-muted-foreground" />
                <span className="flex-1 text-sm">{step.label}</span>
                {wasCompleted ? (
                  <Badge variant="default" className="gap-1">
                    <Check className="h-3 w-3" />
                    Done
                  </Badge>
                ) : wasSkipped ? (
                  <Badge
                    variant="outline"
                    className="gap-1 text-muted-foreground"
                  >
                    <SkipForward className="h-3 w-3" />
                    Skipped
                  </Badge>
                ) : (
                  <span className="text-sm text-muted-foreground">--</span>
                )}
              </div>
            );
          })}
        </CardContent>
      </Card>

      <div className="flex gap-3">
        <Button variant="outline" onClick={onBack}>
          <ChevronLeft className="mr-2 h-4 w-4" />
          Back
        </Button>
        <Button size="lg" onClick={onFinish} disabled={isFinishing}>
          {isFinishing ? (
            <>
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              Finishing...
            </>
          ) : (
            <>
              Go to Dashboard
              <ChevronRight className="ml-2 h-4 w-4" />
            </>
          )}
        </Button>
      </div>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Main Wizard Component
// ---------------------------------------------------------------------------

function SetupWizard() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  // Fetch wizard state from backend (may 404 on first run)
  const { data: wizardData, isLoading: wizardLoading } = useQuery({
    queryKey: ["config", "wizard"],
    queryFn: getWizardState,
    retry: false,
  });

  const serverWizardState = wizardData?.data;
  const initialStepIndex = useMemo(() => {
    if (!serverWizardState) {
      return 0;
    }
    const idx = STEPS.findIndex((s) => s.id === serverWizardState.currentStep);
    return idx >= 0 ? idx : 0;
  }, [serverWizardState]);
  const initialCompletedSteps = useMemo(() => {
    const completed = new Set<string>();
    for (const [key, value] of Object.entries(serverWizardState?.stepData ?? {})) {
      if (value === "completed") {
        completed.add(key);
      }
    }
    return completed;
  }, [serverWizardState?.stepData]);
  const initialSkippedSteps = useMemo(() => {
    const skipped = new Set<string>();
    for (const [key, value] of Object.entries(serverWizardState?.stepData ?? {})) {
      if (value === "skipped") {
        skipped.add(key);
      }
    }
    return skipped;
  }, [serverWizardState?.stepData]);

  const [currentStepOverride, setCurrentStepOverride] = useState<number | null>(null);
  const [completedStepsOverride, setCompletedStepsOverride] = useState<Set<string> | null>(null);
  const [skippedStepsOverride, setSkippedStepsOverride] = useState<Set<string> | null>(null);

  const currentStepIndex = currentStepOverride ?? initialStepIndex;
  const completedSteps = completedStepsOverride ?? initialCompletedSteps;
  const skippedSteps = skippedStepsOverride ?? initialSkippedSteps;

  useEffect(() => {
    if (serverWizardState?.completed) {
      navigate("/", { replace: true });
    }
  }, [serverWizardState?.completed, navigate]);

  // Save step progress to backend
  const stepMutation = useMutation({
    mutationFn: ({
      step,
      stepData,
    }: {
      step: string;
      stepData: Record<string, unknown>;
    }) => updateWizardStep(step, stepData),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["config", "wizard"] });
    },
    onError: (err: Error) => {
      console.error("Failed to save wizard step:", err.message);
    },
  });

  // Finish wizard mutation
  const finishMutation = useMutation({
    mutationFn: async () => {
      const stepData: Record<string, unknown> = {};
      for (const step of STEPS) {
        if (completedSteps.has(step.id)) {
          stepData[step.id] = "completed";
        } else if (skippedSteps.has(step.id)) {
          stepData[step.id] = "skipped";
        }
      }
      await updateWizardStep("complete", stepData);
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["config"] });
      navigate("/", { replace: true });
    },
    onError: (err: Error) => {
      console.error("Failed to complete wizard:", err.message);
    },
  });

  const goToStep = useCallback(
    (index: number, overrideCompleted?: Set<string>, overrideSkipped?: Set<string>) => {
      setCurrentStepOverride(index);
      const step = STEPS[index];
      const completed = overrideCompleted ?? completedSteps;
      const skipped = overrideSkipped ?? skippedSteps;
      // Save current step position to backend
      stepMutation.mutate({
        step: step.id,
        stepData: Object.fromEntries([
          ...Array.from(completed).map((s) => [s, "completed"]),
          ...Array.from(skipped).map((s) => [s, "skipped"]),
        ]),
      });
    },
    [stepMutation, completedSteps, skippedSteps],
  );

  const markCompletedAndNext = useCallback(() => {
    const currentStep = STEPS[currentStepIndex];
    const newCompleted = new Set(completedSteps);
    newCompleted.add(currentStep.id);
    const newSkipped = new Set(skippedSteps);
    newSkipped.delete(currentStep.id);
    setCompletedStepsOverride(newCompleted);
    setSkippedStepsOverride(newSkipped);
    if (currentStepIndex < STEPS.length - 1) {
      goToStep(currentStepIndex + 1, newCompleted, newSkipped);
    }
  }, [currentStepIndex, completedSteps, skippedSteps, goToStep]);

  const markSkippedAndNext = useCallback(() => {
    const currentStep = STEPS[currentStepIndex];
    const newSkipped = new Set(skippedSteps);
    newSkipped.add(currentStep.id);
    setSkippedStepsOverride(newSkipped);
    if (currentStepIndex < STEPS.length - 1) {
      goToStep(currentStepIndex + 1, completedSteps, newSkipped);
    }
  }, [currentStepIndex, completedSteps, skippedSteps, goToStep]);

  const goBack = useCallback(() => {
    if (currentStepIndex > 0) {
      goToStep(currentStepIndex - 1);
    }
  }, [currentStepIndex, goToStep]);

  if (
    wizardLoading &&
    currentStepOverride === null &&
    completedStepsOverride === null &&
    skippedStepsOverride === null
  ) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-background text-foreground">
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2 className="h-4 w-4 animate-spin" />
          Loading setup wizard...
        </div>
      </div>
    );
  }

  const currentStep = STEPS[currentStepIndex];

  // Render step content
  function renderStep() {
    switch (currentStep.id) {
      case "welcome":
        return <WelcomeStep onNext={markCompletedAndNext} />;
      case "data_directory":
        return (
          <DataDirectoryStep onNext={markCompletedAndNext} onBack={goBack} />
        );
      case "calibre":
        return (
          <CalibreStep
            onNext={markCompletedAndNext}
            onSkip={markSkippedAndNext}
            onBack={goBack}
          />
        );
      case "import":
        return (
          <ImportStep
            onNext={markCompletedAndNext}
            onSkip={markSkippedAndNext}
            onBack={goBack}
          />
        );
      case "external_apis":
        return (
          <ExternalAPIsStep
            onNext={markCompletedAndNext}
            onSkip={markSkippedAndNext}
            onBack={goBack}
          />
        );
      case "llm":
        return (
          <LLMSetupStep
            onNext={markCompletedAndNext}
            onSkip={markSkippedAndNext}
            onBack={goBack}
          />
        );
      case "theme":
        return <ThemeStep onNext={markCompletedAndNext} onBack={goBack} />;
      case "complete":
        return (
          <CompleteStep
            completedSteps={completedSteps}
            skippedSteps={skippedSteps}
            onFinish={() => finishMutation.mutate()}
            onBack={goBack}
            isFinishing={finishMutation.isPending}
          />
        );
      default:
        return null;
    }
  }

  return (
    <div className="flex min-h-screen flex-col bg-background text-foreground">
      {/* Progress stepper at top */}
      <ProgressStepper
        currentIndex={currentStepIndex}
        completedSteps={completedSteps}
      />

      {/* Main content area */}
      <div className="flex flex-1 items-center justify-center px-4 pb-12">
        <div className="w-full max-w-2xl">{renderStep()}</div>
      </div>
    </div>
  );
}

export default SetupWizard;
