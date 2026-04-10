import { useState, useCallback } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import {
  Search,
  X,
  ChevronLeft,
  ChevronRight,
} from 'lucide-react'

import { search } from '@/lib/api'
import type { Book, ListResponse } from '@/lib/types'

import BookCard from '@/components/BookCard'
import BookGrid from '@/components/BookGrid'
import NoSearchResults from '@/components/NoSearchResults'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'

function SearchGridSkeleton() {
  return (
    <BookGrid>
      {Array.from({ length: 6 }).map((_, i) => (
        <Card key={i} className="flex flex-col overflow-hidden">
          <Skeleton className="h-40 rounded-none" />
          <div className="flex flex-col gap-2 p-4">
            <Skeleton className="h-5 w-3/4" />
            <Skeleton className="h-4 w-1/2" />
            <div className="mt-4 flex justify-between">
              <Skeleton className="h-5 w-12 rounded-full" />
              <Skeleton className="h-4 w-16" />
            </div>
          </div>
        </Card>
      ))}
    </BookGrid>
  )
}

function EmptySearch() {
  return (
    <div className="flex flex-col items-center justify-center gap-4 rounded-lg border border-dashed border-border py-20 text-center">
      <div className="flex h-16 w-16 items-center justify-center rounded-full bg-muted">
        <Search className="h-8 w-8 text-muted-foreground" />
      </div>
      <h2 className="text-xl font-semibold text-foreground">
        Search your library
      </h2>
      <p className="max-w-sm text-sm text-muted-foreground">
        Enter a search term above to find books in your collection.
      </p>
    </div>
  )
}

function SearchPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const q = searchParams.get('q') ?? ''
  const [page, setPage] = useState(0)

  const limit = 12
  const offset = page * limit

  const handleSearchSubmit = useCallback(
    (e: React.FormEvent<HTMLFormElement>) => {
      e.preventDefault()
      const fd = new FormData(e.currentTarget)
      const value = (fd.get('q') as string).trim()
      setPage(0)
      if (value) {
        setSearchParams({ q: value })
      } else {
        setSearchParams({})
      }
    },
    [setSearchParams],
  )

  const clearSearch = useCallback(() => {
    setPage(0)
    setSearchParams({})
  }, [setSearchParams])

  const {
    data,
    isLoading,
    isError,
  } = useQuery<ListResponse<Book>>({
    queryKey: ['search', { q, limit, offset }],
    queryFn: () => search(q, { limit, offset }),
    enabled: q.length > 0,
  })

  const allBooks = data?.data ?? []

  const total = data?.meta?.total ?? 0
  const rangeEnd = offset + (data?.data.length ?? 0)
  const hasNext = rangeEnd < total
  const hasPrev = page > 0

  return (
    <div className="flex flex-col gap-6">
      <h1 className="text-3xl font-bold text-foreground">Search</h1>

      {/* Search input */}
      <form
        onSubmit={handleSearchSubmit}
        className="flex items-center gap-2"
      >
        <div className="relative flex-1">
          <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            name="q"
            defaultValue={q}
            key={q}
            placeholder="Search books..."
            className="pl-9"
            aria-label="Search query"
          />
        </div>
        <Button type="submit">Search</Button>
        {q && (
          <Button
            type="button"
            variant="ghost"
            size="icon"
            onClick={clearSearch}
            aria-label="Clear search"
          >
            <X className="h-4 w-4" />
          </Button>
        )}
      </form>

      {/* Results info */}
      {q && !isLoading && total > 0 && (
        <p className="text-sm text-muted-foreground">
          Found <span className="font-medium text-foreground">{total}</span> book{total !== 1 ? 's' : ''} matching&nbsp;
          <span className="font-medium text-foreground">&lsquo;{q}&rsquo;</span>
        </p>
      )}

      {/* Content area */}
      {!q ? (
        <EmptySearch />
      ) : isLoading ? (
        <SearchGridSkeleton />
      ) : isError ? (
        <p className="py-10 text-center text-sm text-destructive">
          Failed to search. Please try again later.
        </p>
      ) : allBooks.length === 0 ? (
        <NoSearchResults query={q} onClear={clearSearch} />
      ) : (
        <BookGrid>
          {allBooks.map((book) => (
            <BookCard key={book.id} book={book} />
          ))}
        </BookGrid>
      )}

      {/* Pagination */}
      {!isLoading && q && total > limit && (
        <div className="flex items-center justify-end gap-2">
          <Button
            variant="outline"
            size="sm"
            disabled={!hasPrev}
            onClick={() => setPage((p) => p - 1)}
          >
            <ChevronLeft className="mr-1 h-4 w-4" /> Previous
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={!hasNext}
            onClick={() => setPage((p) => p + 1)}
          >
            Next <ChevronRight className="ml-1 h-4 w-4" />
          </Button>
        </div>
      )}
    </div>
  )
}

export default SearchPage
