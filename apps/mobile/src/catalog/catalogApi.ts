import { listBooks, listLibraries, searchBooks } from "@lit-ledger/api-client";
import type { LibraryPayload } from "@lit-ledger/domain";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";

import { useSessionApi } from "../data/MobileQueryProvider";

/** Page size requested for the paginated catalog list and search. */
const CATALOG_PAGE_SIZE = 20;

/** Page size requested per page of the library switcher fetch. */
const LIBRARIES_PAGE_SIZE = 100;

/**
 * Libraries visible to the signed-in principal. Instance admins see every
 * shared library; members see only libraries where their membership is
 * active, so a revoked membership drops out of the switcher on refetch.
 * The fetch walks every page, so the switcher shows the whole visible set
 * regardless of the server's page size.
 */
export function useLibraries() {
  const { scope, options } = useSessionApi();
  return useQuery({
    queryKey: [...scope, "catalog", "libraries"],
    queryFn: async () => {
      const libraries: LibraryPayload[] = [];
      let offset = 0;
      for (;;) {
        const page = await listLibraries(
          { limit: LIBRARIES_PAGE_SIZE, offset },
          options,
        );
        libraries.push(...page.data);
        offset += page.data.length;
        if (offset >= page.meta.total || page.data.length === 0) {
          return libraries;
        }
      }
    },
  });
}

export interface CatalogScope {
  /** The browsed library, or null for every visible library. */
  libraryId: number | null;
}

/**
 * The paginated book list for the catalog scope. The server keeps every
 * page membership-scoped, so a page request can still answer 403 after a
 * membership was revoked mid-session.
 */
export function useBooks({ libraryId }: CatalogScope) {
  const { scope, options } = useSessionApi();
  return useInfiniteQuery({
    queryKey: [...scope, "catalog", "books", libraryId],
    queryFn: async ({ pageParam }) =>
      await listBooks(
        {
          limit: CATALOG_PAGE_SIZE,
          offset: pageParam,
          ...(libraryId === null ? {} : { libraryId }),
        },
        options,
      ),
    initialPageParam: 0,
    getNextPageParam: (lastPage) => {
      const nextOffset = lastPage.meta.offset + lastPage.data.length;
      return nextOffset < lastPage.meta.total ? nextOffset : undefined;
    },
  });
}

export interface CatalogSearchScope extends CatalogScope {
  /** The submitted search text; empty text disables the query. */
  q: string;
}

/** The paginated book search for the catalog scope and submitted text. */
export function useBookSearch({ q, libraryId }: CatalogSearchScope) {
  const { scope, options } = useSessionApi();
  const trimmed = q.trim();
  return useInfiniteQuery({
    queryKey: [...scope, "catalog", "search", libraryId, trimmed],
    queryFn: async ({ pageParam }) =>
      await searchBooks(
        {
          q: trimmed,
          limit: CATALOG_PAGE_SIZE,
          offset: pageParam,
          ...(libraryId === null ? {} : { libraryId }),
        },
        options,
      ),
    initialPageParam: 0,
    getNextPageParam: (lastPage) => {
      const nextOffset = lastPage.meta.offset + lastPage.data.length;
      return nextOffset < lastPage.meta.total ? nextOffset : undefined;
    },
    enabled: trimmed.length > 0,
  });
}
