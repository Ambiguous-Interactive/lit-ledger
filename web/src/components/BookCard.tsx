import { Link } from 'react-router-dom'
import { BookOpen } from 'lucide-react'

import type { Book } from '@/lib/types'
import { cn } from '@/lib/utils'
import { coverColor, formatRelativeTime } from '@/lib/format'

import { Card } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'

function BookCard({ book }: { book: Book }) {
  return (
    <Link to={`/books/${book.id}`} className="block">
      <Card
        className="group flex flex-col overflow-hidden transition-shadow hover:shadow-lg"
      >
        {/* Cover placeholder */}
        <div
          className={cn(
            'flex h-40 items-center justify-center',
            coverColor(book.id),
          )}
        >
          <BookOpen className="h-10 w-10 text-white/70" />
        </div>

        <div className="flex flex-1 flex-col gap-1 p-4">
          <h3 className="line-clamp-2 font-bold leading-snug text-card-foreground">
            {book.title}
          </h3>
          {book.subtitle && (
            <p className="line-clamp-1 text-sm text-muted-foreground">
              {book.subtitle}
            </p>
          )}
          <div className="mt-auto flex items-center justify-between pt-2">
            {book.language ? (
              <Badge variant="secondary">{book.language}</Badge>
            ) : (
              <span />
            )}
            <span className="text-xs text-muted-foreground">
              Added {formatRelativeTime(book.createdAt)}
            </span>
          </div>
        </div>
      </Card>
    </Link>
  )
}

export default BookCard
