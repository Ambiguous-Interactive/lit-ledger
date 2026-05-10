import { useState, useEffect, useRef } from "react";
import { useParams, useNavigate, Link } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";

import { getBook, createBook, updateBook } from "@/lib/api";
import type { CreateBookRequest } from "@/lib/types";

import { Button, buttonVariants } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Skeleton } from "@/components/ui/skeleton";
import MetadataEditor from "@/components/MetadataEditor";
import DataErrorState from "@/components/DataErrorState";

function BookFormSkeleton() {
  return (
    <div className="space-y-6">
      <div className="flex items-center gap-4">
        <Skeleton className="h-9 w-9" />
        <Skeleton className="h-8 w-48" />
      </div>
      <Card>
        <CardHeader>
          <Skeleton className="h-6 w-32" />
        </CardHeader>
        <CardContent className="space-y-4">
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-24 w-full" />
          <div className="grid grid-cols-2 gap-4">
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
          </div>
          <Skeleton className="h-10 w-full" />
        </CardContent>
      </Card>
    </div>
  );
}

function BookForm() {
  const { id } = useParams<{ id: string }>();
  const isEdit = id !== undefined;
  const bookId = Number(id);
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  const hasInitialized = useRef(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [form, setForm] = useState<CreateBookRequest>({
    title: "",
    subtitle: "",
    description: "",
    pageCount: undefined,
    language: "",
    publicationDate: "",
    coverImagePath: "",
  });

  const bookQuery = useQuery({
    queryKey: ["books", bookId],
    queryFn: () => getBook(bookId),
    enabled: isEdit && !isNaN(bookId),
  });

  // Pre-populate form when editing (only on first load, not on background refetches)
  useEffect(() => {
    if (bookQuery.data?.data && !hasInitialized.current) {
      hasInitialized.current = true;
      const book = bookQuery.data.data;
      setForm({
        title: book.title,
        subtitle: book.subtitle ?? "",
        description: book.description ?? "",
        pageCount: book.pageCount ?? undefined,
        language: book.language ?? "",
        publicationDate: book.publicationDate ?? "",
        coverImagePath: book.coverImagePath ?? "",
      });
    }
  }, [bookQuery.data]);

  const createMutation = useMutation({
    mutationFn: createBook,
    onSuccess: (response) => {
      void queryClient.invalidateQueries({ queryKey: ["books"] });
      void navigate(`/books/${response.data.id}`);
    },
    onError: (err: Error) => {
      setFormError(err.message);
    },
  });

  const updateMutation = useMutation({
    mutationFn: (data: CreateBookRequest) => updateBook(bookId, data),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["books"] });
      void queryClient.invalidateQueries({ queryKey: ["books", bookId] });
      void navigate(`/books/${bookId}`);
    },
    onError: (err: Error) => {
      setFormError(err.message);
    },
  });

  const isPending = createMutation.isPending || updateMutation.isPending;

  const handleSubmit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setFormError(null);

    const title = form.title.trim();
    if (!title) {
      setFormError("Title is required.");
      return;
    }

    if (form.pageCount != null && form.pageCount <= 0) {
      setFormError("Page count must be greater than 0.");
      return;
    }

    const data: CreateBookRequest = { title };

    const subtitle = (form.subtitle ?? "").trim();
    if (subtitle) data.subtitle = subtitle;

    const description = (form.description ?? "").trim();
    if (description) data.description = description;

    if (form.pageCount != null && form.pageCount > 0) {
      data.pageCount = form.pageCount;
    }

    const language = (form.language ?? "").trim();
    if (language) data.language = language;

    const publicationDate = (form.publicationDate ?? "").trim();
    if (publicationDate) data.publicationDate = publicationDate;

    const coverImagePath = (form.coverImagePath ?? "").trim();
    if (coverImagePath) data.coverImagePath = coverImagePath;

    if (isEdit) {
      updateMutation.mutate(data);
    } else {
      createMutation.mutate(data);
    }
  };

  if (isEdit && isNaN(bookId)) {
    return (
      <div className="space-y-4">
        <Link
          to="/library"
          className={buttonVariants({ variant: "ghost", size: "sm" })}
        >
          <ArrowLeft className="h-4 w-4" />
          Back to Library
        </Link>
        <p className="text-sm text-destructive">Invalid book ID.</p>
      </div>
    );
  }

  if (isEdit && bookQuery.isLoading) {
    return <BookFormSkeleton />;
  }

  if (isEdit && bookQuery.isError) {
    return (
      <div className="space-y-4">
        <Link
          to="/library"
          className={buttonVariants({ variant: "ghost", size: "sm" })}
        >
          <ArrowLeft className="h-4 w-4" />
          Back to Library
        </Link>
        <DataErrorState
          message="Couldn't load book for editing."
          onRetry={() => bookQuery.refetch()}
        />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex items-center gap-3">
        <Link
          to={isEdit ? `/books/${bookId}` : "/library"}
          className={buttonVariants({ variant: "ghost", size: "icon" })}
        >
          <ArrowLeft className="h-4 w-4" />
        </Link>
        <h1 className="text-3xl font-bold text-foreground">
          {isEdit ? "Edit Book" : "Add New Book"}
        </h1>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>{isEdit ? "Edit Book Details" : "Book Details"}</CardTitle>
        </CardHeader>
        <CardContent>
          <form onSubmit={handleSubmit} className="flex flex-col gap-4">
            <div className="flex flex-col gap-1.5">
              <label
                htmlFor="book-title"
                className="text-sm font-medium text-foreground"
              >
                Title <span className="text-destructive">*</span>
              </label>
              <Input
                id="book-title"
                placeholder="Book title"
                required
                value={form.title}
                onChange={(e) =>
                  setForm((prev) => ({ ...prev, title: e.target.value }))
                }
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <label
                htmlFor="book-subtitle"
                className="text-sm font-medium text-foreground"
              >
                Subtitle
              </label>
              <Input
                id="book-subtitle"
                placeholder="Subtitle (optional)"
                value={form.subtitle ?? ""}
                onChange={(e) =>
                  setForm((prev) => ({ ...prev, subtitle: e.target.value }))
                }
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <label
                htmlFor="book-description"
                className="text-sm font-medium text-foreground"
              >
                Description
              </label>
              <Textarea
                id="book-description"
                placeholder="Short description..."
                rows={4}
                value={form.description ?? ""}
                onChange={(e) =>
                  setForm((prev) => ({ ...prev, description: e.target.value }))
                }
              />
            </div>

            <div className="grid grid-cols-2 gap-4">
              <div className="flex flex-col gap-1.5">
                <label
                  htmlFor="book-pages"
                  className="text-sm font-medium text-foreground"
                >
                  Page Count
                </label>
                <Input
                  id="book-pages"
                  type="number"
                  min={1}
                  placeholder="e.g. 320"
                  value={form.pageCount ?? ""}
                  onChange={(e) =>
                    setForm((prev) => ({
                      ...prev,
                      pageCount: e.target.value
                        ? Number(e.target.value)
                        : undefined,
                    }))
                  }
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <label
                  htmlFor="book-language"
                  className="text-sm font-medium text-foreground"
                >
                  Language
                </label>
                <Input
                  id="book-language"
                  placeholder="e.g. English"
                  value={form.language ?? ""}
                  onChange={(e) =>
                    setForm((prev) => ({ ...prev, language: e.target.value }))
                  }
                />
              </div>
            </div>

            <div className="flex flex-col gap-1.5">
              <label
                htmlFor="book-pubdate"
                className="text-sm font-medium text-foreground"
              >
                Publication Date
              </label>
              <Input
                id="book-pubdate"
                type="date"
                value={form.publicationDate ?? ""}
                onChange={(e) =>
                  setForm((prev) => ({
                    ...prev,
                    publicationDate: e.target.value,
                  }))
                }
              />
            </div>

            <div className="flex flex-col gap-1.5">
              <label
                htmlFor="book-cover"
                className="text-sm font-medium text-foreground"
              >
                Cover Image Path
              </label>
              <Input
                id="book-cover"
                placeholder="Path to cover image (optional)"
                value={form.coverImagePath ?? ""}
                onChange={(e) =>
                  setForm((prev) => ({
                    ...prev,
                    coverImagePath: e.target.value,
                  }))
                }
              />
            </div>

            {formError && (
              <p className="text-sm text-destructive">{formError}</p>
            )}

            <div className="flex items-center justify-end gap-2 pt-2">
              <Link
                to={isEdit ? `/books/${bookId}` : "/library"}
                className={buttonVariants({ variant: "outline" })}
              >
                Cancel
              </Link>
              <Button type="submit" disabled={isPending}>
                {isPending
                  ? isEdit
                    ? "Saving..."
                    : "Adding..."
                  : isEdit
                    ? "Save Changes"
                    : "Add Book"}
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>

      {isEdit && !isNaN(bookId) && <MetadataEditor bookId={bookId} />}
    </div>
  );
}

export default BookForm;
