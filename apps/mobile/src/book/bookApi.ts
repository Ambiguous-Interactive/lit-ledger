import {
  ApiError,
  createBookReport,
  deleteReadingProgress,
  deleteReadingStatus,
  getBook,
  getReadingProgress,
  getReadingStatus,
  listBookEPUBAssets,
  setReadingStatus,
} from "@lit-ledger/api-client";
import type { ReadingStatusValue } from "@lit-ledger/domain";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useSessionApi } from "../data/MobileQueryProvider";

/**
 * One visible book's detail payload. The server scopes the fetch, so a book
 * outside the principal's memberships answers 404, which the screen renders
 * as "not available" rather than an error.
 */
export function useBook(bookId: number) {
  const { scope, options } = useSessionApi();
  return useQuery({
    queryKey: [...scope, "book", bookId],
    queryFn: async () => (await getBook(bookId, options)).data,
  });
}

/**
 * The clean published EPUB files on a book. The server only lists published
 * attachments, so staged, scanned or rejected uploads never appear here.
 */
export function useBookEpubAssets(bookId: number) {
  const { scope, options } = useSessionApi();
  return useQuery({
    queryKey: [...scope, "book", bookId, "epub-assets"],
    queryFn: async () => (await listBookEPUBAssets({ bookId }, options)).data,
  });
}

/**
 * The principal's reading status for one book, or null while none is
 * recorded: the server answers 404 for the never-set case, which is the
 * empty state rather than an error.
 */
export function useReadingStatus(bookId: number) {
  const { scope, options } = useSessionApi();
  return useQuery({
    queryKey: [...scope, "book", bookId, "reading-status"],
    queryFn: async () => {
      try {
        return (await getReadingStatus(bookId, options)).data;
      } catch (caught) {
        if (caught instanceof ApiError && caught.status === 404) {
          return null;
        }
        throw caught;
      }
    },
  });
}

/**
 * The principal's most recently reported reading position for one book, or
 * null while none is recorded: the server answers 404 for the
 * never-recorded case, which is the empty state rather than an error.
 */
export function useReadingProgress(bookId: number) {
  const { scope, options } = useSessionApi();
  return useQuery({
    queryKey: [...scope, "book", bookId, "progress"],
    queryFn: async () => {
      try {
        return (await getReadingProgress(bookId, options)).data;
      } catch (caught) {
        if (caught instanceof ApiError && caught.status === 404) {
          return null;
        }
        throw caught;
      }
    },
  });
}

/** Records or changes the principal's reading status for one book. */
export function useSetReadingStatus(bookId: number) {
  const { scope, options } = useSessionApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (status: ReadingStatusValue) =>
      (await setReadingStatus(bookId, { status }, options)).data,
    onSuccess: (data) => {
      // Install the upserted payload before revalidating: if that read
      // fails, the control still shows what the server just recorded.
      queryClient.setQueryData(
        [...scope, "book", bookId, "reading-status"],
        data,
      );
      void queryClient.invalidateQueries({
        queryKey: [...scope, "book", bookId, "reading-status"],
      });
    },
  });
}

/** Removes the principal's reading status for one book. */
export function useClearReadingStatus(bookId: number) {
  const { scope, options } = useSessionApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      await deleteReadingStatus(bookId, options);
    },
    onSuccess: () => {
      // Install null before revalidating: if that read fails, the control
      // still shows the cleared empty state rather than the old selection.
      queryClient.setQueryData(
        [...scope, "book", bookId, "reading-status"],
        null,
      );
      void queryClient.invalidateQueries({
        queryKey: [...scope, "book", bookId, "reading-status"],
      });
    },
  });
}

/** Removes the principal's reading progress for one book. */
export function useClearReadingProgress(bookId: number) {
  const { scope, options } = useSessionApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      try {
        await deleteReadingProgress(bookId, options);
      } catch (caught) {
        // Another client may have cleared the position already, and a
        // DELETE whose response was lost retries into the same 404. Either
        // way the position is gone, so 404 completes the clear like
        // success; every other error stays a failure.
        if (caught instanceof ApiError && caught.status === 404) {
          return;
        }
        throw caught;
      }
    },
    onSuccess: () => {
      // Install null before revalidating: if that read fails, the control
      // still shows the cleared empty state rather than the old position.
      queryClient.setQueryData([...scope, "book", bookId, "progress"], null);
      void queryClient.invalidateQueries({
        queryKey: [...scope, "book", bookId, "progress"],
      });
    },
  });
}

/**
 * Files a content report against one book for the signed-in member. The
 * server bounds the reason to 1–2000 characters and answers 403 for a
 * caller without an active membership in the book's library.
 */
export function useCreateBookReport(bookId: number) {
  const { options } = useSessionApi();
  return useMutation({
    mutationFn: async (reason: string) =>
      (await createBookReport(bookId, { reason }, options)).data,
  });
}
