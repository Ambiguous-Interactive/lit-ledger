/**
 * Client-side bindings for `/api/activity` (and `/api/activity/stream`).
 *
 * The wire shape is the canonical [services.ActivityEntry] from
 * `internal/services/activity_service.go`. Backend already emits camelCase
 * via the `json:"..."` struct tags so the TS shape matches 1:1 with no
 * post-processing.
 */

import { fetchApi } from "./api";
import type { ListResponse } from "./types";

/**
 * Discriminator for one in-flight job. Mirrors the Go-side strings —
 * adding a new kind here without extending the backend (or vice-versa)
 * is a parity bug. The activity service emits a `type` field for every
 * entry; consumers may dispatch on it for icon / detail rendering.
 */
export type ActivityType =
  | "enrichment_job"
  | "calibre_sync"
  | "mega_backup"
  | "dep"
  | "schedule";

/**
 * Status of one in-flight (or recently terminal) job. Matches the
 * backend status strings emitted by the various job services.
 *
 * `dep` entries can also report "starting" / "stopping" / "ready" /
 * "unhealthy", so we widen with a generic `string` fallthrough rather
 * than constraining to the canonical union — every consumer renders
 * the raw string anyway, and defensive narrowing is the renderer's
 * concern.
 */
export type ActivityStatus =
  | "queued"
  | "running"
  | "completed"
  | "failed"
  | "cancelled"
  | string;

/**
 * One in-flight or recently terminal job. Wire-compatible with
 * `services.ActivityEntry` in Go. `progress` is in `[0, 1]`. `eta` and
 * `detail` are optional; `detail` is a free-form bag whose keys depend
 * on the entry's `type`.
 */
export interface ActivityEntry {
  type: ActivityType;
  id: string;
  title: string;
  status: ActivityStatus;
  progress: number;
  startedAt: string;
  eta?: string;
  detail?: Record<string, unknown>;
}

/**
 * GET /api/activity — returns every currently-active job. The backend
 * does not paginate (active jobs are always a small set); we surface
 * just the list so callers don't have to think about meta.
 */
export async function getActivity(): Promise<ActivityEntry[]> {
  const res = await fetchApi<ListResponse<ActivityEntry>>("/activity");
  return res.data;
}
