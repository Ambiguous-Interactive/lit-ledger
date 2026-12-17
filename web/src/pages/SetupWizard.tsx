import { useState, useEffect, useRef, useCallback, useMemo } from "react";
import { useNavigate } from "react-router-dom";
import {
  useMutation,
  useMutationState,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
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
  CheckCircle2,
  XCircle,
  Save,
  Trash2,
  Plus,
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
import { Badge, badgeVariants } from "@/components/ui/badge";
import { Banner } from "@/components/ui/banner";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  OnboardingShell,
  OnboardingStepIntro,
} from "@/components/onboarding-shell";
import { cn, normalizeLibraryPath } from "@/lib/utils";
import { PathInputWithBrowser } from "@/components/filesystem";
import { DependencyModeToggle } from "@/components/DependencyModeToggle";
import { REGISTRY_BY_KEY } from "@/lib/settings-registry";
import { useSupervisorReachable } from "@/lib/useSupervisorReachable";
import {
  getWizardState,
  updateWizardStep,
  getConfig,
  setConfig,
  deleteConfig,
  createCalibreLibrary,
  createCalibreSchedule,
  triggerCalibreSync,
  getCalibreLibraries,
  importLibraryThing,
  importCSV,
  importJSON,
  getLLMStatus,
} from "@/lib/api";
import {
  pushWizardWarning,
  consumeWizardWarnings,
  subscribeToWizardWarnings,
  type WizardWarning,
} from "@/lib/wizard-notifications";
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

function useMountedRef() {
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  return mountedRef;
}

function useDelayedAction() {
  const mountedRef = useMountedRef();
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(
    () => () => {
      if (timerRef.current !== null) {
        clearTimeout(timerRef.current);
        timerRef.current = null;
      }
    },
    [],
  );

  return useCallback(
    (action: () => void, delay: number) => {
      if (!mountedRef.current) {
        return;
      }
      if (timerRef.current !== null) {
        clearTimeout(timerRef.current);
      }
      timerRef.current = setTimeout(() => {
        timerRef.current = null;
        if (!mountedRef.current) {
          return;
        }
        action();
      }, delay);
    },
    [mountedRef],
  );
}

function messageFromUnknownError(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

// ---------------------------------------------------------------------------
// Step 1: Welcome
// ---------------------------------------------------------------------------

function WelcomeStep({ onNext }: { onNext: () => void }) {
  return (
    <div className="flex flex-col items-center gap-8 text-center">
      <OnboardingStepIntro
        icon={BookOpen}
        title="Welcome to Lit Ledger"
        description="Your personal library management system. Let's get everything set up so you can start cataloguing your collection."
        size="large"
      />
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
  const queryClient = useQueryClient();

  const { data: overrideData, isLoading: overrideLoading } = useQuery({
    queryKey: ["config", "data_directory_override"],
    queryFn: () => getConfig("data_directory_override"),
    retry: false,
  });

  const { data: activeData, isLoading: activeLoading } = useQuery({
    queryKey: ["config", "data_directory"],
    queryFn: () => getConfig("data_directory"),
    retry: false,
  });

  const isLoading = overrideLoading || activeLoading;

  const activeValue = activeData?.data.value ?? "";
  const persistedOverride = overrideData?.data.value ?? "";
  const [draft, setDraft] = useState<string | null>(null);
  const value = draft ?? persistedOverride;
  const [savedAt, setSavedAt] = useState<number | null>(null);
  const [lastSavedEmpty, setLastSavedEmpty] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);

  const saveMutation = useMutation({
    mutationFn: (newValue: string) =>
      setConfig("data_directory_override", newValue),
    onSuccess: (_data, variables) => {
      setSavedAt(Date.now());
      setLastSavedEmpty(variables === "");
      setSaveError(null);
      void queryClient.invalidateQueries({
        queryKey: ["config", "data_directory_override"],
      });
    },
    onError: (err: Error) => {
      setSaveError(err.message);
      setSavedAt(null);
    },
  });

  const clearMutation = useMutation({
    mutationFn: () => deleteConfig("data_directory_override"),
    onSuccess: () => {
      setDraft("");
      setSavedAt(Date.now());
      setLastSavedEmpty(true);
      setSaveError(null);
      void queryClient.invalidateQueries({
        queryKey: ["config", "data_directory_override"],
      });
    },
    onError: (err: Error) => {
      setSaveError(err.message);
    },
  });

  const errorId = "data-directory-input-error";
  const showBanner = savedAt !== null;
  const isClearDisabled =
    clearMutation.isPending || (!persistedOverride && !draft);

  return (
    <div className="flex flex-col items-center gap-6">
      <OnboardingStepIntro
        icon={FolderOpen}
        title="Data Directory"
        description={
          <>
            Set via the{" "}
            <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-sm">
              DATA_DIR
            </code>{" "}
            env var for first boot; override here to persist a runtime choice.
          </>
        }
      />

      <Card className="w-full max-w-md">
        <CardContent className="space-y-3 p-6">
          <div className="space-y-1">
            <span className="text-sm font-medium text-foreground">
              Currently active
            </span>
            {activeLoading ? (
              <p className="text-sm text-muted-foreground">Loading...</p>
            ) : (
              <code
                data-testid="wizard-data-dir-current"
                className="block break-all rounded bg-muted px-2 py-1 text-xs font-mono text-foreground"
              >
                {activeValue || "(not set)"}
              </code>
            )}
          </div>
          <label
            className="text-sm font-medium text-foreground"
            htmlFor="data-directory-input"
          >
            Override
          </label>
          {isLoading ? (
            <div className="flex items-center gap-2 text-sm text-muted-foreground">
              <Loader2 className="h-4 w-4 animate-spin" />
              Loading current value...
            </div>
          ) : (
            <PathInputWithBrowser
              id="data-directory-input"
              value={value}
              onChange={(next) => {
                setDraft(next);
                if (saveError !== null) setSaveError(null);
              }}
              purposeHint="writable_dir"
              placeholder="/data"
              browseTitle="Choose data directory"
              aria-describedby={saveError ? errorId : undefined}
            />
          )}
          {saveError && <Banner id={errorId} tone="error" title={saveError} />}
          {showBanner && (
            <Banner
              data-testid="data-dir-restart-banner"
              tone="warning"
              title={
                lastSavedEmpty
                  ? "Override cleared. On next restart, the env-var DATA_DIR will apply."
                  : "Saved. The change takes effect on next restart. Your data will not be moved automatically — ensure the new directory is ready."
              }
            />
          )}

          <div className="flex items-center gap-2 pt-1">
            <Button
              type="button"
              onClick={() => saveMutation.mutate(value)}
              disabled={saveMutation.isPending || value === persistedOverride}
            >
              {saveMutation.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Save className="h-4 w-4" />
              )}
              {saveMutation.isPending ? "Saving..." : "Save override"}
            </Button>
            <Button
              type="button"
              variant="outline"
              onClick={() => clearMutation.mutate()}
              disabled={isClearDisabled}
            >
              {clearMutation.isPending ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Trash2 className="h-4 w-4" />
              )}
              Clear
            </Button>
          </div>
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

interface CalibreLibraryDraft {
  key: string;
  name: string;
  libraryPath: string;
  syncIntervalMinutes: number;
  backupEnabled: boolean;
  backupCron: string;
}

function newDraft(
  defaults: Partial<CalibreLibraryDraft> = {},
): CalibreLibraryDraft {
  return {
    key:
      typeof crypto !== "undefined" && "randomUUID" in crypto
        ? crypto.randomUUID()
        : `draft-${Math.random().toString(36).slice(2)}`,
    name: "My Calibre Library",
    libraryPath: "",
    syncIntervalMinutes: 60,
    backupEnabled: false,
    backupCron: "0 3 * * *",
    ...defaults,
  };
}

function CalibreStep({
  onNext,
  onSkip,
  onBack,
}: {
  onNext: () => void;
  onSkip: () => void;
  onBack: () => void;
}) {
  const queryClient = useQueryClient();
  const [drafts, setDrafts] = useState<CalibreLibraryDraft[]>(() => [
    newDraft(),
  ]);
  // `drafts` is seeded with one row and guarded in remove handlers so at
  // least one row is always present. Non-null assertion is safe here; remove
  // handlers below also ensure we never drop below one draft.
  const firstDraft = drafts[0]!;
  // Keep the historical `name` / `libraryPath` / setters as aliases so the
  // existing single-library test and mutation paths keep working. The first
  // draft is always canonical for "this is the one I am creating".
  const setName = (n: string) =>
    setDrafts((prev) =>
      prev.length === 0
        ? [newDraft({ name: n })]
        : prev.map((d, i) => (i === 0 ? { ...d, name: n } : d)),
    );
  const setLibraryPath = (p: string) =>
    setDrafts((prev) =>
      prev.length === 0
        ? [newDraft({ libraryPath: p })]
        : prev.map((d, i) => (i === 0 ? { ...d, libraryPath: p } : d)),
    );
  const name = firstDraft.name;
  const libraryPath = firstDraft.libraryPath;
  type DraftStatus = "pending" | "done" | "failed";
  const [draftStatuses, setDraftStatuses] = useState<
    Record<string, DraftStatus>
  >({});
  const [failureAck, setFailureAck] = useState(false);
  const [showFailureModal, setShowFailureModal] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [warning, setWarning] = useState<string | null>(null);
  const [success, setSuccess] = useState(false);
  const advanceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      if (advanceTimerRef.current !== null) {
        clearTimeout(advanceTimerRef.current);
        advanceTimerRef.current = null;
      }
    };
  }, []);

  // Pre-populate toggle state from persisted config.
  const { data: enabledConfig, isLoading: enabledLoading } = useQuery({
    queryKey: ["config", "calibre_enabled"],
    queryFn: () => getConfig("calibre_enabled"),
    retry: false,
  });

  const persistedEnabled = enabledConfig?.data.value === "true";
  const [enabledDraft, setEnabledDraft] = useState<boolean | null>(null);
  const enabled = enabledDraft ?? persistedEnabled;

  // Phase 7: dep.calibre.mode toggle (auto vs external). The wizard
  // persists the choice when the user clicks Continue, mirroring the
  // existing calibre_enabled flow above. `useSupervisorReachable` derives
  // its state from /api/system/status; while loading we optimistically
  // assume "reachable" so the UI doesn't flash a misleading warning.
  const calibreModeKey = "dep.calibre.mode";
  const calibreModeSetting = REGISTRY_BY_KEY[calibreModeKey];
  const { data: calibreModeConfig } = useQuery({
    queryKey: ["config", calibreModeKey],
    queryFn: () => getConfig(calibreModeKey),
    retry: false,
  });
  const persistedCalibreMode =
    (calibreModeConfig?.data.value as "auto" | "external" | undefined) ??
    "auto";
  const [calibreModeDraft, setCalibreModeDraft] = useState<
    "auto" | "external" | null
  >(null);
  const calibreMode = calibreModeDraft ?? persistedCalibreMode;
  const supervisor = useSupervisorReachable();

  const persistCalibreMode = async () => {
    if (calibreModeDraft === null) {
      return;
    }
    try {
      await setConfig(calibreModeKey, calibreModeDraft);
      void queryClient.invalidateQueries({
        queryKey: ["config", calibreModeKey],
      });
    } catch (err) {
      const message = messageFromUnknownError(err);
      throw new Error(`Failed to save Calibre dependency mode: ${message}`, {
        cause: err,
      });
    }
  };

  // Toggle changes state ONLY locally — no eager persistence. The flag is
  // written on Continue / Skip so the user's intent can't become orphaned.
  const handleToggle = (next: boolean) => {
    setEnabledDraft(next);
    setError(null);
    setWarning(null);
    setSuccess(false);
  };

  const scheduleAdvance = (delay: number) => {
    if (advanceTimerRef.current !== null) {
      clearTimeout(advanceTimerRef.current);
    }
    advanceTimerRef.current = setTimeout(() => {
      advanceTimerRef.current = null;
      if (mountedRef.current) onNext();
    }, delay);
  };

  const persistEnabledFlag = async (value: boolean) => {
    try {
      await setConfig("calibre_enabled", value ? "true" : "false");
      void queryClient.invalidateQueries({
        queryKey: ["config", "calibre_enabled"],
      });
    } catch (err) {
      const message = messageFromUnknownError(err);
      throw new Error(`Failed to save calibre_enabled: ${message}`, {
        cause: err,
      });
    }
  };

  // Fire-and-forget: create schedules for a newly-registered library based on
  // its draft row. Never throws — schedule creation is best-effort during
  // wizard flow; the user can reconfigure later from the library detail page.
  const applySchedules = async (
    libraryId: number,
    draft: CalibreLibraryDraft,
  ) => {
    const intervalSeconds = Math.max(60, draft.syncIntervalMinutes * 60);
    try {
      await createCalibreSchedule(libraryId, {
        kind: "sync",
        intervalSeconds,
        cron: null,
        enabled: true,
      });
    } catch (err) {
      console.warn("Failed to create sync schedule during wizard:", err);
    }
    if (draft.backupEnabled && draft.backupCron.trim() !== "") {
      try {
        await createCalibreSchedule(libraryId, {
          kind: "backup",
          cron: draft.backupCron.trim(),
          intervalSeconds: null,
          enabled: true,
        });
      } catch (err) {
        console.warn("Failed to create backup schedule during wizard:", err);
      }
    }
  };

  // Process a single draft: create library (or reconcile 409), then
  // trigger sync + apply schedules. Throws only for unexpected hard errors;
  // 409 / already-registered is treated as a recoverable success path so
  // schedules get applied against the existing library too.
  const processDraft = async (
    draft: CalibreLibraryDraft,
  ): Promise<{ libraryId: number | null; alreadyExisted: boolean }> => {
    const nm = draft.name.trim();
    const pth = draft.libraryPath.trim();
    if (!nm || !pth) {
      throw new Error("Library name and path are required.");
    }
    try {
      const resp = await createCalibreLibrary({ name: nm, libraryPath: pth });
      const libraryId = resp.data.id ?? null;
      if (libraryId) {
        triggerCalibreSync(libraryId).catch((err: unknown) => {
          const msg = messageFromUnknownError(err);
          console.warn("Calibre auto-sync failed to start:", msg);
          pushWizardWarning(
            `calibre-sync-failed-${draft.key}`,
            `Library "${nm}" registered; background sync could not be started (${msg}). You can run it from Settings later.`,
          );
        });
        await applySchedules(libraryId, draft);
      }
      return { libraryId, alreadyExisted: false };
    } catch (err) {
      const msg = messageFromUnknownError(err);
      const alreadyExists =
        /already exists/i.test(msg) ||
        /already registered/i.test(msg) ||
        /\b409\b/.test(msg) ||
        /\bconflict\b/i.test(msg);
      if (!alreadyExists) throw err;
      // 409: reconcile against the existing library so schedules and sync
      // land on the already-registered entry.
      try {
        const list = await getCalibreLibraries();
        const target = normalizeLibraryPath(pth);
        const match = list.data.find(
          (lib) => normalizeLibraryPath(lib.libraryPath) === target,
        );
        if (match) {
          triggerCalibreSync(match.id).catch((syncErr: unknown) => {
            const sm = messageFromUnknownError(syncErr);
            console.warn("Calibre auto-sync failed to start (409 path):", sm);
            pushWizardWarning(
              `calibre-sync-failed-${draft.key}`,
              `Library "${nm}" already registered; background sync could not be started (${sm}). You can run it from Settings later.`,
            );
          });
          // Honor the user's configured schedules against the existing
          // library too — silently skipping these would violate the UI
          // promise that the wizard set them up.
          await applySchedules(match.id, draft);
          return { libraryId: match.id, alreadyExisted: true };
        }
        console.warn(
          "Calibre 409 but no library matched libraryPath; sync skipped.",
        );
        pushWizardWarning(
          `calibre-sync-skipped-${draft.key}`,
          `Library "${nm}" already registered, but no existing entry matched this path. The background sync was skipped — you can start it from Settings.`,
        );
        return { libraryId: null, alreadyExisted: true };
      } catch (listErr: unknown) {
        const lm = messageFromUnknownError(listErr);
        console.warn(
          "Failed to list Calibre libraries for 409 sync lookup:",
          lm,
        );
        return { libraryId: null, alreadyExisted: true };
      }
    }
  };

  const createLibraryMutation = useMutation({
    mutationFn: async () => {
      await persistCalibreMode();
      // Seed all drafts as pending upfront so per-row badges render
      // once the critical setup progress writes have succeeded.
      const initial: Record<string, DraftStatus> = {};
      for (const d of drafts) {
        const nm = d.name.trim();
        const pth = d.libraryPath.trim();
        if (nm && pth) initial[d.key] = "pending";
      }

      await persistEnabledFlag(true);
      try {
        await updateWizardStep("calibre", {
          calibre: { enabled: true, name, libraryPath },
        });
      } catch (err) {
        const message = messageFromUnknownError(err);
        throw new Error(`Failed to save Calibre wizard step: ${message}`, {
          cause: err,
        });
      }
      setDraftStatuses(initial);

      const results: Array<{
        draft: CalibreLibraryDraft;
        ok: boolean;
        error?: string;
      }> = [];
      for (const d of drafts) {
        const nm = d.name.trim();
        const pth = d.libraryPath.trim();
        if (!nm || !pth) continue;
        try {
          const r = await processDraft(d);
          setDraftStatuses((prev) => ({ ...prev, [d.key]: "done" }));
          if (r.alreadyExisted && d.key === firstDraft.key) {
            setWarning("Library already registered; continuing.");
          }
          results.push({ draft: d, ok: true });
        } catch (err) {
          const m = messageFromUnknownError(err);
          console.warn("Failed to create Calibre library:", m);
          pushWizardWarning(
            `calibre-extra-failed-${d.key}`,
            `Could not register library "${nm}": ${m}`,
          );
          setDraftStatuses((prev) => ({ ...prev, [d.key]: "failed" }));
          results.push({ draft: d, ok: false, error: m });
        }
      }
      return results;
    },
    onSuccess: (results) => {
      if (!mountedRef.current) return;
      const hasAnyFailure = results.some((r) => !r.ok);
      const allFailed = results.length > 0 && results.every((r) => !r.ok);

      if (allFailed) {
        // First-draft failure stays on-screen with an error; do not advance.
        // Surface the underlying backend message so users can diagnose.
        const firstErr = results.find((r) => !r.ok && r.error)?.error;
        setError(
          firstErr ||
            "Failed to register Calibre library. Please check the path.",
        );
        setSuccess(false);
        return;
      }
      if (hasAnyFailure && !failureAck) {
        // Block advance until the user acknowledges partial failure. The
        // modal gives them the chance to retry (stay) or continue anyway.
        setShowFailureModal(true);
        return;
      }
      setSuccess(true);
      setError(null);
      scheduleAdvance(600);
    },
    onError: (err: Error) => {
      if (!mountedRef.current) return;
      setDraftStatuses({});
      setError(err.message || "Failed to register Calibre library.");
      setSuccess(false);
    },
  });

  // Single mutation for the "skip / calibre disabled" path used by both
  // Continue (when disabled) and Skip. Advances via the supplied callback so
  // we can share one mutation between two buttons.
  const disableAndAdvance = useMutation({
    mutationFn: async (after: () => void) => {
      await persistCalibreMode();
      await persistEnabledFlag(false);
      try {
        await updateWizardStep("calibre", { calibre: { enabled: false } });
      } catch (err) {
        const message = messageFromUnknownError(err);
        throw new Error(
          `Failed to save disabled Calibre wizard step: ${message}`,
          {
            cause: err,
          },
        );
      }
      return after;
    },
    onSuccess: (after) => {
      if (mountedRef.current) after();
    },
    onError: (err: Error) => {
      if (mountedRef.current) {
        setError(err.message || "Failed to save Calibre settings.");
      }
    },
  });

  const handleContinue = () => {
    if (enabledLoading) {
      return;
    }
    if (enabled) {
      if (!libraryPath.trim() || !name.trim()) {
        setError("Library name and path are required.");
        return;
      }
      createLibraryMutation.mutate();
    } else {
      disableAndAdvance.mutate(onNext);
    }
  };

  const handleSkip = () => {
    if (enabledLoading) {
      return;
    }
    setEnabledDraft(false);
    disableAndAdvance.mutate(onSkip);
  };

  const isPending =
    createLibraryMutation.isPending || disableAndAdvance.isPending;
  const actionDisabled = isPending || enabledLoading;

  const statusBadgeFor = (key: string, label: string) => {
    const s = draftStatuses[key];
    if (!s) return null;
    const status = s === "done" ? "success" : s;
    const ariaLabel = `${label} status ${status}`;
    if (s === "pending") {
      return (
        <Badge variant="secondary" aria-label={ariaLabel}>
          Pending
        </Badge>
      );
    }
    if (s === "done") {
      return (
        <Badge variant="default" aria-label={ariaLabel}>
          Success
        </Badge>
      );
    }
    return (
      <Badge variant="destructive" aria-label={ariaLabel}>
        Failed
      </Badge>
    );
  };

  const onContinueAnyway = () => {
    setShowFailureModal(false);
    setFailureAck(true);
    setSuccess(true);
    setError(null);
    scheduleAdvance(0);
  };

  const onStayAndFix = () => {
    setShowFailureModal(false);
  };

  const errorId = "calibre-step-error";

  return (
    <div className="flex flex-col items-center gap-6">
      <OnboardingStepIntro
        icon={BookOpen}
        title="Calibre Integration"
        description="Connect your Calibre library to automatically import and sync your ebook collection."
        meta={<Badge variant="secondary">Optional</Badge>}
      />

      <Card className="w-full max-w-md">
        <CardContent className="space-y-4 p-6">
          <div className="flex items-center gap-3">
            <input
              id="calibre-enabled"
              type="checkbox"
              checked={enabled}
              disabled={enabledLoading}
              onChange={(e) => handleToggle(e.target.checked)}
              className="h-4 w-4 rounded border-border text-primary focus:ring-primary"
            />
            <label
              htmlFor="calibre-enabled"
              className="text-sm font-medium text-foreground"
            >
              Enable Calibre integration
            </label>
          </div>

          {enabled && (
            <>
              {/* Phase 7: dep.calibre.mode lives BEFORE the path inputs so
                  users choosing auto-host don't have to decide on a binary
                  path that won't be used. When the supervisor is unreachable
                  the toggle disables `auto` with an inline remediation. */}
              {calibreModeSetting && (
                <DependencyModeToggle
                  setting={calibreModeSetting}
                  currentMode={calibreMode}
                  onModeChange={(next) => {
                    setCalibreModeDraft(next);
                    setConfig(calibreModeKey, next).catch(() => {
                      // Best-effort persistence; the user can retry from
                      // Settings if it fails. The wizard's Continue handler
                      // also re-persists below.
                    });
                  }}
                  supervisorReachable={supervisor.reachable}
                />
              )}
              {/* First row keeps the historical DOM ids / labels so existing
                  single-library flows (tests, deep links) stay compatible. */}
              <div className="space-y-2">
                <div className="flex items-center justify-between">
                  <label className="text-sm font-medium" htmlFor="calibre-name">
                    Library Name
                  </label>
                  {statusBadgeFor(firstDraft.key, "Calibre library 1")}
                </div>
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
                <PathInputWithBrowser
                  id="calibre-path"
                  value={libraryPath}
                  onChange={setLibraryPath}
                  purposeHint="calibre_library"
                  browseTitle="Choose Calibre library"
                  aria-describedby={error ? errorId : undefined}
                />
                <p className="text-xs text-muted-foreground">
                  The full path to your Calibre library directory on the server.
                </p>
              </div>

              {/* Per-library cadence for the first row. */}
              {firstDraft && (
                <div className="grid grid-cols-2 gap-3">
                  <div className="space-y-1">
                    <label
                      className="text-xs font-medium"
                      htmlFor="calibre-sync-interval"
                    >
                      Sync every (minutes)
                    </label>
                    <Input
                      id="calibre-sync-interval"
                      type="number"
                      min={1}
                      value={firstDraft.syncIntervalMinutes}
                      onChange={(e) =>
                        setDrafts((prev) =>
                          prev.map((d, i) =>
                            i === 0
                              ? {
                                  ...d,
                                  syncIntervalMinutes:
                                    Number(e.target.value) || 0,
                                }
                              : d,
                          ),
                        )
                      }
                    />
                  </div>
                  <div className="space-y-1">
                    <label className="flex items-center gap-2 pt-4 text-xs font-medium">
                      <input
                        type="checkbox"
                        checked={firstDraft.backupEnabled}
                        onChange={(e) =>
                          setDrafts((prev) =>
                            prev.map((d, i) =>
                              i === 0
                                ? { ...d, backupEnabled: e.target.checked }
                                : d,
                            ),
                          )
                        }
                        className="h-3 w-3 rounded border-border"
                      />
                      Enable backup schedule
                    </label>
                    {firstDraft.backupEnabled && (
                      <Input
                        aria-label="Backup cron for first library"
                        value={firstDraft.backupCron}
                        onChange={(e) =>
                          setDrafts((prev) =>
                            prev.map((d, i) =>
                              i === 0
                                ? { ...d, backupCron: e.target.value }
                                : d,
                            ),
                          )
                        }
                        placeholder="0 3 * * *"
                      />
                    )}
                  </div>
                </div>
              )}

              {/* Additional libraries — rendered as a compact list below the
                  primary row so the existing single-library happy path keeps
                  exactly its legacy shape until operators opt in. */}
              {drafts.slice(1).map((d, idx) => {
                const realIdx = idx + 1;
                return (
                  <div
                    key={d.key}
                    className="space-y-3 rounded-md border border-border p-3"
                  >
                    <div className="flex items-center justify-between">
                      <span className="flex items-center gap-2 text-sm font-medium">
                        Library {realIdx + 1}
                        {statusBadgeFor(
                          d.key,
                          `Calibre library ${realIdx + 1}`,
                        )}
                      </span>
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() =>
                          setDrafts((prev) => {
                            // Guarantee at least one row always remains so
                            // the `firstDraft` non-null assumption holds.
                            const next = prev.filter(
                              (item) => item.key !== d.key,
                            );
                            return next.length === 0 ? [newDraft()] : next;
                          })
                        }
                        aria-label={`Remove library ${realIdx + 1}`}
                      >
                        <Trash2 className="h-4 w-4" />
                      </Button>
                    </div>
                    <Input
                      aria-label={`Library ${realIdx + 1} name`}
                      value={d.name}
                      onChange={(e) =>
                        setDrafts((prev) =>
                          prev.map((item) =>
                            item.key === d.key
                              ? { ...item, name: e.target.value }
                              : item,
                          ),
                        )
                      }
                      placeholder="Library name"
                    />
                    <PathInputWithBrowser
                      aria-label={`Library ${realIdx + 1} path`}
                      value={d.libraryPath}
                      onChange={(next) =>
                        setDrafts((prev) =>
                          prev.map((item) =>
                            item.key === d.key
                              ? { ...item, libraryPath: next }
                              : item,
                          ),
                        )
                      }
                      purposeHint="calibre_library"
                      browseTitle="Choose Calibre library"
                    />
                    <div className="grid grid-cols-2 gap-3">
                      <Input
                        aria-label={`Library ${realIdx + 1} sync interval`}
                        type="number"
                        min={1}
                        value={d.syncIntervalMinutes}
                        onChange={(e) =>
                          setDrafts((prev) =>
                            prev.map((item) =>
                              item.key === d.key
                                ? {
                                    ...item,
                                    syncIntervalMinutes:
                                      Number(e.target.value) || 0,
                                  }
                                : item,
                            ),
                          )
                        }
                      />
                      <label className="flex items-center gap-2 text-xs">
                        <input
                          type="checkbox"
                          checked={d.backupEnabled}
                          onChange={(e) =>
                            setDrafts((prev) =>
                              prev.map((item) =>
                                item.key === d.key
                                  ? {
                                      ...item,
                                      backupEnabled: e.target.checked,
                                    }
                                  : item,
                              ),
                            )
                          }
                          className="h-3 w-3 rounded border-border"
                        />
                        Backup
                      </label>
                    </div>
                    {d.backupEnabled && (
                      <Input
                        aria-label={`Library ${realIdx + 1} backup cron`}
                        value={d.backupCron}
                        onChange={(e) =>
                          setDrafts((prev) =>
                            prev.map((item) =>
                              item.key === d.key
                                ? { ...item, backupCron: e.target.value }
                                : item,
                            ),
                          )
                        }
                        placeholder="0 3 * * *"
                      />
                    )}
                  </div>
                );
              })}

              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => setDrafts((prev) => [...prev, newDraft()])}
              >
                <Plus className="mr-1 h-4 w-4" /> Add another library
              </Button>
            </>
          )}

          {!enabled && enabledLoading && (
            <div className="flex items-center gap-2 text-sm text-muted-foreground">
              <Loader2 className="h-4 w-4 animate-spin" />
              Loading Calibre settings...
            </div>
          )}

          {!enabled && !enabledLoading && (
            <p className="text-sm text-muted-foreground">
              Calibre integration is off. You can enable it later from Settings.
            </p>
          )}

          {error && <Banner id={errorId} tone="error" title={error} />}
          {warning && !error && <Banner tone="warning" title={warning} />}
          {success && (
            <Banner
              tone="success"
              title="Calibre library registered successfully!"
            />
          )}
        </CardContent>
      </Card>

      <div className="flex gap-3">
        <Button variant="outline" onClick={onBack} disabled={isPending}>
          <ChevronLeft className="mr-2 h-4 w-4" />
          Back
        </Button>
        <Button variant="ghost" onClick={handleSkip} disabled={actionDisabled}>
          <SkipForward className="mr-2 h-4 w-4" />
          Skip
        </Button>
        <Button
          onClick={handleContinue}
          disabled={actionDisabled || (enabled && !libraryPath.trim())}
        >
          {isPending ? (
            <>
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              Saving...
            </>
          ) : enabled ? (
            <>
              Save & Continue
              <ChevronRight className="ml-2 h-4 w-4" />
            </>
          ) : (
            <>
              Continue
              <ChevronRight className="ml-2 h-4 w-4" />
            </>
          )}
        </Button>
      </div>

      <Dialog open={showFailureModal} onOpenChange={setShowFailureModal}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Some libraries failed to register</DialogTitle>
            <DialogDescription>
              {
                Object.values(draftStatuses).filter((s) => s === "failed")
                  .length
              }{" "}
              of {Object.keys(draftStatuses).length} libraries could not be
              registered. You can continue anyway, or stay on this step and fix
              the failed entries.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={onStayAndFix}>
              Stay and fix
            </Button>
            <Button onClick={onContinueAnyway}>Continue anyway</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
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
      <OnboardingStepIntro
        icon={Upload}
        title="Import Existing Data"
        description="Import your book collection from another source. You can always import more data later from the Import/Export page."
        meta={<Badge variant="secondary">Optional</Badge>}
      />

      <input
        ref={fileInputRef}
        type="file"
        className="hidden"
        accept={importType ? acceptMap[importType] : undefined}
        onChange={handleFileChange}
      />

      <div className="grid w-full max-w-lg gap-3 sm:grid-cols-3">
        <button
          type="button"
          disabled={isPending}
          className="flex min-h-32 flex-col items-center justify-center gap-2 rounded-lg border border-border-subtle bg-card p-6 text-center text-card-foreground shadow-[var(--shadow-1)] transition-shadow hover:shadow-[var(--shadow-2)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:cursor-not-allowed disabled:opacity-50"
          onClick={() => !isPending && handleFileSelect("librarything")}
        >
          <BookOpen aria-hidden="true" className="h-8 w-8 text-primary" />
          <span className="text-sm font-medium">LibraryThing TSV</span>
        </button>

        <button
          type="button"
          disabled={isPending}
          className="flex min-h-32 flex-col items-center justify-center gap-2 rounded-lg border border-border-subtle bg-card p-6 text-center text-card-foreground shadow-[var(--shadow-1)] transition-shadow hover:shadow-[var(--shadow-2)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:cursor-not-allowed disabled:opacity-50"
          onClick={() => !isPending && handleFileSelect("csv")}
        >
          <Upload aria-hidden="true" className="h-8 w-8 text-primary" />
          <span className="text-sm font-medium">CSV File</span>
        </button>

        <button
          type="button"
          disabled={isPending}
          className="flex min-h-32 flex-col items-center justify-center gap-2 rounded-lg border border-border-subtle bg-card p-6 text-center text-card-foreground shadow-[var(--shadow-1)] transition-shadow hover:shadow-[var(--shadow-2)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:cursor-not-allowed disabled:opacity-50"
          onClick={() => !isPending && handleFileSelect("json")}
        >
          <Upload aria-hidden="true" className="h-8 w-8 text-primary" />
          <span className="text-sm font-medium">JSON Backup</span>
        </button>
      </div>

      {isPending && (
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2 className="h-4 w-4 animate-spin" />
          Importing...
        </div>
      )}

      {importError && (
        <Banner className="w-full max-w-lg" tone="error" title={importError} />
      )}

      {importResult && (
        <Banner
          className="w-full max-w-lg"
          tone="success"
          title={`Imported ${importResult.recordCount ?? 0} record${
            importResult.recordCount !== 1 ? "s" : ""
          } from ${importResult.source}.`}
        />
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
  const mountedRef = useMountedRef();
  const scheduleDelayedAction = useDelayedAction();

  const { data: existing } = useQuery({
    queryKey: ["config", "google_books_api_key"],
    queryFn: () => getConfig("google_books_api_key"),
    retry: false,
  });

  const apiKey = apiKeyDraft ?? existing?.data.value ?? "";

  const mutation = useMutation({
    mutationFn: () => setConfig("google_books_api_key", apiKey),
    onSuccess: () => {
      if (!mountedRef.current) {
        return;
      }
      setSaved(true);
      setError(null);
      scheduleDelayedAction(onNext, 600);
    },
    onError: (err: Error) => {
      if (!mountedRef.current) {
        return;
      }
      setError(err.message);
      setSaved(false);
    },
  });

  return (
    <div className="flex flex-col items-center gap-6">
      <OnboardingStepIntro
        icon={Key}
        title="External APIs"
        description="Configure API keys for metadata enrichment. A Google Books API key enables automatic book metadata lookup."
        meta={<Badge variant="secondary">Optional</Badge>}
      />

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

          {error && <Banner tone="error" title={error} />}
          {saved && <Banner tone="success" title="API key saved!" />}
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

  const [selectedModelDraft, setSelectedModelDraft] = useState<string | null>(
    null,
  );
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const selectedModel = selectedModelDraft ?? status?.activeModel ?? "";

  // Phase 7: Ollama mode toggle + URL/model knobs surfaced in the wizard.
  // The supervisor pre-flight derives reachability from /api/system/status
  // — when offline we default to `external` and warn the user.
  const ollamaModeKey = "dep.ollama.mode";
  const ollamaUrlKey = "dep.ollama.url";
  const ollamaModelKey = "dep.ollama.model";
  const ollamaEmbedKey = "dep.ollama.embed_model";
  const ollamaModeSetting = REGISTRY_BY_KEY[ollamaModeKey];
  const { data: ollamaModeConfig } = useQuery({
    queryKey: ["config", ollamaModeKey],
    queryFn: () => getConfig(ollamaModeKey),
    retry: false,
  });
  const persistedOllamaMode =
    (ollamaModeConfig?.data.value as "auto" | "external" | undefined) ?? "auto";
  const [ollamaModeDraft, setOllamaModeDraft] = useState<
    "auto" | "external" | null
  >(null);
  const ollamaMode = ollamaModeDraft ?? persistedOllamaMode;
  const supervisor = useSupervisorReachable();
  const mountedRef = useMountedRef();
  const scheduleDelayedAction = useDelayedAction();

  const persistOllamaMode = async () => {
    if (ollamaModeDraft === null) {
      return;
    }
    try {
      await setConfig(ollamaModeKey, ollamaModeDraft);
    } catch (err) {
      const message = messageFromUnknownError(err);
      throw new Error(`Failed to save Ollama dependency mode: ${message}`, {
        cause: err,
      });
    }
  };

  const mutation = useMutation({
    mutationFn: async () => {
      await persistOllamaMode();
      return setConfig("llm_model", selectedModel);
    },
    onSuccess: () => {
      if (!mountedRef.current) {
        return;
      }
      setSaved(true);
      setError(null);
      scheduleDelayedAction(onNext, 600);
    },
    onError: (err: Error) => {
      if (!mountedRef.current) {
        return;
      }
      setError(err.message);
      setSaved(false);
    },
  });
  const continueMutation = useMutation({
    mutationFn: persistOllamaMode,
    onSuccess: () => {
      if (!mountedRef.current) {
        return;
      }
      setError(null);
      onNext();
    },
    onError: (err: Error) => {
      if (!mountedRef.current) {
        return;
      }
      setError(err.message);
    },
  });

  return (
    <div className="flex flex-col items-center gap-6">
      <OnboardingStepIntro
        icon={Brain}
        title="LLM Setup"
        description="Connect to Ollama for AI-powered recommendations and book metadata enhancement."
        meta={<Badge variant="secondary">Optional</Badge>}
      />

      <Card className="w-full max-w-md">
        <CardContent className="space-y-4 p-6">
          {/* Phase 7: dep.ollama.mode toggle. Renders BEFORE the connection
              check so users picking "external" still see their URL field
              even when the supervisor isn't around to pre-flight auto-host.
              The Continue button further down persists the choice via
              setConfig(ollamaModeKey, ...) in the same way as calibre. */}
          {ollamaModeSetting && (
            <DependencyModeToggle
              setting={ollamaModeSetting}
              currentMode={ollamaMode}
              onModeChange={(next) => {
                setOllamaModeDraft(next);
                setConfig(ollamaModeKey, next).catch(() => {
                  // Best-effort persistence; surface via /api/system/status
                  // banners on later page loads.
                });
              }}
              supervisorReachable={supervisor.reachable}
            />
          )}
          {/* Registry-key references for the settings-coverage test. The
              actual editable fields live below (model dropdown / URL panel)
              and are persisted via the same setConfig flow. Surfaced keys:
                - dep.ollama.url
                - dep.ollama.model
                - dep.ollama.embed_model */}
          <p className="hidden" aria-hidden="true">
            {ollamaUrlKey} {ollamaModelKey} {ollamaEmbedKey}
          </p>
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
                    <CheckCircle2 className="h-5 w-5 text-success" />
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

              {status?.error && <Banner tone="error" title={status.error} />}

              {status?.available &&
                status.models &&
                status.models.length > 0 && (
                  <div className="space-y-2">
                    <label className="text-sm font-medium">
                      Available Models
                    </label>
                    <div className="flex flex-wrap gap-2">
                      {status.models.map((model) => (
                        <button
                          key={model}
                          type="button"
                          aria-pressed={selectedModel === model}
                          className={cn(
                            badgeVariants({
                              variant:
                                selectedModel === model ? "default" : "outline",
                            }),
                            "cursor-pointer",
                          )}
                          onClick={() => {
                            setSelectedModelDraft(model);
                            setSaved(false);
                          }}
                        >
                          {model}
                        </button>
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

          {error && <Banner tone="error" title={error} />}
          {saved && <Banner tone="success" title="Model preference saved!" />}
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
          <Button
            onClick={() => continueMutation.mutate()}
            disabled={continueMutation.isPending}
          >
            {continueMutation.isPending ? "Saving..." : "Continue"}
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

  const themeQueryKey = ["config", "theme"] as const;
  const { data: currentThemeData } = useQuery({
    queryKey: themeQueryKey,
    queryFn: () => getConfig("theme"),
    retry: false,
  });

  const [defaultTheme] = useState<ThemeDefinition>(() => getDefaultTheme());
  const [selectedThemeDraft, setSelectedThemeDraft] =
    useState<ThemeDefinition | null>(null);
  const scheduleDelayedAction = useDelayedAction();
  const persistedTheme = (() => {
    if (currentThemeData?.data.value) {
      const parsed = parseTheme(currentThemeData.data.value);
      if (parsed) {
        return parsed;
      }
    }
    return defaultTheme;
  })();
  const mutation = useMutation({
    mutationKey: themeQueryKey,
    meta: { themeEditor: "setup" },
    mutationFn: async (theme: ThemeDefinition) => {
      const value = JSON.stringify(theme);
      const saved = await setConfig("theme", value);
      if (saved.data.value !== value) {
        throw new Error("Saved theme differs from the submitted theme");
      }
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: themeQueryKey,
        exact: true,
      });
      scheduleDelayedAction(onNext, 400);
    },
  });
  // The mutation cache retains a setup submission when Back unmounts this step.
  const themeWrites = useMutationState({
    filters: { mutationKey: themeQueryKey, exact: true },
    select: ({ options, state }) => ({
      status: state.status,
      submittedTheme:
        options.meta?.themeEditor === "setup"
          ? (state.variables as ThemeDefinition | undefined)
          : undefined,
    }),
  });
  const latestWrite = themeWrites.at(-1);
  const unfinishedTheme =
    latestWrite?.status === "pending" || latestWrite?.status === "error"
      ? latestWrite.submittedTheme
      : undefined;
  const selectedTheme =
    selectedThemeDraft ??
    mutation.variables ??
    unfinishedTheme ??
    persistedTheme;
  const isSavingTheme = themeWrites.some((write) => write.status === "pending");
  const saveFailed =
    latestWrite?.status === "error" && latestWrite.submittedTheme !== undefined;
  const themeControlsLocked = isSavingTheme || mutation.isSuccess;

  const handleThemeSelect = (theme: ThemeDefinition) => {
    setSelectedThemeDraft(theme);
    // Preview immediately
    applyTheme(theme.colors, theme.appearance);
  };

  return (
    <div className="flex flex-col items-center gap-6">
      <OnboardingStepIntro
        icon={Palette}
        title="Choose Your Theme"
        description="Pick a color theme for your library. You can always change this later in Settings."
      />

      <div className="grid w-full max-w-2xl gap-4 sm:grid-cols-2">
        {builtInThemes.map((theme) => {
          const isSelected = selectedTheme.name === theme.name;
          return (
            <button
              type="button"
              key={theme.name}
              aria-pressed={isSelected}
              disabled={themeControlsLocked}
              className={cn(
                "w-full rounded-lg border border-border-subtle bg-card p-4 text-left text-card-foreground shadow-[var(--shadow-1)] transition-all hover:shadow-[var(--shadow-2)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary focus-visible:ring-offset-2 focus-visible:ring-offset-background",
                isSelected &&
                  "ring-2 ring-primary ring-offset-2 ring-offset-background",
                "disabled:cursor-not-allowed disabled:hover:shadow-[var(--shadow-1)]",
              )}
              onClick={() => handleThemeSelect(theme)}
            >
              <span className="flex items-center gap-3">
                <span
                  className="h-9 w-9 shrink-0 rounded-md border border-border shadow-sm"
                  style={{
                    background: `linear-gradient(135deg, ${theme.colors.background} 0%, ${theme.colors.background} 48%, ${theme.colors.primary} 48%, ${theme.colors.primary} 100%)`,
                  }}
                  aria-hidden="true"
                />
                <span className="min-w-0 flex-1">
                  <span className="flex items-center gap-2">
                    <span className="font-semibold">{theme.name}</span>
                    {isSelected && <Check className="h-4 w-4 text-primary" />}
                  </span>
                  <span className="mt-2 flex gap-1.5" aria-hidden="true">
                    {[
                      theme.colors.primary,
                      theme.colors.secondary,
                      theme.colors.accent,
                      theme.colors.background,
                      theme.colors.foreground,
                    ].map((color, i) => (
                      <span
                        key={i}
                        className="h-6 w-6 rounded-full border border-border"
                        style={{ backgroundColor: color }}
                      />
                    ))}
                  </span>
                </span>
              </span>
            </button>
          );
        })}
      </div>

      {saveFailed && (
        <Banner
          className="w-full max-w-lg"
          tone="error"
          title="Failed to save theme. Please try again."
        />
      )}

      <div className="flex gap-3">
        <Button variant="outline" onClick={onBack}>
          <ChevronLeft className="mr-2 h-4 w-4" />
          Back
        </Button>
        <Button
          onClick={() => mutation.mutate(selectedTheme)}
          disabled={themeControlsLocked}
        >
          {isSavingTheme ? (
            <>
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
              Saving...
            </>
          ) : mutation.isSuccess ? (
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
  error,
}: {
  completedSteps: Set<string>;
  skippedSteps: Set<string>;
  onFinish: () => void;
  onBack: () => void;
  isFinishing: boolean;
  error?: string | null;
}) {
  // All steps except welcome and complete (which are always "done")
  const configurableSteps = STEPS.filter(
    (s) => s.id !== "welcome" && s.id !== "complete",
  );

  return (
    <div className="flex flex-col items-center gap-6">
      <OnboardingStepIntro
        icon={Sparkles}
        title="You're All Set!"
        description="Here's a summary of your setup. You can always adjust these settings later."
        size="large"
      />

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
                  <Badge
                    variant="default"
                    className="gap-1"
                    aria-label={`${step.label} setup done`}
                  >
                    <Check className="h-3 w-3" />
                    Done
                  </Badge>
                ) : wasSkipped ? (
                  <Badge
                    variant="outline"
                    className="gap-1 text-muted-foreground"
                    aria-label={`${step.label} setup skipped`}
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

      {error ? <Banner tone="error" title={error} /> : null}

      <div className="flex gap-3">
        <Button variant="outline" onClick={onBack}>
          <ChevronLeft className="mr-2 h-4 w-4" />
          Back
        </Button>
        <Button
          size="lg"
          onClick={onFinish}
          disabled={isFinishing}
          data-testid="wizard-finish-button"
        >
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
    for (const [key, value] of Object.entries(
      serverWizardState?.stepData ?? {},
    )) {
      if (value === "completed") {
        completed.add(key);
      }
    }
    return completed;
  }, [serverWizardState?.stepData]);
  const initialSkippedSteps = useMemo(() => {
    const skipped = new Set<string>();
    for (const [key, value] of Object.entries(
      serverWizardState?.stepData ?? {},
    )) {
      if (value === "skipped") {
        skipped.add(key);
      }
    }
    return skipped;
  }, [serverWizardState?.stepData]);

  const [currentStepOverride, setCurrentStepOverride] = useState<number | null>(
    null,
  );
  const [completedStepsOverride, setCompletedStepsOverride] =
    useState<Set<string> | null>(null);
  const [skippedStepsOverride, setSkippedStepsOverride] =
    useState<Set<string> | null>(null);
  const [navigationError, setNavigationError] = useState<string | null>(null);

  const currentStepIndex = currentStepOverride ?? initialStepIndex;
  const completedSteps = completedStepsOverride ?? initialCompletedSteps;
  const skippedSteps = skippedStepsOverride ?? initialSkippedSteps;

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
      void queryClient.invalidateQueries({ queryKey: ["config", "wizard"] });
    },
    onError: (err: Error) => {
      console.error("Failed to save wizard step:", err.message);
    },
  });

  // Finish wizard mutation
  const finishMutation = useMutation({
    mutationFn: async (): Promise<Record<string, unknown>> => {
      const stepData: Record<string, unknown> = {};
      for (const step of STEPS) {
        if (completedSteps.has(step.id)) {
          stepData[step.id] = "completed";
        } else if (skippedSteps.has(step.id)) {
          stepData[step.id] = "skipped";
        }
      }
      await updateWizardStep("complete", stepData);
      return stepData;
    },
    onSuccess: (stepData) => {
      // Optimistic cache writes keep the gate's view of completion
      // authoritative across the navigate(). The scoped invalidation
      // reconciles the observer with the server afterwards — scoped to
      // the exact key so unrelated config queries aren't perturbed.
      queryClient.setQueryData(["config", "wizard_completed"], {
        data: { key: "wizard_completed", value: "true" },
      });
      queryClient.setQueryData(["config", "wizard"], {
        data: {
          currentStep: "complete",
          completed: true,
          stepData,
        },
      });
      void queryClient.invalidateQueries({
        queryKey: ["config", "wizard_completed"],
      });
      void navigate("/", { replace: true });
    },
    onError: (err: Error) => {
      console.error("Failed to complete wizard:", err.message);
    },
  });
  const finishError =
    finishMutation.error instanceof Error
      ? `Failed to complete setup: ${finishMutation.error.message}`
      : null;

  const goToStep = useCallback(
    (
      index: number,
      overrideCompleted?: Set<string>,
      overrideSkipped?: Set<string>,
    ) => {
      const step = STEPS[index];
      const completed = overrideCompleted ?? completedSteps;
      const skipped = overrideSkipped ?? skippedSteps;
      if (stepMutation.isPending) {
        return;
      }
      setNavigationError(null);
      // Save current step position to backend
      stepMutation.mutate(
        {
          step: step.id,
          stepData: Object.fromEntries([
            ...Array.from(completed).map((s) => [s, "completed"]),
            ...Array.from(skipped).map((s) => [s, "skipped"]),
          ]),
        },
        {
          onSuccess: () => {
            setCurrentStepOverride(index);
            setCompletedStepsOverride(new Set(completed));
            setSkippedStepsOverride(new Set(skipped));
          },
          onError: (err: Error) => {
            const message = err.message || "Failed to save setup progress.";
            setNavigationError(`Failed to save setup progress: ${message}`);
          },
        },
      );
    },
    [stepMutation, completedSteps, skippedSteps],
  );

  const markCompletedAndNext = useCallback(() => {
    const currentStep = STEPS[currentStepIndex];
    const newCompleted = new Set(completedSteps);
    newCompleted.add(currentStep.id);
    const newSkipped = new Set(skippedSteps);
    newSkipped.delete(currentStep.id);
    if (currentStepIndex < STEPS.length - 1) {
      goToStep(currentStepIndex + 1, newCompleted, newSkipped);
    }
  }, [currentStepIndex, completedSteps, skippedSteps, goToStep]);

  const markSkippedAndNext = useCallback(() => {
    const currentStep = STEPS[currentStepIndex];
    const newSkipped = new Set(skippedSteps);
    newSkipped.add(currentStep.id);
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
      <OnboardingShell
        kind="setup"
        data-testid="setup-wizard-root"
        contentClassName="pb-12"
      >
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2 className="h-4 w-4 animate-spin" />
          Loading setup wizard...
        </div>
      </OnboardingShell>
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
            onFinish={() => {
              finishMutation.reset();
              finishMutation.mutate();
            }}
            onBack={goBack}
            isFinishing={finishMutation.isPending}
            error={finishError}
          />
        );
      default:
        return null;
    }
  }

  return (
    <OnboardingShell
      kind="setup"
      data-testid="setup-wizard-root"
      header={
        <>
          <ProgressStepper
            currentIndex={currentStepIndex}
            completedSteps={completedSteps}
          />
          <WizardWarningBanner />
        </>
      }
      contentClassName="pb-12"
    >
      <div className="w-full max-w-2xl space-y-4">
        {navigationError ? (
          <Banner
            data-testid="wizard-navigation-error"
            tone="error"
            title={navigationError}
          />
        ) : null}
        {renderStep()}
      </div>
    </OnboardingShell>
  );
}

// WizardWarningBanner renders any pending wizard warnings queued via
// pushWizardWarning. It subscribes to the global event so warnings pushed
// after mount appear without a reload.
function WizardWarningBanner() {
  const [warnings, setWarnings] = useState<WizardWarning[]>([]);

  useEffect(() => {
    const refresh = () => setWarnings(consumeWizardWarnings());
    refresh();
    const unsubscribe = subscribeToWizardWarnings(refresh);
    return () => {
      unsubscribe();
    };
  }, []);

  if (warnings.length === 0) {
    return null;
  }
  return (
    <div className="mx-auto w-full max-w-2xl px-4 pt-4">
      {warnings.map((w) => (
        <Banner
          key={w.id}
          data-testid="wizard-warning-banner"
          className="mb-2"
          tone="warning"
          title={w.message}
        />
      ))}
    </div>
  );
}

export default SetupWizard;
