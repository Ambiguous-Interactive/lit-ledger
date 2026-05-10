import {
  useMutation,
  useQuery,
  useQueryClient,
  type UseMutationResult,
  type UseQueryResult,
} from "@tanstack/react-query";

import { fetchApi } from "./api";
import type { ItemResponse, ListResponse } from "./types";

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

export interface RootEntry {
  path: string;
  label: string;
}

export interface FSEntry {
  name: string;
  path: string;
  isDir: boolean;
  isSymlink: boolean;
  symlinkTarget?: string;
  size: number;
  modTime: string;
  readable: boolean;
  writable: boolean;
  hints?: string[];
}

export interface BrowseResponse {
  path: string;
  parent: string;
  entries: FSEntry[];
  rootLabel?: string;
  truncated?: boolean;
}

export interface MkdirRequest {
  path: string;
  name: string;
}

// ---------------------------------------------------------------------------
// Query key factory
// ---------------------------------------------------------------------------

export const fsKeys = {
  all: ["fs"] as const,
  roots: () => [...fsKeys.all, "roots"] as const,
  browse: (path: string, showHidden: boolean) =>
    [...fsKeys.all, "browse", path, showHidden] as const,
  stat: (path: string) => [...fsKeys.all, "stat", path] as const,
};

// ---------------------------------------------------------------------------
// Functions
// ---------------------------------------------------------------------------

export async function getRoots(): Promise<RootEntry[]> {
  // `/api/fs/roots` returns `{data: RootEntry[]}` and may omit the `meta`
  // envelope documented on ListResponse; mark meta optional for robustness.
  const res = await fetchApi<
    Omit<ListResponse<RootEntry>, "meta"> & {
      meta?: ListResponse<RootEntry>["meta"];
    }
  >("/fs/roots");
  return res.data;
}

export async function browsePath(
  path: string,
  showHidden = false,
): Promise<BrowseResponse> {
  const params = new URLSearchParams();
  params.set("path", path);
  if (showHidden) params.set("showHidden", "true");
  const res = await fetchApi<ItemResponse<BrowseResponse>>(
    `/fs/browse?${params.toString()}`,
  );
  return res.data;
}

export async function statPath(path: string): Promise<FSEntry> {
  const params = new URLSearchParams();
  params.set("path", path);
  const res = await fetchApi<ItemResponse<FSEntry>>(
    `/fs/stat?${params.toString()}`,
  );
  return res.data;
}

export async function mkdirPath(
  parent: string,
  name: string,
): Promise<FSEntry> {
  const res = await fetchApi<ItemResponse<FSEntry>>("/fs/mkdir", {
    method: "POST",
    body: JSON.stringify({ path: parent, name } satisfies MkdirRequest),
  });
  return res.data;
}

// ---------------------------------------------------------------------------
// React Query hooks
// ---------------------------------------------------------------------------

const ROOTS_STALE_MS = 5 * 60 * 1000;
const BROWSE_STALE_MS = 30 * 1000;
const STAT_STALE_MS = 15 * 1000;

export function useFSRoots(): UseQueryResult<RootEntry[], Error> {
  return useQuery({
    queryKey: fsKeys.roots(),
    queryFn: getRoots,
    staleTime: ROOTS_STALE_MS,
    // Filesystem endpoints can return structured 4xx errors (forbidden,
    // invalid path, not found). Retrying those just doubles server load and
    // delays surfacing the real error to the user. Opt out of React Query's
    // default retry behavior entirely.
    retry: false,
  });
}

export function useFSBrowse(
  path: string,
  showHidden = false,
): UseQueryResult<BrowseResponse, Error> {
  return useQuery({
    queryKey: fsKeys.browse(path, showHidden),
    queryFn: () => browsePath(path, showHidden),
    enabled: Boolean(path),
    staleTime: BROWSE_STALE_MS,
    // Same reasoning as useFSRoots — see comment there.
    retry: false,
  });
}

export function useFSStat(
  path: string,
  options?: { enabled?: boolean },
): UseQueryResult<FSEntry, Error> {
  const enabled = options?.enabled ?? Boolean(path);
  return useQuery({
    queryKey: fsKeys.stat(path),
    queryFn: () => statPath(path),
    enabled,
    staleTime: STAT_STALE_MS,
    retry: false,
  });
}

export function useFSMkdir(): UseMutationResult<FSEntry, Error, MkdirRequest> {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ path, name }: MkdirRequest) => mkdirPath(path, name),
    onSuccess: (_data, variables) => {
      void qc.invalidateQueries({
        predicate: (q) => {
          const key = q.queryKey;
          if (!Array.isArray(key)) return false;
          if (key[0] !== "fs" || key[1] !== "browse") return false;
          return key[2] === variables.path;
        },
      });
    },
  });
}
