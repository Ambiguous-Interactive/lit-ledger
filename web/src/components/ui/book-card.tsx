import * as React from "react";
import { Link, type LinkProps } from "react-router-dom";

import MediaTypeBadge from "@/components/MediaTypeBadge";
import SourceBadge from "@/components/SourceBadge";
import { Badge } from "@/components/ui/badge";
import { BookCover } from "@/components/ui/book-cover";
import { Card } from "@/components/ui/card";
import { formatRelativeTime } from "@/lib/format";
import type { Book } from "@/lib/types";
import { cn } from "@/lib/utils";

const ALLOWED_FOOTER_ELEMENTS = new Set([
  "b",
  "br",
  "code",
  "div",
  "em",
  "i",
  "p",
  "small",
  "span",
  "strong",
  "time",
]);

const INTERACTIVE_FOOTER_ROLES = new Set([
  "button",
  "checkbox",
  "combobox",
  "link",
  "menuitem",
  "option",
  "radio",
  "searchbox",
  "slider",
  "spinbutton",
  "switch",
  "textbox",
]);

function propExists(props: Record<string, unknown>, prop: string): boolean {
  return Object.prototype.hasOwnProperty.call(props, prop);
}

function assertNonInteractiveFooter(node: React.ReactNode): void {
  React.Children.forEach(node, (child) => {
    if (!React.isValidElement(child)) return;
    const childProps = child.props as Record<string, unknown> & {
      children?: React.ReactNode;
      role?: unknown;
    };
    if (child.type !== React.Fragment && typeof child.type !== "string") {
      throw new Error(
        "BookCard footer must be non-interactive native markup; received a custom component inside a card link.",
      );
    }
    if (
      typeof child.type === "string" &&
      !ALLOWED_FOOTER_ELEMENTS.has(child.type)
    ) {
      throw new Error(
        `BookCard footer must be non-interactive native markup; received <${child.type}> inside a card link.`,
      );
    }
    const role = childProps.role;
    const roleTokens =
      typeof role === "string" ? role.trim().split(/\s+/).filter(Boolean) : [];
    const interactiveRole = roleTokens.find((token) =>
      INTERACTIVE_FOOTER_ROLES.has(token),
    );
    if (interactiveRole) {
      throw new Error(
        `BookCard footer must be non-interactive; received role="${interactiveRole}" inside a card link.`,
      );
    }
    if (
      propExists(childProps, "tabIndex") ||
      propExists(childProps, "contentEditable")
    ) {
      throw new Error(
        "BookCard footer must be non-interactive; focusable footer content cannot be nested inside a card link.",
      );
    }
    for (const prop of Object.keys(childProps)) {
      if (/^on[A-Z]/.test(prop)) {
        throw new Error(
          "BookCard footer must be non-interactive; event handlers cannot be nested inside a card link.",
        );
      }
    }
    assertNonInteractiveFooter(childProps.children);
  });
}

interface BookCardProps extends Omit<
  LinkProps,
  "children" | "to" | "aria-label"
> {
  book: Book;
  to?: LinkProps["to"];
  /**
   * Non-interactive footer content for badges or status text. Avoid buttons,
   * links, menus, or form controls because the whole card is already a link.
   */
  footer?: React.ReactNode;
  cardClassName?: string;
  coverClassName?: string;
  contentClassName?: string;
  "aria-label"?: string;
}

function BookCard({
  book,
  to = `/books/${book.id}`,
  footer,
  className,
  cardClassName,
  coverClassName,
  contentClassName,
  "aria-label": ariaLabel,
  ...props
}: BookCardProps) {
  if (footer !== undefined) {
    assertNonInteractiveFooter(footer);
  }

  const titleId = React.useId();
  const subtitleId = React.useId();
  const labelledBy = book.subtitle ? `${titleId} ${subtitleId}` : titleId;

  return (
    <Link
      to={to}
      aria-label={ariaLabel}
      aria-labelledby={ariaLabel ? undefined : labelledBy}
      className={cn("group block h-full focus-visible:outline-none", className)}
      {...props}
    >
      <Card
        data-testid="book-card-surface"
        className={cn(
          "flex h-full flex-col overflow-hidden transition-[box-shadow,transform] duration-150 ease-out group-hover:shadow-lg group-focus-visible:ring-2 group-focus-visible:ring-primary group-focus-visible:ring-offset-2 group-focus-visible:ring-offset-background",
          cardClassName,
        )}
      >
        <div
          data-testid="book-card-cover"
          className={cn(
            "aspect-[2/3] w-full overflow-hidden bg-card [&_img]:h-full [&_img]:w-full",
            coverClassName,
          )}
        >
          <BookCover
            book={book}
            alt={book.subtitle ? `${book.title}: ${book.subtitle}` : book.title}
            size="card"
            className="h-full w-full rounded-none"
          />
        </div>

        <div className={cn("flex flex-1 flex-col gap-1 p-4", contentClassName)}>
          <h3
            id={titleId}
            className="line-clamp-2 min-h-[2.75rem] font-bold leading-snug text-card-foreground"
          >
            {book.title}
          </h3>
          <p
            id={book.subtitle ? subtitleId : undefined}
            data-testid="book-card-subtitle"
            aria-hidden={book.subtitle ? undefined : "true"}
            className="line-clamp-1 min-h-5 text-sm text-muted-foreground"
          >
            {book.subtitle}
          </p>
          <div
            data-testid="book-card-footer"
            className="mt-auto flex min-h-7 flex-wrap items-center gap-2 pt-2"
          >
            {footer ?? (
              <>
                {book.language && (
                  <Badge variant="secondary">{book.language}</Badge>
                )}
                {book.source && <SourceBadge source={book.source} />}
                {book.mediaType && (
                  <MediaTypeBadge mediaType={book.mediaType} />
                )}
                <span className="ml-auto text-xs text-muted-foreground">
                  Added {formatRelativeTime(book.createdAt)}
                </span>
              </>
            )}
          </div>
        </div>
      </Card>
    </Link>
  );
}

export { BookCard };
export type { BookCardProps };
