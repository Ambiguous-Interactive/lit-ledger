/**
 * BookCover is the shared cover-image primitive used by both the library
 * grid (`BookCard`) and the book detail page (`BookDetail`). It ALWAYS
 * requests the cover through `/api/books/{id}/cover` rather than reading
 * `book.coverImageUrl` / `book.coverImagePath` directly — the backend
 * endpoint owns scheme validation (only http/https redirects), path-
 * traversal defence, and the symlink-escape guard on local files. Letting
 * the UI short-circuit that endpoint would route us straight through
 * whatever URL the source handed us, re-opening SSRF / cross-protocol
 * bypass risks on every cover render.
 *
 * Responsibilities:
 *   - When `book.hasCover` (or, for pre-server-upgrade clients, either
 *     `coverImageUrl` or `coverImagePath`) is present, render an `<img>`
 *     with `src="/api/books/{id}/cover?v={bust}"`, lazy-loading, async
 *     decode, and an onError handler that STICKILY falls back to the
 *     colored placeholder. Sticky means a transient image error never
 *     flickers back to an image on re-render within the same session.
 *   - Otherwise render the colored placeholder directly.
 *   - Expose `data-testid="cover-placeholder"` on the placeholder
 *     wrapper so tests can target it and assistive tech announces
 *     "No cover for {alt}" via `role="img" aria-label`.
 *
 * The placeholder surface (height, icon size) is driven by the `size`
 * prop so callers can pick between card (40-unit) and detail (72-unit)
 * sizes without each re-implementing the layout.
 *
 * Cover-image cache bust (Fix 2):
 *   The cover endpoint sets `Cache-Control: private, max-age=3600` so a
 *   second tile render in the same session does not re-hit the network.
 *   The browser honours that Cache-Control for the bare URL, which means
 *   that after a metadata apply changes the cover, the same `<img src>`
 *   would serve the stale bytes for up to an hour — the user-visible
 *   "I picked a new cover and nothing happened" bug. To bust the cache
 *   without weakening Cache-Control (which would slow down hot pages),
 *   `<img src>` is appended with a `?v={bust}` query param sourced from
 *   `book.updatedAt`. Every successful Update advances `updatedAt`
 *   (`BookRepository.Update` calls `models.Now()`), the EnrichmentPanel
 *   apply mutation writes the post-update DTO into the React Query cache
 *   (also invalidates `["books"]` so the Library grid re-fetches), and
 *   the next render produces a new src URL the browser treats as a
 *   distinct resource. When `updatedAt` is missing (pre-upgrade clients
 *   or test fixtures), fall back to `book.id` as a stable bust value
 *   so the URL never carries a literal `undefined`/`null` segment.
 *   Locked in by `web/src/components/__tests__/BookCover.test.tsx`
 *   ("cache bust" cases) and the `web/src/__tests__/cover-cache-bust.test.tsx`
 *   contract test that scans every TSX/JSX file for unbusted cover URLs.
 */
import { useState } from "react";
import { BookOpen } from "lucide-react";

import type { Book } from "@/lib/types";
import { cn } from "@/lib/utils";
import { coverColor } from "@/lib/format";
import { coverUrlFor } from "@/lib/cover-url";

type CoverSize = "card" | "detail";

interface BookCoverProps {
  book: Book;
  /** Accessible label and <img alt>. Defaults to the book title. */
  alt?: string;
  size?: CoverSize;
  className?: string;
}

const SIZE_CLASSES: Record<
  CoverSize,
  { wrapper: string; image: string; icon: string }
> = {
  card: {
    wrapper: "flex h-40 items-center justify-center",
    image: "h-40 w-full object-cover",
    icon: "h-10 w-10 text-white/70",
  },
  detail: {
    wrapper: "flex h-72 items-center justify-center overflow-hidden rounded-lg",
    image: "h-full w-full object-cover",
    icon: "h-16 w-16 text-white/70",
  },
};

function hasAnyCoverSignal(book: Book): boolean {
  if (book.hasCover === true) return true;
  if (book.coverImageUrl != null && book.coverImageUrl !== "") return true;
  if (book.coverImagePath != null && book.coverImagePath !== "") return true;
  return false;
}

function BookCover({ book, alt, size = "card", className }: BookCoverProps) {
  // `coverFailed` is sticky for the lifetime of this component instance:
  // once the browser signals an error for `/api/books/{id}/cover`, we stay
  // in the placeholder branch until navigation / remount. Re-showing an
  // <img> that just errored would loop through the error path on every
  // re-render and flash red between renders.
  const [coverFailed, setCoverFailed] = useState(false);

  const accessibleAlt = alt ?? book.title;
  const sizes = SIZE_CLASSES[size];
  const showImage = hasAnyCoverSignal(book) && !coverFailed;

  if (showImage) {
    return (
      <div className={cn(sizes.wrapper, coverColor(book.id), className)}>
        {/* onError is the correct HTML surface for image load failures;
            jsx-a11y/no-noninteractive-element-interactions conflates it
            with click/keyboard handlers, which is not what onError is. */}
        {/* eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions */}
        <img
          src={coverUrlFor(book)}
          alt={accessibleAlt}
          loading="lazy"
          decoding="async"
          className={sizes.image}
          onError={() => setCoverFailed(true)}
        />
      </div>
    );
  }

  return (
    <div
      className={cn(sizes.wrapper, coverColor(book.id), className)}
      data-testid="cover-placeholder"
      role="img"
      aria-label={`No cover for ${accessibleAlt}`}
    >
      <BookOpen className={sizes.icon} />
    </div>
  );
}

export default BookCover;
