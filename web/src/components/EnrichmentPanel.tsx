import { useEffect, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Sparkles, Check, AlertCircle, Clock, ChevronDown, ChevronUp, Loader2 } from 'lucide-react'

import { enrichBook, getBookMetadataSources, updateBook } from '@/lib/api'
import type { Book, BookMetadata, EnrichmentResult, SourceResult, CreateBookRequest } from '@/lib/types'
import { formatRelativeTime } from '@/lib/format'
import { cn } from '@/lib/utils'

import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Separator } from '@/components/ui/separator'

interface EnrichmentPanelProps {
  bookId: number
  book: Book
}

/** Fields that can be applied to the Book model from enrichment metadata. */
const APPLICABLE_FIELD_KEYS = [
  'title', 'subtitle', 'description', 'pageCount', 'language', 'publicationDate', 'coverUrl',
] as const

/** Returns the non-empty metadata field names for a BookMetadata object. */
function getPopulatedFields(meta: BookMetadata): string[] {
  const fields: string[] = []
  if (meta.title) fields.push('title')
  if (meta.subtitle) fields.push('subtitle')
  if (meta.description) fields.push('description')
  if (meta.authors && meta.authors.length > 0) fields.push('authors')
  if (meta.publishers && meta.publishers.length > 0) fields.push('publishers')
  if (meta.publicationDate) fields.push('publicationDate')
  if (meta.language) fields.push('language')
  if (meta.pageCount != null) fields.push('pageCount')
  if (meta.categories && meta.categories.length > 0) fields.push('categories')
  if (meta.coverUrl) fields.push('coverUrl')
  if (meta.isbn10) fields.push('isbn10')
  if (meta.isbn13) fields.push('isbn13')
  if (meta.lccn) fields.push('lccn')
  if (meta.oclc) fields.push('oclc')
  if (meta.openLibraryId) fields.push('openLibraryId')
  if (meta.googleId) fields.push('googleId')
  return fields
}

/** Human-readable label for a metadata field key. */
function fieldLabel(key: string): string {
  const labels: Record<string, string> = {
    title: 'Title',
    subtitle: 'Subtitle',
    description: 'Description',
    authors: 'Authors',
    publishers: 'Publishers',
    publicationDate: 'Publication Date',
    language: 'Language',
    pageCount: 'Page Count',
    categories: 'Categories',
    coverUrl: 'Cover URL',
    isbn10: 'ISBN-10',
    isbn13: 'ISBN-13',
    lccn: 'LCCN',
    oclc: 'OCLC',
    openLibraryId: 'Open Library ID',
    googleId: 'Google Books ID',
  }
  return labels[key] ?? key
}

/** Renders the value for a given metadata field. */
function fieldValue(meta: BookMetadata, key: string): string {
  const val = meta[key as keyof BookMetadata]
  if (val == null) return ''
  if (Array.isArray(val)) return val.join(', ')
  return String(val)
}

/** Source display name */
function sourceName(source: string): string {
  const names: Record<string, string> = {
    openlibrary: 'Open Library',
    google: 'Google Books',
    loc: 'Library of Congress',
  }
  return names[source] ?? source
}

function SourceStatusBadge({ result }: { result: SourceResult }) {
  if (result.error) {
    return (
      <Badge variant="destructive" className="gap-1">
        <AlertCircle className="h-3 w-3" />
        Error
      </Badge>
    )
  }
  if (result.metadata) {
    return (
      <Badge variant="secondary" className="gap-1 bg-emerald-100 text-emerald-800 dark:bg-emerald-900/30 dark:text-emerald-400">
        <Check className="h-3 w-3" />
        Found
      </Badge>
    )
  }
  return (
    <Badge variant="outline" className="gap-1">
      No data
    </Badge>
  )
}

function MergedMetadataView({ merged }: { merged: BookMetadata }) {
  const fields = getPopulatedFields(merged)

  if (fields.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">No metadata found from external sources.</p>
    )
  }

  return (
    <div className="space-y-3">
      <p className="text-sm font-medium text-foreground">Merged Metadata</p>
      <div className="grid gap-3 sm:grid-cols-2">
        {fields.map((key) => {
          const value = fieldValue(merged, key)
          return (
            <div key={key}>
              <p className="text-xs font-medium text-muted-foreground">{fieldLabel(key)}</p>
              <p className="text-sm break-words">
                {key === 'description'
                  ? value.slice(0, 200) + (value.length > 200 ? '...' : '')
                  : value}
              </p>
            </div>
          )
        })}
      </div>
    </div>
  )
}

function SourceDetailRow({ result }: { result: SourceResult }) {
  const [expanded, setExpanded] = useState(false)
  const fields = result.metadata ? getPopulatedFields(result.metadata) : []

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2">
          <span className="text-sm font-medium">{sourceName(result.source)}</span>
          <SourceStatusBadge result={result} />
        </div>
        {fields.length > 0 && (
          <Button
            variant="ghost"
            size="sm"
            onClick={() => setExpanded(!expanded)}
            className="h-7 px-2"
            aria-label={expanded ? 'Collapse source details' : 'Expand source details'}
          >
            {expanded ? (
              <ChevronUp className="h-3.5 w-3.5" />
            ) : (
              <ChevronDown className="h-3.5 w-3.5" />
            )}
          </Button>
        )}
      </div>

      {result.error && (
        <p className="text-xs text-destructive">{result.error}</p>
      )}

      {expanded && result.metadata && fields.length > 0 && (
        <div className="ml-4 rounded border border-border bg-muted/30 p-3">
          <p className="text-xs font-medium text-muted-foreground mb-2">
            Fields provided ({fields.length})
          </p>
          <div className="flex flex-wrap gap-1.5">
            {fields.map((f) => (
              <Badge key={f} variant="outline" className="text-xs">
                {fieldLabel(f)}
              </Badge>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

function EnrichmentPanel({ bookId, book }: EnrichmentPanelProps) {
  const queryClient = useQueryClient()
  const [enrichmentResult, setEnrichmentResult] = useState<EnrichmentResult | null>(null)
  const [selectedFields, setSelectedFields] = useState<Set<string>>(new Set())
  const [showApplySuccess, setShowApplySuccess] = useState(false)
  const [applyError, setApplyError] = useState<string | null>(null)

  const sourcesQuery = useQuery({
    queryKey: ['books', bookId, 'metadata-sources'],
    queryFn: () => getBookMetadataSources(bookId),
  })

  const enrichMutation = useMutation({
    mutationFn: () => enrichBook(bookId),
    onSuccess: (response) => {
      const result = response.data
      setEnrichmentResult(result)
      // Pre-select only applicable fields that have values different from current book
      const populatedFields = getPopulatedFields(result.merged)
      const applicableSet = new Set<string>(APPLICABLE_FIELD_KEYS)
      const toSelect = new Set<string>()
      for (const field of populatedFields) {
        if (!applicableSet.has(field)) continue
        // Select fields that are either missing on the book or could be updated
        const bookField = field as keyof Book
        if (bookField in book) {
          const currentVal = book[bookField]
          if (currentVal == null || currentVal === '' || currentVal === 0) {
            toSelect.add(field)
          }
        } else {
          // coverUrl maps to coverImagePath on the book model
          if (field === 'coverUrl' && (!book.coverImagePath || book.coverImagePath === '')) {
            toSelect.add(field)
          }
        }
      }
      setSelectedFields(toSelect)
      // Refresh sources list
      queryClient.invalidateQueries({ queryKey: ['books', bookId, 'metadata-sources'] })
    },
  })

  const applyMutation = useMutation({
    mutationFn: (data: CreateBookRequest) => updateBook(bookId, data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['books', bookId] })
      setEnrichmentResult(null)
      setSelectedFields(new Set())
      setApplyError(null)
      setShowApplySuccess(true)
    },
  })

  useEffect(() => {
    if (!showApplySuccess) return
    const timer = setTimeout(() => setShowApplySuccess(false), 4000)
    return () => clearTimeout(timer)
  }, [showApplySuccess])

  function handleEnrich() {
    enrichMutation.mutate()
  }

  function handleApply() {
    if (!enrichmentResult) return

    const merged = enrichmentResult.merged
    const data: CreateBookRequest = {
      title: book.title,
      subtitle: book.subtitle,
      description: book.description,
      pageCount: book.pageCount,
      language: book.language,
      publicationDate: book.publicationDate,
      coverImagePath: book.coverImagePath,
    }

    // Only apply selected fields that map to the Book model
    if (selectedFields.has('title') && merged.title) {
      data.title = merged.title
    }
    if (selectedFields.has('subtitle') && merged.subtitle) {
      data.subtitle = merged.subtitle
    }
    if (selectedFields.has('description') && merged.description) {
      data.description = merged.description
    }
    if (selectedFields.has('pageCount') && merged.pageCount != null) {
      data.pageCount = merged.pageCount
    }
    if (selectedFields.has('language') && merged.language) {
      data.language = merged.language
    }
    if (selectedFields.has('publicationDate') && merged.publicationDate) {
      data.publicationDate = merged.publicationDate
    }
    if (selectedFields.has('coverUrl') && merged.coverUrl) {
      data.coverImagePath = merged.coverUrl
    }

    // Validate title is non-empty
    if (!data.title) {
      const mergedTitle = merged.title
      if (mergedTitle) {
        data.title = mergedTitle
      } else {
        setApplyError('Cannot apply changes: book title would be empty.')
        return
      }
    }

    setApplyError(null)
    applyMutation.mutate(data)
  }

  function toggleField(field: string) {
    setSelectedFields((prev) => {
      const next = new Set(prev)
      if (next.has(field)) {
        next.delete(field)
      } else {
        next.add(field)
      }
      return next
    })
  }

  const existingSources = sourcesQuery.data?.data ?? []
  const applicableFields = enrichmentResult
    ? getPopulatedFields(enrichmentResult.merged).filter((f) =>
        (APPLICABLE_FIELD_KEYS as readonly string[]).includes(f),
      )
    : []

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center justify-between">
          <CardTitle>Metadata Enrichment</CardTitle>
          <Button
            variant="outline"
            size="sm"
            onClick={handleEnrich}
            disabled={enrichMutation.isPending}
            className="gap-1.5"
          >
            {enrichMutation.isPending ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Sparkles className="h-4 w-4" />
            )}
            {enrichMutation.isPending ? 'Searching...' : 'Enrich from External Sources'}
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {/* Status messages for screen readers */}
        <div aria-live="polite" className="sr-only">
          {enrichMutation.isError && `Error: Failed to fetch metadata: ${enrichMutation.error.message}`}
          {applyMutation.isError && `Error: Failed to apply changes: ${applyMutation.error.message}`}
          {applyError && `Error: ${applyError}`}
          {showApplySuccess && 'Changes applied successfully.'}
        </div>

        {/* Error state */}
        {enrichMutation.isError && (
          <div className="rounded border border-destructive/50 bg-destructive/10 p-3">
            <p className="text-sm text-destructive">
              Failed to fetch metadata: {enrichMutation.error.message}
            </p>
          </div>
        )}

        {/* Success feedback after apply */}
        {showApplySuccess && (
          <div className="rounded border border-emerald-500/50 bg-emerald-50 p-3 dark:bg-emerald-900/20">
            <p className="text-sm text-emerald-700 dark:text-emerald-400">
              Changes applied successfully.
            </p>
          </div>
        )}

        {/* Enrichment results */}
        {enrichmentResult && (
          <div className="space-y-4">
            <MergedMetadataView merged={enrichmentResult.merged} />

            <Separator />

            {/* Source details */}
            <div className="space-y-3">
              <p className="text-sm font-medium text-foreground">Sources</p>
              {enrichmentResult.sources.map((source) => (
                <SourceDetailRow key={source.source} result={source} />
              ))}
            </div>

            {/* Apply controls */}
            {applicableFields.length > 0 && (
              <>
                <Separator />
                <div className="space-y-3">
                  <p className="text-sm font-medium text-foreground">Apply to Book</p>
                  <p className="text-xs text-muted-foreground">
                    Select which fields to update on this book.
                  </p>
                  <div className="flex flex-wrap gap-2">
                    {applicableFields.map((field) => {
                      const isSelected = selectedFields.has(field)
                      return (
                        <button
                          key={field}
                          type="button"
                          onClick={() => toggleField(field)}
                          aria-pressed={isSelected}
                          className={cn(
                            'inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-xs font-semibold transition-colors cursor-pointer',
                            isSelected
                              ? 'border-primary bg-primary/10 text-primary'
                              : 'border-border text-muted-foreground',
                          )}
                        >
                          {isSelected && <Check className="h-3 w-3" />}
                          {fieldLabel(field)}
                        </button>
                      )
                    })}
                  </div>
                  <div className="flex items-center gap-2">
                    <Button
                      size="sm"
                      onClick={handleApply}
                      disabled={selectedFields.size === 0 || applyMutation.isPending}
                    >
                      {applyMutation.isPending ? (
                        <Loader2 className="h-3.5 w-3.5 animate-spin mr-1.5" />
                      ) : (
                        <Check className="h-3.5 w-3.5 mr-1.5" />
                      )}
                      Apply Selected Fields
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      onClick={() => {
                        setEnrichmentResult(null)
                        setSelectedFields(new Set())
                      }}
                      disabled={applyMutation.isPending}
                    >
                      Dismiss
                    </Button>
                  </div>
                  {applyMutation.isError && (
                    <p className="text-sm text-destructive">
                      Failed to apply changes: {applyMutation.error.message}
                    </p>
                  )}
                  {applyError && (
                    <p className="text-sm text-destructive">
                      {applyError}
                    </p>
                  )}
                </div>
              </>
            )}
          </div>
        )}

        {/* Previously fetched sources */}
        {existingSources.length > 0 && !enrichmentResult && (
          <div className="space-y-3">
            <div className="flex items-center gap-2">
              <Clock className="h-4 w-4 text-muted-foreground" />
              <p className="text-sm font-medium text-muted-foreground">Previous Enrichments</p>
            </div>
            <div className="space-y-2">
              {existingSources.map((source) => (
                <div key={source.id} className="flex items-center justify-between text-sm">
                  <span>{sourceName(source.source)}</span>
                  <span className="text-xs text-muted-foreground">
                    {formatRelativeTime(source.fetchedAt)}
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}

        {/* Empty state */}
        {!enrichmentResult && existingSources.length === 0 && !enrichMutation.isPending && (
          <p className="text-sm text-muted-foreground">
            Fetch metadata from Open Library, Google Books, and Library of Congress to enrich this book's details.
          </p>
        )}
      </CardContent>
    </Card>
  )
}

export default EnrichmentPanel
