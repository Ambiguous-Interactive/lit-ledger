/**
 * CoverPreview is the shared book-cover thumbnail used in the Metadata
 * Enrichment panel (merged + per-source) and anywhere else we want a
 * small visual preview of a cover URL.
 *
 * When the URL is an absolute http(s) URL, we render a lazy-loaded
 * `<img>` wrapped in an anchor that opens the full-size image in a new
 * tab. Relative URLs (e.g. `/api/books/42/cover`) are rendered as the
 * `<img>` alone — opening a relative URL in a new tab would route
 * through the SPA router rather than delivering the raw image, which
 * is never what the user meant.
 *
 * If the image fails to load (bad URL, 404, CORS), we swap in a muted
 * placeholder that includes the URL as diagnostic text — users need to
 * see WHY the preview failed so they can decide whether to trust that
 * source. When no URL is supplied we render the placeholder directly.
 *
 * The `failed` state is also reset whenever the URL prop changes so
 * switching between sources in the enrichment panel does not carry a
 * stale error across renders.
 */
import { useState } from "react";
import { BookOpen } from "lucide-react";

import { cn } from "@/lib/utils";

interface CoverPreviewProps {
  url?: string;
  alt: string;
  className?: string;
  size?: "sm" | "md";
}

const SIZE_CLASSES: Record<NonNullable<CoverPreviewProps["size"]>, string> = {
  sm: "w-16 h-24",
  md: "w-28 h-40",
};

function Placeholder({
  sizeClass,
  className,
  diagnostic,
  alt,
}: {
  sizeClass: string;
  className?: string;
  diagnostic?: string;
  alt: string;
}) {
  return (
    <div
      data-testid="cover-preview-placeholder"
      role="img"
      aria-label={`No cover for ${alt}`}
      className={cn(
        "flex flex-col items-center justify-center gap-1 rounded border border-border bg-muted text-muted-foreground",
        sizeClass,
        className,
      )}
    >
      <BookOpen className="h-6 w-6 opacity-70" />
      {diagnostic && (
        <span className="px-1 text-[10px] leading-tight break-all text-center">
          {diagnostic}
        </span>
      )}
    </div>
  );
}

function CoverPreview({ url, alt, className, size = "md" }: CoverPreviewProps) {
  const sizeClass = SIZE_CLASSES[size];
  const trimmed = (url ?? "").trim();

  // Reset the "failed" flag whenever the trimmed URL changes. Using the
  // "track previous prop during render" idiom (rather than useEffect)
  // keeps the update synchronous and avoids the cascading-render warning
  // from react-hooks/set-state-in-effect — see
  // https://react.dev/reference/react/useState#storing-information-from-previous-renders.
  // Without this, a transient failure for one cover URL would suppress
  // the preview after the enrichment panel switched sources.
  const [failedForUrl, setFailedForUrl] = useState<string | null>(null);
  const failed = failedForUrl === trimmed && trimmed !== "";

  if (trimmed === "") {
    return <Placeholder sizeClass={sizeClass} className={className} alt={alt} />;
  }

  if (failed) {
    return (
      <Placeholder
        sizeClass={sizeClass}
        className={className}
        diagnostic={trimmed}
        alt={alt}
      />
    );
  }

  // Only absolute http(s) URLs make sense to open in a new tab — a
  // relative path rendered as an `<a target="_blank">` routes through
  // the SPA and shows the shell rather than the raw image.
  const isAbsoluteHttp = /^https?:\/\//i.test(trimmed);

  const img = (
    // eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions
    <img
      src={trimmed}
      alt={alt}
      loading="lazy"
      decoding="async"
      onError={() => setFailedForUrl(trimmed)}
      className={cn("rounded border border-border object-cover", sizeClass)}
    />
  );

  if (!isAbsoluteHttp) {
    return <span className={cn("inline-block", className)}>{img}</span>;
  }

  return (
    <a
      href={trimmed}
      target="_blank"
      rel="noopener noreferrer"
      className={cn("inline-block", className)}
      aria-label={`Open full cover for ${alt}`}
    >
      {img}
    </a>
  );
}

export default CoverPreview;
