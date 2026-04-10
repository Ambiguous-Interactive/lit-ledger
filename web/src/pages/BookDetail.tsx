import { useState } from 'react'
import { useParams, Link, useNavigate } from 'react-router-dom'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, BookOpen, Pencil, Trash2, Users, FolderTree, Tag } from 'lucide-react'

import { getBook, deleteBook, getBookRelationships, getAuthors, getCategories, getTags } from '@/lib/api'
import EnrichmentPanel from '@/components/EnrichmentPanel'
import { cn } from '@/lib/utils'
import { coverColor, formatDate, formatRelativeTime } from '@/lib/format'

import { Button, buttonVariants } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Separator } from '@/components/ui/separator'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '@/components/ui/dialog'

function BookDetailSkeleton() {
  return (
    <div className="space-y-6">
      <div className="flex items-center gap-4">
        <Skeleton className="h-9 w-9" />
        <Skeleton className="h-8 w-64" />
      </div>
      <div className="grid gap-6 lg:grid-cols-[280px_1fr]">
        <Skeleton className="h-72 rounded-lg" />
        <Card>
          <CardHeader>
            <Skeleton className="h-6 w-32" />
          </CardHeader>
          <CardContent className="space-y-3">
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-3/4" />
            <Skeleton className="h-4 w-1/2" />
            <Skeleton className="h-4 w-2/3" />
          </CardContent>
        </Card>
      </div>
    </div>
  )
}

function BookDetail() {
  const { id } = useParams<{ id: string }>()
  const bookId = Number(id)
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false)

  const bookQuery = useQuery({
    queryKey: ['books', bookId],
    queryFn: () => getBook(bookId),
    enabled: !isNaN(bookId),
  })

  const deleteMutation = useMutation({
    mutationFn: () => deleteBook(bookId),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['books'] })
      navigate('/library')
    },
  })

  const relationshipsQuery = useQuery({
    queryKey: ['books', bookId, 'relationships'],
    queryFn: () => getBookRelationships(bookId),
    enabled: !isNaN(bookId),
  })

  const authorsQuery = useQuery({
    queryKey: ['authors'],
    queryFn: () => getAuthors({ limit: 1000 }),
    enabled: !isNaN(bookId) && (relationshipsQuery.data?.authors?.length ?? 0) > 0,
  })

  const categoriesQuery = useQuery({
    queryKey: ['categories'],
    queryFn: () => getCategories(),
    enabled: !isNaN(bookId) && (relationshipsQuery.data?.categoryIds?.length ?? 0) > 0,
  })

  const tagsQuery = useQuery({
    queryKey: ['tags'],
    queryFn: () => getTags(),
    enabled: !isNaN(bookId) && (relationshipsQuery.data?.tagIds?.length ?? 0) > 0,
  })

  if (isNaN(bookId)) {
    return (
      <div className="space-y-4">
        <Link to="/library" className={buttonVariants({ variant: 'ghost', size: 'sm' })}>
          <ArrowLeft className="h-4 w-4" />
          Back to Library
        </Link>
        <p className="text-sm text-muted-foreground">Book not found.</p>
      </div>
    )
  }

  if (bookQuery.isLoading) {
    return <BookDetailSkeleton />
  }

  if (bookQuery.isError) {
    return (
      <div className="space-y-4">
        <Link to="/library" className={buttonVariants({ variant: 'ghost', size: 'sm' })}>
          <ArrowLeft className="h-4 w-4" />
          Back to Library
        </Link>
        <p className="text-sm text-destructive">Failed to load book details.</p>
      </div>
    )
  }

  const book = bookQuery.data?.data
  if (!book) {
    return (
      <div className="space-y-4">
        <Link to="/library" className={buttonVariants({ variant: 'ghost', size: 'sm' })}>
          <ArrowLeft className="h-4 w-4" />
          Back to Library
        </Link>
        <p className="text-sm text-muted-foreground">Book not found.</p>
      </div>
    )
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-3">
          <Link to="/library" className={buttonVariants({ variant: 'ghost', size: 'icon' })}>
            <ArrowLeft className="h-4 w-4" />
          </Link>
          <h1 className="text-3xl font-bold text-foreground">{book.title}</h1>
        </div>

        <div className="flex items-center gap-2">
          <Link
            to={`/books/${book.id}/edit`}
            className={buttonVariants({ variant: 'outline' })}
          >
            <Pencil className="h-4 w-4" />
            Edit
          </Link>
          <Button
            variant="destructive"
            onClick={() => setDeleteDialogOpen(true)}
          >
            <Trash2 className="h-4 w-4" />
            Delete
          </Button>
        </div>
      </div>

      {/* Main content */}
      <div className="grid gap-6 lg:grid-cols-[280px_1fr]">
        {/* Cover placeholder */}
        <div
          className={cn(
            'flex h-72 items-center justify-center rounded-lg',
            coverColor(book.id),
          )}
        >
          <BookOpen className="h-16 w-16 text-white/70" />
        </div>

        {/* Metadata card */}
        <Card>
          <CardHeader>
            <CardTitle>Book Details</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <div>
                <p className="text-sm font-medium text-muted-foreground">Title</p>
                <p className="text-sm">{book.title}</p>
              </div>
              {book.subtitle && (
                <div>
                  <p className="text-sm font-medium text-muted-foreground">Subtitle</p>
                  <p className="text-sm">{book.subtitle}</p>
                </div>
              )}
              {book.language && (
                <div>
                  <p className="text-sm font-medium text-muted-foreground">Language</p>
                  <Badge variant="secondary">{book.language}</Badge>
                </div>
              )}
              {book.pageCount != null && (
                <div>
                  <p className="text-sm font-medium text-muted-foreground">Page Count</p>
                  <p className="text-sm">{book.pageCount}</p>
                </div>
              )}
              {book.publicationDate && (
                <div>
                  <p className="text-sm font-medium text-muted-foreground">Publication Date</p>
                  <p className="text-sm">{formatDate(book.publicationDate)}</p>
                </div>
              )}
              <div>
                <p className="text-sm font-medium text-muted-foreground">Added</p>
                <p className="text-sm">{formatRelativeTime(book.createdAt)}</p>
              </div>
              <div>
                <p className="text-sm font-medium text-muted-foreground">Updated</p>
                <p className="text-sm">{formatRelativeTime(book.updatedAt)}</p>
              </div>
            </div>

            {book.description && (
              <>
                <Separator />
                <div>
                  <p className="text-sm font-medium text-muted-foreground">Description</p>
                  <p className="mt-1 whitespace-pre-wrap text-sm">{book.description}</p>
                </div>
              </>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Authors, Categories & Tags */}
      {relationshipsQuery.data && (
        <Card>
          <CardHeader>
            <CardTitle>Authors, Categories & Tags</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            {/* Authors */}
            <div>
              <div className="flex items-center gap-2 mb-2">
                <Users className="h-4 w-4 text-muted-foreground" />
                <p className="text-sm font-medium text-muted-foreground">Authors</p>
              </div>
              {relationshipsQuery.data.authors.length > 0 ? (
                <div className="flex flex-wrap gap-2">
                  {relationshipsQuery.data.authors.map((ba) => {
                    const author = (authorsQuery.data?.data ?? []).find(
                      (a) => a.id === ba.authorId,
                    )
                    return (
                      <Badge key={ba.authorId} variant="secondary">
                        {author?.name ?? `Author #${ba.authorId}`}
                      </Badge>
                    )
                  })}
                </div>
              ) : (
                <p className="text-sm text-muted-foreground">No authors linked.</p>
              )}
            </div>

            {/* Categories */}
            <div>
              <div className="flex items-center gap-2 mb-2">
                <FolderTree className="h-4 w-4 text-muted-foreground" />
                <p className="text-sm font-medium text-muted-foreground">Categories</p>
              </div>
              {relationshipsQuery.data.categoryIds.length > 0 ? (
                <div className="flex flex-wrap gap-2">
                  {relationshipsQuery.data.categoryIds.map((catId) => {
                    const category = (categoriesQuery.data?.data ?? []).find(
                      (c) => c.id === catId,
                    )
                    return (
                      <Badge key={catId} variant="secondary">
                        {category?.name ?? `Category #${catId}`}
                      </Badge>
                    )
                  })}
                </div>
              ) : (
                <p className="text-sm text-muted-foreground">No categories linked.</p>
              )}
            </div>

            {/* Tags */}
            <div>
              <div className="flex items-center gap-2 mb-2">
                <Tag className="h-4 w-4 text-muted-foreground" />
                <p className="text-sm font-medium text-muted-foreground">Tags</p>
              </div>
              {relationshipsQuery.data.tagIds.length > 0 ? (
                <div className="flex flex-wrap gap-2">
                  {relationshipsQuery.data.tagIds.map((tagId) => {
                    const tag = (tagsQuery.data?.data ?? []).find(
                      (t) => t.id === tagId,
                    )
                    return (
                      <Badge key={tagId} variant="secondary" className="gap-1">
                        {tag?.color && (
                          <span
                            className="inline-block h-2 w-2 rounded-full"
                            style={{ backgroundColor: tag.color }}
                          />
                        )}
                        {tag?.name ?? `Tag #${tagId}`}
                      </Badge>
                    )
                  })}
                </div>
              ) : (
                <p className="text-sm text-muted-foreground">No tags linked.</p>
              )}
            </div>
          </CardContent>
        </Card>
      )}

      {/* Metadata Enrichment */}
      <EnrichmentPanel bookId={bookId} book={book} />

      {/* Editions & Copies */}
      <Card>
        <CardHeader>
          <CardTitle>Editions & Copies</CardTitle>
        </CardHeader>
        <CardContent>
          <p className="text-sm text-muted-foreground">No editions yet.</p>
        </CardContent>
      </Card>

      {/* Loan History */}
      <Card>
        <CardHeader>
          <CardTitle>Loan History</CardTitle>
        </CardHeader>
        <CardContent>
          <p className="text-sm text-muted-foreground">No loan history.</p>
        </CardContent>
      </Card>

      {/* Delete confirmation dialog */}
      <Dialog open={deleteDialogOpen} onOpenChange={setDeleteDialogOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete Book</DialogTitle>
            <DialogDescription>
              Are you sure you want to delete &ldquo;{book.title}&rdquo;? This action cannot be undone.
            </DialogDescription>
          </DialogHeader>
          {deleteMutation.isError && (
            <p className="text-sm text-destructive">
              Failed to delete book. Please try again.
            </p>
          )}
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setDeleteDialogOpen(false)}
              disabled={deleteMutation.isPending}
            >
              Cancel
            </Button>
            <Button
              variant="destructive"
              onClick={() => deleteMutation.mutate()}
              disabled={deleteMutation.isPending}
            >
              {deleteMutation.isPending ? 'Deleting...' : 'Delete'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

export default BookDetail
