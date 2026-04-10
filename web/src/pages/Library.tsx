import { useState, useCallback, useEffect } from 'react'
import { useSearchParams, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import {
  Plus,
  Search,
  X,
  Grid3x3,
  List,
  Filter,
  ChevronLeft,
  ChevronRight,
  Library as LibraryIcon,
} from 'lucide-react'

import { getBooks, search } from '@/lib/api'
import type { Book, BookFilters, ListResponse } from '@/lib/types'
import { formatRelativeTime } from '@/lib/format'

import BookCard from '@/components/BookCard'
import BookGrid from '@/components/BookGrid'
import FilterPanel from '@/components/FilterPanel'
import NoSearchResults from '@/components/NoSearchResults'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from '@/components/ui/table'

// ---------------------------------------------------------------------------
// Sub-sections
// ---------------------------------------------------------------------------

function GridSkeleton() {
  return (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(240px,1fr))] gap-6">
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
    </div>
  )
}

function ListSkeleton() {
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Title</TableHead>
          <TableHead>Subtitle</TableHead>
          <TableHead>Language</TableHead>
          <TableHead className="text-right">Pages</TableHead>
          <TableHead>Added</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {Array.from({ length: 8 }).map((_, i) => (
          <TableRow key={i}>
            <TableCell><Skeleton className="h-4 w-40" /></TableCell>
            <TableCell><Skeleton className="h-4 w-32" /></TableCell>
            <TableCell><Skeleton className="h-4 w-12" /></TableCell>
            <TableCell className="text-right"><Skeleton className="ml-auto h-4 w-10" /></TableCell>
            <TableCell><Skeleton className="h-4 w-20" /></TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function EmptyLibrary({ onAdd }: { onAdd: () => void }) {
  return (
    <div className="flex flex-col items-center justify-center gap-4 rounded-lg border border-dashed border-border py-20 text-center">
      <div className="flex h-16 w-16 items-center justify-center rounded-full bg-muted">
        <LibraryIcon className="h-8 w-8 text-muted-foreground" />
      </div>
      <h2 className="text-xl font-semibold text-foreground">
        Your library is empty
      </h2>
      <p className="max-w-sm text-sm text-muted-foreground">
        Start building your collection by adding your first book.
      </p>
      <Button onClick={onAdd}>
        <Plus className="mr-1 h-4 w-4" /> Add your first book
      </Button>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Main Component
// ---------------------------------------------------------------------------

type ViewMode = 'grid' | 'list'

function Library() {
  const [searchParams, setSearchParams] = useSearchParams()
  const navigate = useNavigate()
  const q = searchParams.get('q') ?? ''

  const [viewMode, setViewMode] = useState<ViewMode>('grid')
  const [page, setPage] = useState(0)

  // Read filters from URL search params
  const filters: BookFilters = {
    category: searchParams.get('category') ? Number(searchParams.get('category')) : undefined,
    tag: searchParams.get('tag') ? Number(searchParams.get('tag')) : undefined,
    language: searchParams.get('language') || undefined,
    sort: searchParams.get('sort') || undefined,
    readingStatus: searchParams.get('readingStatus') || undefined,
  }

  const hasActiveFilters = Boolean(filters.category || filters.tag || filters.language || filters.sort || filters.readingStatus)

  const limit = viewMode === 'grid' ? 12 : 20
  const offset = page * limit

  // Reset page when search query changes
  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- synchronizing derived state from URL params
    setPage(0)
  }, [q])

  const handleFiltersChange = useCallback((newFilters: BookFilters) => {
    setPage(0)
    const params: Record<string, string> = {}
    if (q) params.q = q
    if (newFilters.category) params.category = String(newFilters.category)
    if (newFilters.tag) params.tag = String(newFilters.tag)
    if (newFilters.language) params.language = newFilters.language
    if (newFilters.sort) params.sort = newFilters.sort
    if (newFilters.readingStatus) params.readingStatus = newFilters.readingStatus
    setSearchParams(params)
  }, [q, setSearchParams])

  // Reset page when switching views
  const handleViewChange = useCallback(
    (mode: ViewMode) => {
      setViewMode(mode)
      setPage(0)
    },
    [],
  )

  // ----- Data fetching -----
  const {
    data,
    isLoading,
    isError,
  } = useQuery<ListResponse<Book>>({
    queryKey: ['books', { limit, offset, q, ...filters }],
    queryFn: () =>
      q
        ? search(q, { limit, offset })
        : getBooks({ limit, offset, ...filters }),
  })

  const books = data?.data ?? []
  const total = data?.meta?.total ?? 0
  const showing = books.length
  const rangeStart = total === 0 ? 0 : offset + 1
  const rangeEnd = offset + showing
  const hasNext = rangeEnd < total
  const hasPrev = page > 0

  // ----- Search handlers -----
  const handleSearchSubmit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const fd = new FormData(e.currentTarget)
    const value = (fd.get('q') as string).trim()
    setPage(0)
    if (value) {
      // When searching, only keep the q param (filters are hidden during search)
      setSearchParams({ q: value })
    } else {
      // When clearing search, restore any active filters
      const params: Record<string, string> = {}
      if (filters.category) params.category = String(filters.category)
      if (filters.tag) params.tag = String(filters.tag)
      if (filters.language) params.language = filters.language
      if (filters.sort) params.sort = filters.sort
      if (filters.readingStatus) params.readingStatus = filters.readingStatus
      setSearchParams(params)
    }
  }

  const clearSearch = () => {
    setPage(0)
    // When clearing search, restore any active filters
    const params: Record<string, string> = {}
    if (filters.category) params.category = String(filters.category)
    if (filters.tag) params.tag = String(filters.tag)
    if (filters.language) params.language = filters.language
    if (filters.sort) params.sort = filters.sort
    if (filters.readingStatus) params.readingStatus = filters.readingStatus
    setSearchParams(params)
  }

  // ----- Render -----
  return (
    <div className="flex flex-col gap-6">
      {/* Header row */}
      <div className="flex items-center justify-between">
        <h1 className="text-3xl font-bold text-foreground">Library</h1>
        <Button onClick={() => navigate('/books/new')}>
          <Plus className="mr-1 h-4 w-4" /> Add Book
        </Button>
      </div>

      {/* Search bar */}
      <form
        onSubmit={handleSearchSubmit}
        className="flex items-center gap-2"
      >
        <div className="relative flex-1">
          <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            name="q"
            defaultValue={q}
            key={q} // re-mount when q changes externally
            placeholder="Search books..."
            className="pl-9"
          />
        </div>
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

      {q && (
        <p className="text-sm text-muted-foreground">
          Search results for&nbsp;
          <span className="font-medium text-foreground">&lsquo;{q}&rsquo;</span>
        </p>
      )}

      {/* Filter panel - hidden when searching via FTS */}
      {!q && (
        <FilterPanel filters={filters} onFiltersChange={handleFiltersChange} />
      )}

      {/* View toggle + pagination info */}
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-1 rounded-md border border-border p-0.5">
          <Button
            variant={viewMode === 'grid' ? 'secondary' : 'ghost'}
            size="sm"
            onClick={() => handleViewChange('grid')}
            aria-label="Grid view"
          >
            <Grid3x3 className="h-4 w-4" />
          </Button>
          <Button
            variant={viewMode === 'list' ? 'secondary' : 'ghost'}
            size="sm"
            onClick={() => handleViewChange('list')}
            aria-label="List view"
          >
            <List className="h-4 w-4" />
          </Button>
        </div>

        {!isLoading && total > 0 && (
          <span className="text-sm text-muted-foreground">
            Showing {rangeStart}&ndash;{rangeEnd} of {total} books
          </span>
        )}
      </div>

      {/* Content area */}
      {isLoading ? (
        viewMode === 'grid' ? <GridSkeleton /> : <ListSkeleton />
      ) : isError ? (
        <p className="py-10 text-center text-sm text-destructive">
          Failed to load books. Please try again later.
        </p>
      ) : books.length === 0 && q ? (
        <NoSearchResults query={q} onClear={clearSearch} />
      ) : books.length === 0 && hasActiveFilters ? (
        <div className="flex flex-col items-center justify-center gap-4 rounded-lg border border-dashed border-border py-20 text-center">
          <div className="flex h-16 w-16 items-center justify-center rounded-full bg-muted">
            <Filter className="h-8 w-8 text-muted-foreground" />
          </div>
          <h2 className="text-xl font-semibold text-foreground">No matching books</h2>
          <p className="max-w-sm text-sm text-muted-foreground">
            No books match your current filters. Try adjusting or clearing your filters.
          </p>
          <Button variant="outline" onClick={() => handleFiltersChange({})}>
            Clear Filters
          </Button>
        </div>
      ) : books.length === 0 ? (
        <EmptyLibrary onAdd={() => navigate('/books/new')} />
      ) : viewMode === 'grid' ? (
        <BookGrid>
          {books.map((book) => (
            <BookCard key={book.id} book={book} />
          ))}
        </BookGrid>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Title</TableHead>
              <TableHead>Subtitle</TableHead>
              <TableHead>Language</TableHead>
              <TableHead className="text-right">Pages</TableHead>
              <TableHead>Added</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {books.map((book) => (
              <TableRow key={book.id} className="cursor-pointer" onClick={() => navigate(`/books/${book.id}`)}>
                <TableCell className="font-medium">{book.title}</TableCell>
                <TableCell className="text-muted-foreground">
                  {book.subtitle ?? '\u2014'}
                </TableCell>
                <TableCell>
                  {book.language ? (
                    <Badge variant="secondary">{book.language}</Badge>
                  ) : (
                    '\u2014'
                  )}
                </TableCell>
                <TableCell className="text-right">
                  {book.pageCount ?? '\u2014'}
                </TableCell>
                <TableCell className="text-muted-foreground">
                  {formatRelativeTime(book.createdAt)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}

      {/* Pagination */}
      {!isLoading && total > limit && (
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

export default Library
