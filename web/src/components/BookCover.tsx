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
 *     with `src="/api/books/{id}/cover"`, lazy-loading, async decode,
 *     and an onError handler that STICKILY falls back to the colored
 *     placeholder. Sticky means a transient image error never flickers
 *     back to an image on re-render within the same session.
 *   - Otherwise render the colored placeholder directly.
 *   - Expose `data-testid="cover-placeholder"` on the placeholder
 *     wrapper so tests can target it and assistive tech announces
 *     "No cover for {alt}" via `role="img" aria-label`.
 *
 * The placeholder surface (height, icon size) is driven by the `size`
 * prop so callers can pick between card (40-unit) and detail (72-unit)
 * sizes without each re-implementing the layout.
 */
import { useState } from "react";
import { BookOpen } from "lucide-react";

import type { Book } from "@/lib/types";
import { cn } from "@/lib/utils";
import { coverColor } from "@/lib/format";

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
    wrapper:
      "flex h-72 items-center justify-center overflow-hidden rounded-lg",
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
          src={`/api/books/${book.id}/cover`}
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
