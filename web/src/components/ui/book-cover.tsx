import { useState } from "react";
import { BookOpen } from "lucide-react";

import type { Book } from "@/lib/types";
import { coverUrlFor, externalCoverUrlFor } from "@/lib/cover-url";
import { useAuthedMediaUrl } from "@/hooks/useAuthedMediaUrl";
import { cn } from "@/lib/utils";

type BookCoverSize = "card" | "detail";
type BookCoverStyle =
  | "bold-type"
  | "classic"
  | "classic-tech"
  | "epic"
  | "minimal"
  | "nature"
  | "portrait"
  | "starfield"
  | "vintage-tech"
  | "watercolor";

interface BookCoverProps {
  book: Book;
  /** Accessible label and <img alt>. Defaults to the book title. */
  alt?: string;
  size?: BookCoverSize;
  className?: string;
  /** Generated fallback style. Real covers always render from the backend URL. */
  coverStyle?: BookCoverStyle;
}

const SIZE_CLASSES: Record<
  BookCoverSize,
  {
    wrapper: string;
    image: string;
    icon: string;
    title: string;
    subtitle: string;
  }
> = {
  card: {
    wrapper: "flex h-40 items-center justify-center",
    image: "h-full w-full object-cover",
    icon: "h-10 w-10 text-current",
    title: "text-sm",
    subtitle: "text-[11px]",
  },
  detail: {
    wrapper: "flex h-72 items-center justify-center overflow-hidden rounded-lg",
    image: "h-full w-full object-cover",
    icon: "h-16 w-16 text-current",
    title: "text-2xl",
    subtitle: "text-sm",
  },
};

const GENERATED_COVER_STYLES: readonly BookCoverStyle[] = [
  "classic",
  "bold-type",
  "starfield",
  "epic",
  "watercolor",
  "nature",
  "minimal",
  "classic-tech",
  "vintage-tech",
  "portrait",
];

const GENERATED_COVER_PALETTES = [
  ["#1A3A52", "#E8A23A"],
  ["#7A3A4C", "#F3DCC6"],
  ["#3A4A2E", "#D6C39A"],
  ["#A8531E", "#FBF6E8"],
  ["#264A4A", "#E0D6B4"],
  ["#F4E2BD", "#1A1A1A"],
  ["#3B2618", "#FBF6E8"],
  ["#202A44", "#D9B77D"],
] as const;

function hasAnyCoverSignal(book: Book): boolean {
  if (book.hasCover === true) return true;
  if (book.coverImageUrl != null && book.coverImageUrl !== "") return true;
  if (book.coverImagePath != null && book.coverImagePath !== "") return true;
  return false;
}

function stableHash(input: string): number {
  let hash = 2166136261;
  for (let index = 0; index < input.length; index += 1) {
    hash ^= input.charCodeAt(index);
    hash = Math.imul(hash, 16777619);
  }
  return hash >>> 0;
}

function generatedCoverSeed(book: Book): number {
  return stableHash(
    `${book.id}:${book.title}:${book.subtitle ?? ""}:${book.source}`,
  );
}

function generatedCoverStyle(
  book: Book,
  override?: BookCoverStyle,
): BookCoverStyle {
  if (override) return override;
  return GENERATED_COVER_STYLES[
    generatedCoverSeed(book) % GENERATED_COVER_STYLES.length
  ];
}

function generatedCoverPalette(book: Book): readonly [string, string] {
  return GENERATED_COVER_PALETTES[
    generatedCoverSeed(book) % GENERATED_COVER_PALETTES.length
  ];
}

function CoverDecoration({
  style,
  foreground,
}: {
  style: BookCoverStyle;
  foreground: string;
}) {
  switch (style) {
    case "starfield":
      return (
        <div
          aria-hidden="true"
          className="absolute inset-0 opacity-70"
          data-testid="cover-generated-art"
          data-cover-style={style}
        >
          {Array.from({ length: 28 }, (_, index) => (
            <span
              key={index}
              data-testid="cover-star"
              className="absolute rounded-full"
              style={{
                backgroundColor: foreground,
                height: `${2 + (index % 3)}px`,
                left: `${(index * 37) % 100}%`,
                opacity: 0.45 + (index % 4) * 0.12,
                top: `${(index * 53) % 100}%`,
                width: `${2 + (index % 3)}px`,
              }}
            />
          ))}
        </div>
      );
    case "epic":
      return (
        <div
          aria-hidden="true"
          data-testid="cover-generated-art"
          data-cover-style={style}
          className="absolute left-1/2 top-1/2 h-2/3 w-2/3 -translate-x-1/2 -translate-y-1/2 rounded-full opacity-35 blur-sm"
          style={{
            background: `radial-gradient(circle, ${foreground} 0%, transparent 70%)`,
          }}
        />
      );
    case "watercolor":
      return (
        <div
          aria-hidden="true"
          data-testid="cover-generated-art"
          data-cover-style={style}
          className="absolute inset-0 opacity-70"
          style={{
            background: `radial-gradient(ellipse at 28% 72%, ${foreground}66, transparent 60%), radial-gradient(ellipse at 76% 20%, ${foreground}33, transparent 55%)`,
          }}
        />
      );
    case "nature":
      return (
        <div
          aria-hidden="true"
          data-testid="cover-generated-art"
          data-cover-style={style}
          className="absolute inset-x-0 bottom-0 h-1/3"
          style={{
            background: `linear-gradient(0deg, ${foreground}66, transparent)`,
          }}
        />
      );
    case "minimal":
      return (
        <div
          aria-hidden="true"
          data-testid="cover-generated-art"
          data-cover-style={style}
          className="absolute left-[12%] top-[16%] h-0.5 w-1/5 opacity-70"
          style={{ backgroundColor: foreground }}
        />
      );
    case "classic-tech":
      return (
        <div
          aria-hidden="true"
          data-testid="cover-generated-art"
          data-cover-style={style}
          className="absolute inset-x-0 top-0 h-[18%] opacity-95"
          style={{ backgroundColor: foreground }}
        >
          <span data-testid="cover-style-band" />
        </div>
      );
    case "vintage-tech":
      return (
        <div
          aria-hidden="true"
          data-testid="cover-generated-art"
          data-cover-style={style}
          className="absolute inset-3 border opacity-65"
          style={{ borderColor: foreground }}
        />
      );
    case "portrait":
      return (
        <div
          aria-hidden="true"
          data-testid="cover-generated-art"
          data-cover-style={style}
          className="absolute left-1/2 top-[38%] h-1/2 w-1/2 -translate-x-1/2 -translate-y-1/2 rounded-full opacity-60"
          style={{
            background: `radial-gradient(circle, ${foreground}88 0%, ${foreground}33 50%, transparent 74%)`,
          }}
        />
      );
    case "classic":
      return (
        <div
          aria-hidden="true"
          data-testid="cover-generated-art"
          data-cover-style={style}
          className="absolute inset-3 border opacity-70"
          style={{ borderColor: foreground }}
        >
          <span
            className="absolute left-3 right-3 top-1/2 h-px"
            style={{ backgroundColor: foreground }}
          />
        </div>
      );
    case "bold-type":
      return (
        <div
          aria-hidden="true"
          data-testid="cover-generated-art"
          data-cover-style={style}
          className="absolute inset-0 opacity-20"
          style={{
            background: `linear-gradient(135deg, transparent 0%, ${foreground} 100%)`,
          }}
        />
      );
  }
}

function BookCover({
  book,
  alt,
  size = "card",
  className,
  coverStyle,
}: BookCoverProps) {
  const [failedCoverUrl, setFailedCoverUrl] = useState<string | null>(null);

  const accessibleAlt = alt ?? book.title;
  const sizes = SIZE_CLASSES[size];
  // A remote cover loads directly: the API would only 302 to this same URL,
  // and the authenticated path below has to READ the redirected body, which
  // needs CORS headers cover CDNs do not send. The URL is validated to the
  // same rule the server applies before it reaches the DOM.
  const externalCoverUrl = externalCoverUrlFor(book);
  // Everything else is a file inside the Calibre library, served by an
  // endpoint that requires a bearer token — which a browser-issued
  // `<img src>` request cannot carry, so the bytes come through the
  // authenticated fetch path as a blob instead.
  const coverPath =
    externalCoverUrl === null && hasAnyCoverSignal(book)
      ? coverUrlFor(book)
      : null;
  const { url: fetchedCoverUrl, status: coverStatus } =
    useAuthedMediaUrl(coverPath);
  const coverUrl = externalCoverUrl ?? fetchedCoverUrl;
  const showImage = coverUrl !== null && failedCoverUrl !== coverUrl;
  // Hold a neutral surface while the cover is in flight rather than painting
  // generated art we are about to replace. Once the request settles, any
  // non-image outcome (fetch failure, or a decode error on the blob) falls
  // through to the generated placeholder.
  const showPendingSurface =
    coverPath !== null && !showImage && coverStatus === "loading";
  const selectedCoverStyle = generatedCoverStyle(book, coverStyle);
  const [coverBg, coverFg] = generatedCoverPalette(book);
  const fallbackSubtitle = book.subtitle ?? "";
  const useBoldTitle = selectedCoverStyle === "bold-type";
  const useSerifTitle = [
    "classic",
    "epic",
    "portrait",
    "watercolor",
    "vintage-tech",
  ].includes(selectedCoverStyle);

  if (showImage || showPendingSurface) {
    return (
      <div
        className={cn(
          sizes.wrapper,
          "overflow-hidden bg-card shadow-[inset_1px_0_0_rgba(255,255,255,0.06),inset_-2px_0_4px_rgba(0,0,0,0.18)]",
          className,
        )}
        data-testid={showImage ? undefined : "cover-pending"}
      >
        {showImage && (
          /* oxlint-disable-next-line jsx-a11y/no-noninteractive-element-interactions */
          <img
            src={coverUrl}
            alt={accessibleAlt}
            loading="lazy"
            decoding="async"
            referrerPolicy="no-referrer"
            className={sizes.image}
            onError={() => setFailedCoverUrl(coverUrl)}
          />
        )}
      </div>
    );
  }

  return (
    <div
      className={cn(
        sizes.wrapper,
        "relative overflow-hidden bg-card shadow-[inset_1px_0_0_rgba(255,255,255,0.06),inset_-2px_0_4px_rgba(0,0,0,0.18)]",
        className,
      )}
      style={{
        background: `linear-gradient(135deg, ${coverBg} 0%, ${coverBg} 58%, color-mix(in srgb, ${coverBg} 78%, black) 100%)`,
        color: coverFg,
      }}
      data-testid="cover-placeholder"
      data-cover-style={selectedCoverStyle}
      role="img"
      aria-label={`No cover for ${accessibleAlt}`}
    >
      <CoverDecoration style={selectedCoverStyle} foreground={coverFg} />
      <div
        aria-hidden="true"
        className="absolute inset-y-0 left-0 w-1 bg-black/25"
      />
      <div className="relative flex h-full w-full flex-col justify-between p-4">
        <div
          className={cn(
            "line-clamp-4 text-balance font-bold leading-tight",
            sizes.title,
            useBoldTitle && "my-auto text-center text-2xl font-extrabold",
            useSerifTitle && "font-serif",
          )}
        >
          {book.title}
        </div>
        {!useBoldTitle && fallbackSubtitle && (
          <div
            className={cn(
              "line-clamp-2 font-medium opacity-80",
              sizes.subtitle,
              useSerifTitle && "font-serif",
            )}
          >
            {fallbackSubtitle}
          </div>
        )}
        {!useBoldTitle && !fallbackSubtitle && (
          <BookOpen className={cn(sizes.icon, "self-end opacity-65")} />
        )}
      </div>
    </div>
  );
}

export { BookCover };
export type { BookCoverProps, BookCoverSize, BookCoverStyle };
