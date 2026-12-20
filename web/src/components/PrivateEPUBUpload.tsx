import { useId, useLayoutEffect, useRef, useState } from "react";
import {
  ApiError,
  discardUploadSession,
  getUploadSession,
  publishConfirmedUploadSessionEPUB,
  reserveUploadSession,
  reviewUploadSessionEdition,
  stageUploadSessionContent,
} from "@lit-ledger/api-client";
import type {
  ReserveUploadSessionRequest,
  UploadEditionReview,
  UploadSessionPayload,
} from "@lit-ledger/domain";
import { uploadScanReadyForReview } from "@lit-ledger/domain";
import { Upload } from "lucide-react";
import {
  EPUBEditionReview,
  type EPUBReviewBook,
} from "@/components/EPUBEditionReview";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { sessionAPIOptions } from "@/lib/api";

const maxFileBytes = 50 * 1024 * 1024;
const initialUploadSuffix = ".initial";

function savedUploads(prefix: string) {
  try {
    const ids = Object.keys(localStorage)
      .filter((key) => key.startsWith(prefix))
      .map((key) => key.slice(prefix.length))
      .map((key) =>
        key.endsWith(initialUploadSuffix)
          ? key.slice(0, -initialUploadSuffix.length)
          : key,
      )
      .filter((id) =>
        /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(
          id,
        ),
      );
    return Array.from(new Set(ids)).sort();
  } catch {
    return [];
  }
}

function rememberUpload(key: string, keep: boolean) {
  try {
    if (keep) localStorage.setItem(key, "");
    else localStorage.removeItem(key);
  } catch {
    // The current dialog remains usable when browser storage is unavailable.
  }
}

type Operation = "upload" | "status" | "discard" | "review" | "publish";

const failureMessage: Record<Operation, string> = {
  upload: "Couldn't stage the EPUB. Retry to send the same file.",
  status: "Couldn't check the status. Try again.",
  discard: "Couldn't discard the upload. Try again.",
  review: "Couldn't save the edition choice. Try again.",
  publish:
    "Couldn't confirm publication. Check the upload status before trying again.",
};

const pendingMessage: Record<Operation, string> = {
  upload: "Staging EPUB…",
  status: "Checking upload status…",
  discard: "Discarding upload…",
  review: "Saving edition choice…",
  publish: "Publishing EPUB…",
};

const unavailableMessage = "Local EPUB staging is unavailable on this server.";
const backendUnavailable = "503: local upload staging is unavailable";
const missingPublicationBytes =
  "409: staged bytes changed or are missing. Resend the reserved EPUB with the same upload ID";

function backendErrorMessage(cause: unknown) {
  if (!(cause instanceof ApiError)) return;
  const { body } = cause;
  if (!body || typeof body !== "object" || !("error" in body)) return;
  const { error } = body;
  if (
    error &&
    typeof error === "object" &&
    "code" in error &&
    error.code === cause.status &&
    "message" in error &&
    typeof error.message === "string"
  ) {
    return cause.message;
  }
}

function reservationRefusal(cause: unknown) {
  switch (backendErrorMessage(cause)) {
    case backendUnavailable:
      return unavailableMessage;
    case "409: the library's upload staging capacity is full":
      return "This library's upload staging is full. Discard a saved upload or try again when space is available.";
    case "401: unauthorized":
      return "Sign in again to upload an EPUB.";
    case "403: forbidden":
    case "404: resource not found":
      return "Couldn't start an upload in this library. Check your library access.";
    case "400: a valid JSON reservation is required":
    case "400: fileName: must be an EPUB file name up to 255 bytes":
    case "400: sizeBytes: must be between 1 byte and 50 MiB":
    case "400: sha256: must be a 64-digit hexadecimal SHA-256 digest":
      return "The server couldn't accept this file. Choose an EPUB up to 50 MiB.";
  }
}

function trimFileName(name: string) {
  return name.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, "");
}

async function prepareReservation(
  file: File,
): Promise<ReserveUploadSessionRequest> {
  const bytes = await file.arrayBuffer();
  const digest = await crypto.subtle.digest("SHA-256", bytes);
  const sha256 = Array.from(new Uint8Array(digest), (byte) =>
    byte.toString(16).padStart(2, "0"),
  ).join("");
  return { fileName: trimFileName(file.name), sizeBytes: file.size, sha256 };
}

function validateFile(file: File) {
  const name = trimFileName(file.name);
  if (
    name.length <= ".epub".length ||
    !/\.epub$/i.test(name) ||
    new TextEncoder().encode(name).length > 255 ||
    /[/\\]/.test(name) ||
    /\p{Cc}/u.test(file.name)
  ) {
    return "Choose an EPUB with a file name of up to 255 bytes.";
  }
  if (file.size < 1 || file.size > maxFileBytes) {
    return "Choose an EPUB between 1 byte and 50 MiB.";
  }
}

function uploadStatus(session: UploadSessionPayload) {
  if (session.status === "published") return "EPUB published.";
  if (session.scanStatus === "infected")
    return "EPUB rejected by the malware scan.";
  if (session.validationError === "invalid_epub")
    return "The file could not be read as an EPUB.";
  if (session.validationError === "content_mismatch")
    return "The staged file failed its integrity check. Retry with the original EPUB.";
  if (session.status === "rejected") return "The upload was rejected.";
  if (session.status === "uploading")
    return "The server is waiting for the file.";
  if (uploadScanReadyForReview(session.scanStatus))
    return session.editionReview
      ? "Edition choice saved privately."
      : session.scanStatus === "unscanned"
        ? "EPUB verified. Awaiting edition review."
        : "Malware scan passed. Awaiting edition review.";
  if (session.scanStatus === "scanning") return "Malware scan in progress.";
  if (session.scanStatus === "failed")
    return "The malware scan failed. The server will retry.";
  return session.epubMetadata
    ? "EPUB format verified. Awaiting malware scan."
    : "EPUB staged privately. Awaiting format check.";
}

export function PrivateEPUBUpload({
  book,
  libraryId,
  userId,
  authorizationSignal,
  onRefreshBook,
  onPublished,
}: {
  book: EPUBReviewBook;
  libraryId: number;
  userId: number;
  authorizationSignal: AbortSignal;
  onRefreshBook: (signal: AbortSignal) => Promise<boolean>;
  onPublished: () => void;
}) {
  const inputId = useId();
  const selectionId = useId();
  const savedPrefix = `lit-ledger.epub-upload.${userId}.${libraryId}.`;
  const [open, setOpen] = useState(false);
  const [file, setFile] = useState<File>();
  const [uploadId, setUploadId] = useState<string>();
  const [savedIds, setSavedIds] = useState<string[]>([]);
  const [session, setSession] = useState<UploadSessionPayload>();
  const [pending, setPending] = useState<Operation>();
  const [error, setError] = useState<string>();
  const [reviewRefresh, setReviewRefresh] = useState<"catalog" | "status">();
  const [needsOriginalFile, setNeedsOriginalFile] = useState(false);
  const activeRequest = useRef<AbortController | null>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const status = useRef<HTMLParagraphElement>(null);
  const supportsUpload =
    !!globalThis.crypto?.subtle &&
    typeof globalThis.crypto.randomUUID === "function";

  useLayoutEffect(
    () => () => {
      const controller = activeRequest.current;
      activeRequest.current = null;
      controller?.abort();
    },
    [],
  );

  async function run(
    operation: Operation,
    work: (signal: AbortSignal) => Promise<void>,
  ) {
    if (activeRequest.current || authorizationSignal.aborted) return;
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, authorizationSignal]);
    activeRequest.current = controller;
    status.current?.focus();
    setError(undefined);
    setPending(operation);
    try {
      await work(signal);
    } catch (cause) {
      if (
        activeRequest.current === controller &&
        !authorizationSignal.aborted
      ) {
        if (controller.signal.aborted) {
          if (operation === "upload") {
            setError("Upload interrupted. Retry to send the same file.");
          }
        } else {
          setError(
            backendErrorMessage(cause) === backendUnavailable
              ? unavailableMessage
              : failureMessage[operation],
          );
        }
      }
    } finally {
      if (activeRequest.current === controller) {
        activeRequest.current = null;
        setPending(undefined);
      }
    }
  }

  function upload() {
    if (!file || !supportsUpload) return;
    void run("upload", async (signal) => {
      const reservation = await prepareReservation(file);
      signal.throwIfAborted();
      if (
        session &&
        (reservation.sha256 !== session.sha256 ||
          reservation.sizeBytes !== session.sizeBytes ||
          reservation.fileName !== session.fileName)
      ) {
        setFile(undefined);
        setError("Select the original EPUB to retry this upload.");
        return;
      }
      const id = uploadId ?? crypto.randomUUID();
      // Another tab can recover an in-flight reservation. Give its retry
      // a separate marker so a refusal of this initial request leaves it intact.
      const recoveryKey =
        savedPrefix + id + (uploadId ? "" : initialUploadSuffix);
      setUploadId(id);
      rememberUpload(recoveryKey, true);
      setSavedIds(savedUploads(savedPrefix));
      const query = { libraryId, uploadId: id };
      const options = sessionAPIOptions(signal);
      const reserved = await reserveUploadSession(
        reservation,
        query,
        options,
      ).catch((cause: unknown) => {
        signal.throwIfAborted();
        const refusal = reservationRefusal(cause);
        if (!refusal) throw cause;
        if (!uploadId) {
          rememberUpload(recoveryKey, false);
          setSavedIds(savedUploads(savedPrefix));
          setUploadId(undefined);
        }
        setError(refusal);
      });
      signal.throwIfAborted();
      if (!reserved) return;
      if (
        reserved.data.status === "published" ||
        reserved.data.status === "rejected"
      ) {
        updateSession(reserved.data);
        return;
      }
      setSession(reserved.data);
      const result = await stageUploadSessionContent(file, query, options);
      signal.throwIfAborted();
      setNeedsOriginalFile(false);
      updateSession(result.data);
    });
  }

  function clearSavedUpload(id: string) {
    const key = savedPrefix + id;
    rememberUpload(key, false);
    rememberUpload(key + initialUploadSuffix, false);
    setSavedIds(savedUploads(savedPrefix));
  }

  function updateSession(next: UploadSessionPayload) {
    setSession(next);
    if (next.status === "published") {
      clearSavedUpload(next.id);
      if (session?.status !== "published" || session.id !== next.id) {
        onPublished();
      }
    }
  }

  async function refreshReviewBook(signal: AbortSignal) {
    const refreshed = await onRefreshBook(signal);
    signal.throwIfAborted();
    if (refreshed) setReviewRefresh("status");
    return refreshed;
  }

  function checkStatus(id: string, restoring = false) {
    const query = { libraryId, uploadId: id };
    void run("status", async (signal) => {
      const catalogReady =
        reviewRefresh !== "catalog" || (await refreshReviewBook(signal));
      const result = await getUploadSession(
        query,
        sessionAPIOptions(signal),
      ).catch((cause: unknown) => {
        signal.throwIfAborted();
        if (
          !restoring ||
          !(cause instanceof ApiError) ||
          cause.status !== 404
        ) {
          throw cause;
        }
        setError(
          "The server hasn't found the saved upload. Select it to check again or start a new upload.",
        );
      });
      signal.throwIfAborted();
      if (!result) return;
      if (restoring) setUploadId(id);
      updateSession(result.data);
      if (catalogReady) {
        setReviewRefresh(undefined);
      } else if (
        result.data.status === "uploaded" &&
        uploadScanReadyForReview(result.data.scanStatus)
      ) {
        setError(
          "Couldn't refresh the editions. Try checking the status again.",
        );
      }
    });
  }

  function resetSelection(id?: string) {
    setUploadId(id);
    setFile(undefined);
    setSession(undefined);
    setError(undefined);
    setNeedsOriginalFile(false);
    setReviewRefresh((current) =>
      current === "catalog" ? current : undefined,
    );
  }

  const statusAllowsReview =
    session?.status === "uploaded" && uploadScanReadyForReview(session.scanStatus);
  const canReview = !reviewRefresh && !needsOriginalFile && statusAllowsReview;

  function publishEdition(choice: UploadEditionReview) {
    if (!canReview || choice.bookId !== book.id) return;
    const query = { libraryId, uploadId: session.id };
    void run("publish", async (signal) => {
      setReviewRefresh("status");
      try {
        const result = await publishConfirmedUploadSessionEPUB(
          choice,
          query,
          sessionAPIOptions(signal),
        );
        signal.throwIfAborted();
        setReviewRefresh(undefined);
        updateSession({
          ...session,
          status: "published",
          publishedAt: result.data.publishedAt,
          editionReview: undefined,
        });
      } catch (cause) {
        signal.throwIfAborted();
        const message = backendErrorMessage(cause);
        if (message === missingPublicationBytes) {
          setNeedsOriginalFile(true);
          setReviewRefresh(undefined);
          setError(
            "Select the original EPUB and retry the upload before publishing.",
          );
        } else if (cause instanceof ApiError && cause.status === 405) {
          setError("Update the server to publish from Book Detail.");
        } else {
          if (cause instanceof ApiError && cause.status === 409) {
            setReviewRefresh("catalog");
          }
          throw cause;
        }
      }
    });
  }

  function saveEditionChoice(choice: UploadEditionReview) {
    if (!canReview) return;
    const query = { libraryId, uploadId: session.id };
    void run("review", async (signal) => {
      try {
        const result = await reviewUploadSessionEdition(
          choice,
          query,
          sessionAPIOptions(signal),
        );
        signal.throwIfAborted();
        updateSession(result.data);
      } catch (cause) {
        signal.throwIfAborted();
        if (cause instanceof ApiError && cause.status === 404) {
          setReviewRefresh("catalog");
          setError(
            "Couldn't find the upload or edition. Check the upload status and choose an available edition.",
          );
          await refreshReviewBook(signal);
        } else if (cause instanceof ApiError && cause.status === 409) {
          setReviewRefresh("status");
          setError(
            "Check the upload status before retrying the edition choice.",
          );
        } else {
          throw cause;
        }
      }
    });
  }

  function selectUpload(id: string) {
    if (activeRequest.current || authorizationSignal.aborted) return;
    if (!id) status.current?.focus();
    resetSelection(id || undefined);
    if (id) checkStatus(id);
  }

  function discard() {
    if (!uploadId) return;
    const query = { libraryId, uploadId };
    void run("discard", async (signal) => {
      try {
        await discardUploadSession(query, sessionAPIOptions(signal));
      } catch (cause) {
        signal.throwIfAborted();
        if (!(cause instanceof ApiError && cause.status === 404)) throw cause;
        setError(
          "The server couldn't find this upload. Check its status, then retry discard.",
        );
        return;
      }
      signal.throwIfAborted();
      clearSavedUpload(uploadId);
      resetSelection();
    });
  }

  function changeOpen(nextOpen: boolean) {
    if (!nextOpen) {
      activeRequest.current?.abort();
      trigger.current?.focus();
    } else if (supportsUpload && !authorizationSignal.aborted) {
      const saved = savedUploads(savedPrefix);
      setSavedIds(saved);
      if (uploadId && (canReview || reviewRefresh)) checkStatus(uploadId);
      else if (!uploadId && !file && saved[0]) checkStatus(saved[0], true);
    }
    setOpen(nextOpen);
  }

  const canSendFile =
    !session ||
    session.status === "uploading" ||
    (session.status === "uploaded" && needsOriginalFile);
  const fileName = file?.name ?? session?.fileName;
  const hasUploadChoices =
    savedIds.length > 0 &&
    (!uploadId ||
      savedIds.includes(uploadId) ||
      session?.status === "published");

  return (
    <Dialog open={open} onOpenChange={changeOpen}>
      <DialogTrigger asChild>
        <Button ref={trigger} variant="outline">
          <Upload className="h-4 w-4" aria-hidden="true" />
          Upload EPUB
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Upload EPUB</DialogTitle>
          <DialogDescription>
            Stage a file in this book&apos;s library. It stays private until it
            passes validation and is reviewed and published.
          </DialogDescription>
        </DialogHeader>
        {supportsUpload ? (
          <>
            {hasUploadChoices && (
              <div className="space-y-2">
                <label htmlFor={selectionId} className="text-sm font-medium">
                  Saved uploads
                </label>
                <Select
                  id={selectionId}
                  disabled={!!pending}
                  value={uploadId ?? ""}
                  onChange={(event) => selectUpload(event.currentTarget.value)}
                >
                  <option value="">New upload</option>
                  {uploadId && !savedIds.includes(uploadId) && (
                    <option value={uploadId}>{uploadId}</option>
                  )}
                  {savedIds.map((id) => (
                    <option key={id} value={id}>
                      {id}
                    </option>
                  ))}
                </Select>
              </div>
            )}
            {canSendFile && !pending && (
              <div className="space-y-2">
                <label htmlFor={inputId} className="text-sm font-medium">
                  EPUB file
                </label>
                <Input
                  id={inputId}
                  key={uploadId ?? "new"}
                  type="file"
                  accept=".epub,application/epub+zip"
                  onChange={(event) => {
                    const selected = event.currentTarget.files?.[0];
                    const problem = selected && validateFile(selected);
                    if (problem) event.currentTarget.value = "";
                    setFile(problem ? undefined : selected);
                    setError(problem);
                  }}
                />
              </div>
            )}
            {(uploadId || fileName) && (
              <div className="space-y-2 text-sm">
                {fileName && (
                  <p className="break-all font-medium">{fileName}</p>
                )}
                {uploadId && (
                  <p className="break-all text-muted-foreground">
                    Upload ID {uploadId}
                  </p>
                )}
                {session?.epubMetadata && (
                  <div>
                    <p className="text-muted-foreground">Staged EPUB</p>
                    <p className="break-words">
                      {session.epubMetadata.title}
                      {session.epubMetadata.creator &&
                        ` · ${session.epubMetadata.creator}`}
                    </p>
                  </div>
                )}
              </div>
            )}
            <p ref={status} role="status" tabIndex={-1} className="text-sm">
              {pending
                ? reviewRefresh === "catalog" &&
                  (pending === "review" || pending === "status")
                  ? "Refreshing catalog editions…"
                  : pendingMessage[pending]
                : session &&
                  ((!reviewRefresh && !needsOriginalFile) ||
                    !statusAllowsReview) &&
                  uploadStatus(session)}
            </p>
            {error && (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            )}
            {canReview && (
              <EPUBEditionReview
                key={`${session.id}:${session.editionReview?.bookId}:${session.editionReview?.editionId}:${session.editionReview?.newEdition}`}
                book={book}
                saved={session.editionReview}
                pending={!!pending}
                onSave={saveEditionChoice}
                onPublish={publishEdition}
              />
            )}
            <DialogFooter className="gap-2 sm:space-x-0">
              {pending === "upload" && (
                <Button
                  variant="outline"
                  onClick={() => {
                    status.current?.focus();
                    activeRequest.current?.abort();
                  }}
                >
                  Stop upload
                </Button>
              )}
              {uploadId && session?.status !== "published" && (
                <Button
                  variant="outline"
                  disabled={!!pending}
                  onClick={discard}
                >
                  Discard upload
                </Button>
              )}
              {uploadId && (
                <Button
                  variant="outline"
                  disabled={!!pending}
                  onClick={() => checkStatus(uploadId)}
                >
                  Check status
                </Button>
              )}
              {canSendFile && (
                <Button disabled={!file || !!pending} onClick={upload}>
                  {uploadId ? "Retry upload" : "Stage EPUB"}
                </Button>
              )}
              {session?.status === "published" && (
                <Button disabled={!!pending} onClick={() => selectUpload("")}>
                  Stage another EPUB
                </Button>
              )}
            </DialogFooter>
          </>
        ) : (
          <p role="status" className="text-sm">
            Open Lit Ledger over HTTPS or localhost to stage an EPUB.
          </p>
        )}
      </DialogContent>
    </Dialog>
  );
}
