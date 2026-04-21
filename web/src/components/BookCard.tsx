import { Link } from "react-router-dom";

import type { Book } from "@/lib/types";
import { formatRelativeTime } from "@/lib/format";

import { Card } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import BookCover from "@/components/BookCover";
import SourceBadge from "@/components/SourceBadge";
import MediaTypeBadge from "@/components/MediaTypeBadge";

function BookCard({ book }: { book: Book }) {
  return (
    <Link to={`/books/${book.id}`} className="block">
      <Card className="group flex flex-col overflow-hidden transition-shadow hover:shadow-lg">
        <BookCover book={book} size="card" />

        <div className="flex flex-1 flex-col gap-1 p-4">
          <h3 className="line-clamp-2 font-bold leading-snug text-card-foreground">
            {book.title}
          </h3>
          {book.subtitle && (
            <p className="line-clamp-1 text-sm text-muted-foreground">
              {book.subtitle}
            </p>
          )}
          <div className="mt-auto flex flex-wrap items-center gap-2 pt-2">
            {book.language && (
              <Badge variant="secondary">{book.language}</Badge>
            )}
            {book.source && <SourceBadge source={book.source} />}
            {book.mediaType && <MediaTypeBadge mediaType={book.mediaType} />}
            <span className="ml-auto text-xs text-muted-foreground">
              Added {formatRelativeTime(book.createdAt)}
            </span>
          </div>
        </div>
      </Card>
    </Link>
  );
}

export default BookCard;
