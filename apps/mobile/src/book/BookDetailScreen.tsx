import { ApiError } from "@lit-ledger/api-client";
import {
  READING_STATUSES,
  type BookDetailPayload,
  type LibraryEPUBAsset,
  type ReadingStatusValue,
} from "@lit-ledger/domain";
import { useRouter } from "expo-router";
import * as React from "react";
import {
  ActivityIndicator,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from "react-native";

import { useSessionApi } from "../data/MobileQueryProvider";
import { useTheme } from "../theme/ThemeProvider";
import type { Theme } from "../theme/tokens";
import {
  downloadAndShareEpub,
  EpubDownloadError,
  type EpubDownloadFailure,
  type EpubDownloadProgress,
} from "./downloadEpub";
import {
  useBook,
  useBookEpubAssets,
  useClearReadingProgress,
  useClearReadingStatus,
  useCreateBookReport,
  useReadingProgress,
  useReadingStatus,
  useSetReadingStatus,
} from "./bookApi";
import { openEpubSink, openEpubWithReader } from "./shareEpub";

/**
 * A book's detail screen (M3): the cover placeholder, the metadata, and the
 * clean published files the server lists for it. Downloading an EPUB streams
 * the bytes with the session's bearer token and hands the saved file to the
 * system share or open sheet, where an external reader picks it up.
 */
export default function BookDetailScreen({
  bookId,
}: {
  bookId: number;
}): React.JSX.Element {
  const theme = useTheme();
  const styles = React.useMemo(() => createStyles(theme), [theme]);
  const router = useRouter();
  const { options } = useSessionApi();
  const book = useBook(bookId);
  const assets = useBookEpubAssets(bookId);

  // A cold deep link to this route starts with no navigation history, where
  // router.back would do nothing; back then lands on the catalog instead.
  const onBack = React.useCallback(() => {
    if (router.canGoBack()) {
      router.back();
      return;
    }
    router.navigate("/catalog");
  }, [router]);

  interface DownloadState {
    status: "idle" | "downloading" | "shared" | "error";
    assetId: string | null;
    progress: EpubDownloadProgress | null;
    failure: EpubDownloadFailure | null;
  }
  const [download, setDownload] = React.useState<DownloadState>({
    status: "idle",
    assetId: null,
    progress: null,
    failure: null,
  });

  const onOpenInReader = (asset: LibraryEPUBAsset) => {
    if (download.status === "downloading") {
      return;
    }
    const title = book.data?.title;
    setDownload({
      status: "downloading",
      assetId: asset.id,
      progress: { receivedBytes: 0, totalBytes: asset.sizeBytes },
      failure: null,
    });
    void downloadAndShareEpub({
      assetId: asset.id,
      fileName: epubFileName(title, asset.id),
      options,
      saveEpub: openEpubSink,
      openEpub: openEpubWithReader,
      onProgress: (progress) => {
        setDownload((current) =>
          current.status === "downloading" && current.assetId === asset.id
            ? { ...current, progress }
            : current,
        );
      },
    })
      .then(() => {
        setDownload((current) =>
          current.assetId === asset.id
            ? { ...current, status: "shared", progress: null }
            : current,
        );
      })
      .catch((caught: unknown) => {
        setDownload((current) =>
          current.assetId === asset.id
            ? {
                ...current,
                status: "error",
                progress: null,
                failure:
                  caught instanceof EpubDownloadError ? caught.kind : "failed",
              }
            : current,
        );
      });
  };

  if (book.isPending) {
    return (
      <ScreenShell styles={styles} onBack={onBack}>
        <View style={styles.stateRow}>
          <ActivityIndicator size="small" color={theme.colors.accent} />
          <Text style={styles.stateText}>Loading book</Text>
        </View>
      </ScreenShell>
    );
  }

  if (book.isError) {
    const notFound =
      book.error instanceof ApiError && book.error.status === 404;
    return (
      <ScreenShell styles={styles} onBack={onBack}>
        <View style={styles.statePanel}>
          <Text accessibilityRole="alert" style={styles.errorText}>
            {notFound
              ? "That book isn't available on this server."
              : "Couldn't load this book."}
          </Text>
          {notFound ? null : (
            <Pressable
              accessibilityRole="button"
              onPress={() => void book.refetch()}
              style={styles.retryButton}
              testID="book-detail-retry"
            >
              <Text style={styles.retryButtonText}>Retry</Text>
            </Pressable>
          )}
        </View>
      </ScreenShell>
    );
  }

  const detail = book.data;
  const assetRows = assets.data ?? [];
  const activeDownload =
    download.status !== "idle" && download.assetId !== null ? download : null;
  const downloading = activeDownload?.status === "downloading";
  const failure =
    activeDownload?.status === "error" ? activeDownload.failure : null;

  return (
    <ScreenShell styles={styles} onBack={onBack}>
      <View style={styles.header}>
        <View style={styles.coverRow}>
          <View style={styles.cover}>
            <Text style={styles.coverText}>
              {detail.title.slice(0, 1).toUpperCase()}
            </Text>
          </View>
          <View style={styles.headerText}>
            <Text style={styles.title}>{detail.title}</Text>
            {detail.subtitle ? (
              <Text style={styles.subtitle}>{detail.subtitle}</Text>
            ) : null}
            <Text style={styles.meta}>
              {mediaTypeLabel(detail.mediaType)}
              {detail.publisher ? ` · ${detail.publisher.name}` : ""}
            </Text>
          </View>
        </View>
        {detail.series ? (
          <Text style={styles.meta}>{seriesLabel(detail.series)}</Text>
        ) : null}
        <Text style={styles.meta}>{factsLabel(detail)}</Text>
        {detail.description ? (
          <Text style={styles.description}>{detail.description}</Text>
        ) : null}
        {detail.summary ? (
          <Text style={styles.description}>{detail.summary}</Text>
        ) : null}
        <ReadingStatusControl bookId={bookId} styles={styles} />
        <ReadingProgressControl bookId={bookId} styles={styles} />
        <ReportControl bookId={bookId} styles={styles} />
      </View>

      <View style={styles.filesSection}>
        <Text style={styles.filesHeading}>Files</Text>
        {assets.isPending ? (
          <View style={styles.stateRow}>
            <ActivityIndicator size="small" color={theme.colors.accent} />
            <Text style={styles.stateText}>Loading files</Text>
          </View>
        ) : null}
        {assets.isError ? (
          <View style={styles.stateRow}>
            <Text accessibilityRole="alert" style={styles.errorText}>
              Couldn&apos;t load the files for this book.
            </Text>
            <Pressable
              accessibilityRole="button"
              onPress={() => void assets.refetch()}
              style={styles.retryInlineButton}
              testID="book-files-retry"
            >
              <Text style={styles.retryButtonText}>Retry</Text>
            </Pressable>
          </View>
        ) : null}
        {assets.isSuccess && assetRows.length === 0 ? (
          <Text style={styles.stateText}>
            No clean files yet. Published uploads appear here.
          </Text>
        ) : null}
        {assetRows.map((asset) => (
          <View key={asset.id} style={styles.fileRow}>
            <View style={styles.fileText}>
              <Text style={styles.fileTitle}>{asset.format.toUpperCase()}</Text>
              <Text style={styles.meta}>
                {formatBytes(asset.sizeBytes)} · published{" "}
                {publishedLabel(asset.publishedAt)}
              </Text>
            </View>
            <Pressable
              accessibilityRole="button"
              accessibilityLabel={`Open ${asset.format.toUpperCase()} in reader`}
              disabled={downloading}
              onPress={() => onOpenInReader(asset)}
              style={({ pressed }) => [
                styles.openButton,
                pressed ? styles.pressedButton : null,
              ]}
              testID={`book-file-open-${asset.id}`}
            >
              <Text style={styles.openButtonText}>Open in reader</Text>
            </Pressable>
          </View>
        ))}
        {downloading ? (
          <View style={styles.stateRow} testID="book-file-progress">
            <ActivityIndicator size="small" color={theme.colors.accent} />
            <Text style={styles.stateText}>
              {downloadProgressLabel(activeDownload?.progress ?? null)}
            </Text>
          </View>
        ) : null}
        {failure ? (
          <Text
            accessibilityRole="alert"
            style={styles.errorText}
            testID="book-file-error"
          >
            {failure === "unavailable"
              ? "That file isn't available on this server."
              : "The download failed. Please try again."}
          </Text>
        ) : null}
        {failure && activeDownload?.assetId ? (
          <Pressable
            accessibilityRole="button"
            onPress={() => {
              const asset = assetRows.find(
                (candidate) => candidate.id === activeDownload.assetId,
              );
              if (asset) {
                onOpenInReader(asset);
              }
            }}
            style={styles.retryInlineButton}
            testID={`book-file-retry-${activeDownload.assetId}`}
          >
            <Text style={styles.retryButtonText}>Retry</Text>
          </Pressable>
        ) : null}
      </View>
    </ScreenShell>
  );
}

function ScreenShell({
  children,
  styles,
  onBack,
}: {
  children: React.ReactNode;
  styles: ReturnType<typeof createStyles>;
  onBack: () => void;
}): React.JSX.Element {
  return (
    <ScrollView
      contentContainerStyle={styles.container}
      keyboardShouldPersistTaps="handled"
    >
      <Pressable
        accessibilityRole="button"
        accessibilityLabel="Back to catalog"
        onPress={onBack}
        style={({ pressed }) => [
          styles.backButton,
          pressed ? styles.pressedButton : null,
        ]}
        testID="book-detail-back"
      >
        <Text style={styles.backButtonText}>‹ Back to catalog</Text>
      </Pressable>
      {children}
    </ScrollView>
  );
}

const READING_STATUS_LABELS: Record<ReadingStatusValue, string> = {
  abandoned: "Abandoned",
  read: "Read",
  reading: "Reading",
  want_to_read: "Want to read",
};

function readingStatusLabel(value: ReadingStatusValue): string {
  return READING_STATUS_LABELS[value];
}

/**
 * The reading-status control (M4b). Until the status read settles it shows
 * a loading note, and a failed read is distinct from an empty one: it
 * offers a retry instead of pretending no status is recorded. Once read,
 * one row of four choices shows plus a clear affordance that only shows
 * while a status is recorded — no status means four unselected choices and
 * no clear. While a write is in flight the whole row disables, so a double
 * press cannot interleave two writes; a failed write surfaces a note and
 * leaves the row editable for a retry.
 */
function ReadingStatusControl({
  bookId,
  styles,
}: {
  bookId: number;
  styles: ReturnType<typeof createStyles>;
}): React.JSX.Element {
  const status = useReadingStatus(bookId);
  const setStatus = useSetReadingStatus(bookId);
  const clearStatus = useClearReadingStatus(bookId);
  const busy = setStatus.isPending || clearStatus.isPending;

  if (status.data === undefined) {
    if (status.isError) {
      return (
        <View style={styles.statusControl} testID="book-status-control">
          <Text
            accessibilityRole="alert"
            style={styles.statusError}
            testID="book-status-error"
          >
            Couldn&apos;t load reading status.
          </Text>
          <Pressable
            accessibilityRole="button"
            onPress={() => void status.refetch()}
            style={({ pressed }) => [
              styles.statusChoice,
              pressed ? styles.pressedButton : null,
            ]}
            testID="book-status-retry"
          >
            <Text style={styles.statusChoiceText}>Retry</Text>
          </Pressable>
        </View>
      );
    }
    return (
      <View style={styles.statusControl} testID="book-status-control">
        <Text style={styles.stateText} testID="book-status-loading">
          Loading status…
        </Text>
      </View>
    );
  }

  const current = status.data?.status ?? null;
  const saveFailure = clearStatus.isError
    ? "Couldn't clear reading status."
    : setStatus.isError
      ? "Couldn't save reading status."
      : null;

  return (
    <View style={styles.statusControl} testID="book-status-control">
      <View accessibilityState={{ disabled: busy }} style={styles.statusRow}>
        {READING_STATUSES.map((value) => (
          <Pressable
            key={value}
            accessibilityRole="button"
            accessibilityState={{
              disabled: busy,
              selected: current === value,
            }}
            disabled={busy}
            onPress={() => setStatus.mutate(value)}
            style={({ pressed }) => [
              styles.statusChoice,
              current === value ? styles.statusChoiceActive : null,
              pressed ? styles.pressedButton : null,
            ]}
            testID={`book-status-${value}`}
          >
            <Text
              style={
                current === value
                  ? styles.statusChoiceTextActive
                  : styles.statusChoiceText
              }
            >
              {readingStatusLabel(value)}
            </Text>
          </Pressable>
        ))}
        {current === null ? null : (
          <Pressable
            accessibilityRole="button"
            disabled={busy}
            onPress={() => clearStatus.mutate()}
            style={({ pressed }) => [
              styles.statusClear,
              pressed ? styles.pressedButton : null,
            ]}
            testID="book-status-clear"
          >
            <Text style={styles.statusClearText}>Clear</Text>
          </Pressable>
        )}
      </View>
      {saveFailure === null ? null : (
        <Text
          accessibilityRole="alert"
          style={styles.statusError}
          testID="book-status-save-error"
        >
          {saveFailure}
        </Text>
      )}
    </View>
  );
}

/** Formats a 0–1 fraction as the whole percent a reader has reached. */
function progressPercentLabel(percentage: number): string {
  const percent = Math.round(percentage * 100);
  return `${String(Math.min(100, Math.max(0, percent)))}%`;
}

/**
 * The reading-progress control. Until the position read settles it shows
 * a loading note, and a failed read is distinct from an empty one: it
 * offers a retry instead of pretending no position is recorded. Once read,
 * one row shows how far through the work the reader is and the device
 * that reported it, plus a clear affordance — no recorded position means
 * no row at all. While a clear is in flight the row's controls disable,
 * so a double press cannot interleave two writes; a failed clear surfaces
 * a note and leaves the row in place for a retry. There is no manual
 * position editor in the app yet: another device produces the recorded
 * position.
 */
function ReadingProgressControl({
  bookId,
  styles,
}: {
  bookId: number;
  styles: ReturnType<typeof createStyles>;
}): React.JSX.Element | null {
  const progress = useReadingProgress(bookId);
  const clearProgress = useClearReadingProgress(bookId);
  const busy = clearProgress.isPending;

  if (progress.data === undefined) {
    if (progress.isError) {
      return (
        <View style={styles.progressControl} testID="book-progress-control">
          <Text
            accessibilityRole="alert"
            style={styles.progressError}
            testID="book-progress-error"
          >
            Couldn&apos;t load reading progress.
          </Text>
          <Pressable
            accessibilityRole="button"
            onPress={() => void progress.refetch()}
            style={({ pressed }) => [
              styles.progressChoice,
              pressed ? styles.pressedButton : null,
            ]}
            testID="book-progress-retry"
          >
            <Text style={styles.progressChoiceText}>Retry</Text>
          </Pressable>
        </View>
      );
    }
    return (
      <View style={styles.progressControl} testID="book-progress-control">
        <Text style={styles.stateText} testID="book-progress-loading">
          Loading progress…
        </Text>
      </View>
    );
  }

  const recorded = progress.data;
  if (recorded === null) {
    return null;
  }

  const clearFailure = clearProgress.isError
    ? "Couldn't clear reading progress."
    : null;

  return (
    <View style={styles.progressControl} testID="book-progress-control">
      <View
        accessibilityState={{ disabled: busy }}
        style={styles.progressRow}
        testID="book-progress-row"
      >
        <View style={styles.progressText}>
          <Text style={styles.progressValue}>
            {progressPercentLabel(recorded.percentage)}
          </Text>
          <Text style={styles.progressMeta}>{recorded.device}</Text>
        </View>
        <Pressable
          accessibilityRole="button"
          disabled={busy}
          onPress={() => clearProgress.mutate()}
          style={({ pressed }) => [
            styles.progressClear,
            pressed ? styles.pressedButton : null,
          ]}
          testID="book-progress-clear"
        >
          <Text style={styles.progressClearText}>Clear</Text>
        </Pressable>
      </View>
      {clearFailure === null ? null : (
        <Text
          accessibilityRole="alert"
          style={styles.progressError}
          testID="book-progress-clear-error"
        >
          {clearFailure}
        </Text>
      )}
    </View>
  );
}

/**
 * The friendly copy for a failed report submission: the server's known
 * refusals (a caller outside the book's library, an invalid reason) say
 * what to do, and every other failure is a generic retryable note.
 */
function reportFailureLabel(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 403) {
      return "Only members of this book's library can report it.";
    }
    if (error.status === 400) {
      return "Add a short reason (1–2000 characters) and send again.";
    }
  }
  return "Couldn't send the report. Please try again.";
}

/**
 * The "Report to library admin" control. One press opens the app's inline
 * confirmation pattern — the settings delete-account flow's panel — where
 * the reader writes a free-text reason and sends it with an explicit
 * second press. While a send is in flight every affordance disables, so a
 * double press cannot file two reports; a known refusal surfaces friendly
 * copy and keeps the prompt open for another try, and a success collapses
 * the prompt into a sent note.
 */
function ReportControl({
  bookId,
  styles,
}: {
  bookId: number;
  styles: ReturnType<typeof createStyles>;
}): React.JSX.Element {
  const theme = useTheme();
  const createReport = useCreateBookReport(bookId);
  const [prompting, setPrompting] = React.useState(false);
  const [reason, setReason] = React.useState("");
  const [sent, setSent] = React.useState(false);
  const pending = createReport.isPending;
  const trimmedReason = reason.trim();

  if (!prompting) {
    return (
      <View style={styles.reportControl} testID="book-report-control">
        <Pressable
          accessibilityRole="button"
          disabled={pending}
          onPress={() => {
            createReport.reset();
            setPrompting(true);
            setSent(false);
          }}
          style={({ pressed }) => [
            styles.reportButton,
            pressed && !pending ? styles.pressedButton : null,
          ]}
          testID="book-report-open"
        >
          <Text style={styles.reportButtonText}>Report to library admin</Text>
        </Pressable>
        {sent ? (
          <Text
            accessibilityRole="text"
            style={styles.reportSentText}
            testID="book-report-sent"
          >
            Report sent to your library admins.
          </Text>
        ) : null}
      </View>
    );
  }

  const failure = createReport.isError
    ? reportFailureLabel(createReport.error)
    : null;

  return (
    <View style={styles.reportControl} testID="book-report-control">
      <View style={styles.reportPromptPanel}>
        <Text style={styles.reportPromptText}>
          Your report goes privately to this library&apos;s admins. Tell them
          what happened with this book.
        </Text>
        <TextInput
          accessibilityLabel="Report reason"
          editable={!pending}
          multiline
          onChangeText={(text) => {
            setReason(text);
            // Editing the reason starts a fresh attempt: drop the
            // previous submission's failure. A send still in flight is
            // a live attempt, and the input is locked while it runs.
            if (createReport.isError) {
              createReport.reset();
            }
          }}
          placeholder="What happened?"
          placeholderTextColor={theme.colors.fg3}
          style={styles.reportReasonInput}
          testID="book-report-reason"
          value={reason}
        />
        <Pressable
          accessibilityRole="button"
          disabled={pending || trimmedReason === ""}
          onPress={() => {
            createReport.mutate(trimmedReason, {
              onSuccess: () => {
                setPrompting(false);
                setReason("");
                setSent(true);
              },
            });
          }}
          style={({ pressed }) => [
            styles.reportSendButton,
            pending || trimmedReason === ""
              ? styles.reportDisabledButton
              : null,
            pressed && !pending && trimmedReason !== ""
              ? styles.pressedButton
              : null,
          ]}
          testID="book-report-send"
        >
          <Text style={styles.reportSendButtonText}>
            {pending ? "Sending…" : "Send report"}
          </Text>
        </Pressable>
        <Pressable
          accessibilityRole="button"
          disabled={pending}
          onPress={() => {
            setPrompting(false);
            setReason("");
          }}
          style={({ pressed }) => [
            styles.reportCancelButton,
            pressed && !pending ? styles.pressedButton : null,
          ]}
          testID="book-report-cancel"
        >
          <Text style={styles.reportCancelButtonText}>Cancel</Text>
        </Pressable>
        {failure === null ? null : (
          <Text
            accessibilityRole="alert"
            style={styles.reportError}
            testID="book-report-error"
          >
            {failure}
          </Text>
        )}
      </View>
    </View>
  );
}

/**
 * The share sheet's file name for a book's EPUB. The asset id and a
 * per-download token keep concurrent downloads — two books with the same
 * title, or the same asset opened twice — from overwriting each other's
 * cache file. The title part is cut to a byte budget so the whole name
 * stays inside a filename component's 255-byte limit on every platform.
 */
function epubFileName(title: string | undefined, assetId: string): string {
  const cleaned = (title ?? "").replace(/[/\\:*?"<>|]/g, "").trim();
  const token = Math.random().toString(36).slice(2, 8);
  const name = truncateToUtf8Bytes(cleaned || "book", 234);
  return `${name}-${assetId.slice(0, 8)}-${token}.epub`;
}

/** Cuts a string at a UTF-8 byte budget without splitting a code point. */
function truncateToUtf8Bytes(value: string, budget: number): string {
  let bytes = 0;
  let end = 0;
  for (const char of value) {
    const codePoint = char.codePointAt(0) ?? 0;
    const size =
      codePoint > 0xffff ? 4 : codePoint > 0x7ff ? 3 : codePoint > 0x7f ? 2 : 1;
    if (bytes + size > budget) {
      break;
    }
    bytes += size;
    end += char.length;
  }
  return value.slice(0, end);
}

function mediaTypeLabel(mediaType: BookDetailPayload["mediaType"]): string {
  return mediaType === "unknown" ? "book" : `${mediaType} book`;
}

function seriesLabel(series: NonNullable<BookDetailPayload["series"]>): string {
  const position = series.position;
  return `${series.name}${
    position === undefined || position === null
      ? " · series"
      : ` · book ${position} in the series`
  }`;
}

function factsLabel(detail: BookDetailPayload): string {
  const facts: string[] = [];
  if (detail.pageCount !== undefined) {
    facts.push(`${detail.pageCount} pages`);
  }
  if (detail.language) {
    facts.push(detail.language);
  }
  if (detail.publicationDate) {
    facts.push(detail.publicationDate);
  }
  return facts.length > 0 ? facts.join(" · ") : "No catalog facts yet.";
}

function downloadProgressLabel(progress: EpubDownloadProgress | null): string {
  if (progress === null) {
    return "Downloading…";
  }
  const { receivedBytes, totalBytes } = progress;
  if (totalBytes === null || totalBytes <= 0) {
    return `Downloading… ${formatBytes(receivedBytes)}`;
  }
  const percent = Math.min(100, Math.floor((receivedBytes / totalBytes) * 100));
  return `Downloading… ${String(percent)}%`;
}

function formatBytes(sizeBytes: number): string {
  if (!Number.isFinite(sizeBytes) || sizeBytes <= 0) {
    return "unknown size";
  }
  const units = ["B", "KB", "MB", "GB"];
  let value = sizeBytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  const rounded = unit === 0 ? String(value) : value.toFixed(1);
  return `${rounded} ${units[unit]}`;
}

function publishedLabel(publishedAt: string): string {
  const date = new Date(publishedAt);
  return Number.isNaN(date.getTime())
    ? "unknown date"
    : date.toISOString().slice(0, 10);
}

function createStyles(theme: Theme) {
  const { colors, radii, spacing, typography } = theme;
  return StyleSheet.create({
    container: {
      flexGrow: 1,
      paddingHorizontal: 24,
      paddingVertical: 48,
      backgroundColor: colors.bgCanvas,
      gap: 16,
    },
    backButton: {
      alignSelf: "flex-start",
      minHeight: 36,
      paddingHorizontal: 12,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
    },
    backButtonText: {
      ...typography.label,
      color: colors.fg1,
    },
    header: {
      gap: 8,
    },
    coverRow: {
      flexDirection: "row",
      gap: 14,
    },
    cover: {
      width: 72,
      height: 100,
      borderRadius: radii.sm,
      alignItems: "center",
      justifyContent: "center",
      backgroundColor: colors.bgSidebar,
    },
    coverText: {
      ...typography.heading,
      color: colors.accent,
    },
    headerText: {
      flex: 1,
      gap: 4,
    },
    title: {
      ...typography.title,
      color: colors.fg1,
    },
    subtitle: {
      ...typography.body,
      color: colors.fg2,
    },
    meta: {
      ...typography.caption,
      color: colors.fg3,
    },
    description: {
      ...typography.body,
      color: colors.fg2,
    },
    filesSection: {
      gap: 10,
    },
    filesHeading: {
      ...typography.heading,
      color: colors.fg1,
    },
    fileRow: {
      flexDirection: "row",
      alignItems: "center",
      gap: 12,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: radii.md,
      padding: 12,
      backgroundColor: colors.bgCard,
      ...theme.elevation.sm,
    },
    fileText: {
      flex: 1,
      gap: 2,
    },
    fileTitle: {
      ...typography.label,
      color: colors.fg1,
    },
    openButton: {
      alignItems: "center",
      justifyContent: "center",
      minHeight: 44,
      paddingHorizontal: 14,
      borderRadius: radii.md,
      backgroundColor: colors.accent,
    },
    openButtonText: {
      ...typography.label,
      color: colors.fgOnAccent,
    },
    stateRow: {
      flexDirection: "row",
      alignItems: "center",
      gap: 12,
      paddingVertical: 8,
    },
    stateText: {
      ...typography.body,
      color: colors.fg2,
    },
    statePanel: {
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: radii.md,
      padding: spacing.cardPadding,
      gap: 12,
      backgroundColor: colors.bgCard,
      ...theme.elevation.sm,
    },
    errorText: {
      ...typography.caption,
      color: colors.error500,
    },
    retryButton: {
      alignItems: "center",
      justifyContent: "center",
      minHeight: 44,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
    },
    retryInlineButton: {
      alignSelf: "flex-start",
      minHeight: 36,
      paddingHorizontal: 12,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
    },
    retryButtonText: {
      ...typography.label,
      color: colors.fg1,
    },
    statusControl: {
      gap: 8,
    },
    statusRow: {
      flexDirection: "row",
      flexWrap: "wrap",
      alignItems: "center",
      gap: 8,
    },
    statusChoice: {
      minHeight: 36,
      paddingHorizontal: 12,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.bgElev,
      alignItems: "center",
      justifyContent: "center",
    },
    statusChoiceActive: {
      borderColor: colors.accent,
    },
    statusChoiceText: {
      ...typography.label,
      color: colors.fg2,
    },
    statusChoiceTextActive: {
      ...typography.label,
      color: colors.accent,
    },
    statusClear: {
      minHeight: 36,
      paddingHorizontal: 12,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
      alignItems: "center",
      justifyContent: "center",
    },
    statusClearText: {
      ...typography.label,
      color: colors.fg1,
    },
    statusError: {
      ...typography.caption,
      color: colors.error500,
    },
    progressControl: {
      gap: 8,
    },
    progressRow: {
      flexDirection: "row",
      flexWrap: "wrap",
      alignItems: "center",
      gap: 8,
    },
    progressText: {
      flex: 1,
      gap: 2,
    },
    progressValue: {
      ...typography.label,
      color: colors.fg1,
    },
    progressMeta: {
      ...typography.caption,
      color: colors.fg3,
    },
    progressChoice: {
      minHeight: 36,
      paddingHorizontal: 12,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.border,
      backgroundColor: colors.bgElev,
      alignItems: "center",
      justifyContent: "center",
    },
    progressChoiceText: {
      ...typography.label,
      color: colors.fg2,
    },
    progressClear: {
      minHeight: 36,
      paddingHorizontal: 12,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
      alignItems: "center",
      justifyContent: "center",
    },
    progressClearText: {
      ...typography.label,
      color: colors.fg1,
    },
    progressError: {
      ...typography.caption,
      color: colors.error500,
    },
    reportControl: {
      gap: 8,
    },
    reportButton: {
      alignSelf: "flex-start",
      minHeight: 36,
      paddingHorizontal: 12,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
      alignItems: "center",
      justifyContent: "center",
    },
    reportButtonText: {
      ...typography.label,
      color: colors.fg1,
    },
    reportSentText: {
      ...typography.caption,
      color: colors.fg2,
    },
    reportPromptPanel: {
      gap: 10,
      borderWidth: 1,
      borderColor: colors.border,
      borderRadius: radii.md,
      padding: spacing.cardPadding,
      backgroundColor: colors.bgCard,
      ...theme.elevation.sm,
    },
    reportPromptText: {
      ...typography.body,
      color: colors.fg2,
    },
    reportReasonInput: {
      ...typography.body,
      color: colors.fg1,
      minHeight: 72,
      borderRadius: radii.sm,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
      padding: 10,
    },
    reportSendButton: {
      alignItems: "center",
      justifyContent: "center",
      minHeight: 44,
      borderRadius: radii.md,
      backgroundColor: colors.accent,
    },
    reportSendButtonText: {
      ...typography.label,
      color: colors.fgOnAccent,
    },
    reportDisabledButton: {
      opacity: 0.6,
    },
    reportCancelButton: {
      alignItems: "center",
      justifyContent: "center",
      minHeight: 36,
      alignSelf: "flex-start",
      paddingHorizontal: 12,
      borderRadius: radii.md,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      backgroundColor: colors.bgElev,
    },
    reportCancelButtonText: {
      ...typography.label,
      color: colors.fg1,
    },
    reportError: {
      ...typography.caption,
      color: colors.error500,
    },
    pressedButton: {
      opacity: 0.82,
    },
  });
}
