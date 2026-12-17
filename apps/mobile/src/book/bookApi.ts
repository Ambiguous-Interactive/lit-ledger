import { getBook, listBookEPUBAssets } from "@lit-ledger/api-client";
import { useQuery } from "@tanstack/react-query";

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
