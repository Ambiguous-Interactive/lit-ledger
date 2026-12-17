import { useState, useEffect, useRef } from "react";
import { useParams, useNavigate, Link } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft } from "lucide-react";

import {
  getBook,
  createBook,
  updateBook,
  getCalibreLibraries,
} from "@/lib/api";
import { routeCoverValue } from "@/lib/cover-routing";
import type { CreateBookRequest } from "@/lib/types";

import { Button, buttonVariants } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Banner } from "@/components/ui/banner";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Skeleton } from "@/components/ui/skeleton";
import MetadataEditor from "@/components/MetadataEditor";
import DataErrorState from "@/components/DataErrorState";
import { PageShell } from "@/components/page-shell";
import { FormField } from "@/components/ui/form-field";
import { PathInputWithBrowser } from "@/components/filesystem";
import { useFSStat } from "@/lib/fs-api";

const COVER_IMAGE_EXTENSIONS = ["jpg", "jpeg", "png", "webp", "gif"];
const KNOWN_URL_SCHEME_PATTERN = /^(?:https?|file|ftp|data|blob|mailto|s3):/i;
const GENERIC_URL_SHAPE_PATTERN = /^[A-Za-z][A-Za-z0-9+.-]*:(?:\/\/|[^/\\]*$)/;

function normalizeFilesystemPath(value: string): string {
  const normalized = value.trim().replace(/\\/g, "/");
  if (normalized === "/") return normalized;
  return normalized.replace(/\/+$/, "");
}

function isAbsoluteFilesystemPath(value: string): boolean {
  return /^(?:[\\/]|[A-Za-z]:[\\/])/.test(value.trim());
}

function isUrlLikePathValue(value: string): boolean {
  const trimmed = value.trim();
  return (
    routeCoverValue(trimmed).coverImageUrl != null ||
    KNOWN_URL_SCHEME_PATTERN.test(trimmed) ||
    GENERIC_URL_SHAPE_PATTERN.test(trimmed)
  );
}

function coverPathRelativeToActiveRoot(
  value: string,
  activeRoot: string | undefined,
  canonicalActiveRoot: string | undefined,
): string {
  const raw = value.trim();
  if (!raw) return "";

  const selected = normalizeFilesystemPath(raw);
  const roots = [activeRoot, canonicalActiveRoot]
    .map((root) => (root ? normalizeFilesystemPath(root) : ""))
    .filter((root, index, all) => root && all.indexOf(root) === index);

  for (const root of roots) {
    if (root === "/" && selected.startsWith("/")) {
      return selected.slice(1);
    }

    const rootPrefix = `${root}/`;
    if (selected.startsWith(rootPrefix)) {
      return selected.slice(rootPrefix.length);
    }
  }

  return raw;
}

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
          <div
            className="grid gap-4 sm:grid-cols-2"
            data-testid="book-form-skeleton-metadata-grid"
          >
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
          </div>
          <Skeleton className="h-10 w-full" />
          <div className="flex gap-2">
            <Skeleton className="h-10 flex-1" />
            <Skeleton className="h-10 w-28" />
          </div>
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
  const initialCoverImagePath = useRef("");
  const [formError, setFormError] = useState<string | null>(null);
  const [coverPathError, setCoverPathError] = useState<string | null>(null);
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
  const calibreLibrariesQuery = useQuery({
    queryKey: ["calibre-libraries"],
    queryFn: getCalibreLibraries,
  });
  const activeCalibreRoot = calibreLibrariesQuery.data?.data
    .find((library) => library.isActive && library.libraryPath.trim() !== "")
    ?.libraryPath.trim();
  const activeCalibreRootStatQuery = useFSStat(activeCalibreRoot ?? "", {
    enabled: Boolean(activeCalibreRoot),
  });
  const canonicalActiveCalibreRoot = activeCalibreRootStatQuery.data?.path;

  // Pre-populate form when editing (only on first load, not on background refetches)
  useEffect(() => {
    if (bookQuery.data?.data && !hasInitialized.current) {
      hasInitialized.current = true;
      const book = bookQuery.data.data;
      initialCoverImagePath.current = book.coverImagePath ?? "";
      setForm({
        title: book.title,
        subtitle: book.subtitle ?? "",
        description: book.description ?? "",
        pageCount: book.pageCount ?? undefined,
        language: book.language ?? "",
        publicationDate: book.publicationDate ?? "",
        coverImagePath: initialCoverImagePath.current,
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
    setCoverPathError(null);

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

    const coverImagePath = coverPathRelativeToActiveRoot(
      form.coverImagePath ?? "",
      activeCalibreRoot,
      canonicalActiveCalibreRoot,
    );
    const originalCoverPath = coverPathRelativeToActiveRoot(
      initialCoverImagePath.current,
      activeCalibreRoot,
      canonicalActiveCalibreRoot,
    );
    if (coverImagePath && (!isEdit || coverImagePath !== originalCoverPath)) {
      if (isUrlLikePathValue(coverImagePath)) {
        setCoverPathError(
          "Cover image path must be a Calibre-relative path, not a URL.",
        );
        return;
      }
      if (isAbsoluteFilesystemPath(coverImagePath)) {
        setCoverPathError(
          "Cover image path must be relative to the active Calibre library root.",
        );
        return;
      }
      data.coverImagePath = coverImagePath;
    }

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

  const pageTitle = isEdit ? "Edit Book" : "Add New Book";
  const backTo = isEdit ? `/books/${bookId}` : "/library";
  const backLabel = isEdit ? "Back to book" : "Back to Library";
  const pageDescription = isEdit ? bookQuery.data?.data?.title : undefined;

  return (
    <PageShell
      kind="book-form"
      data-testid="book-form-root"
      eyebrow="Book form"
      title={pageTitle}
      description={pageDescription}
      actions={
        <Button variant="ghost" size="icon" asChild>
          <Link to={backTo} aria-label={backLabel}>
            <ArrowLeft className="h-4 w-4" />
            <span className="sr-only">{backLabel}</span>
          </Link>
        </Button>
      }
    >
      <Card>
        <CardHeader>
          <CardTitle>{isEdit ? "Edit Book Details" : "Book Details"}</CardTitle>
        </CardHeader>
        <CardContent>
          <form onSubmit={handleSubmit} className="flex flex-col gap-4">
            <FormField id="book-title" label="Title" required>
              <Input
                placeholder="Book title"
                value={form.title}
                onChange={(e) =>
                  setForm((prev) => ({ ...prev, title: e.target.value }))
                }
              />
            </FormField>

            <FormField id="book-subtitle" label="Subtitle">
              <Input
                placeholder="Subtitle (optional)"
                value={form.subtitle ?? ""}
                onChange={(e) =>
                  setForm((prev) => ({ ...prev, subtitle: e.target.value }))
                }
              />
            </FormField>

            <FormField id="book-description" label="Description">
              <Textarea
                placeholder="Short description..."
                rows={4}
                value={form.description ?? ""}
                onChange={(e) =>
                  setForm((prev) => ({ ...prev, description: e.target.value }))
                }
              />
            </FormField>

            <div
              className="grid gap-4 sm:grid-cols-2"
              data-testid="book-form-metadata-grid"
            >
              <FormField id="book-pages" label="Page Count">
                <Input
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
              </FormField>
              <FormField id="book-language" label="Language">
                <Input
                  placeholder="e.g. English"
                  value={form.language ?? ""}
                  onChange={(e) =>
                    setForm((prev) => ({ ...prev, language: e.target.value }))
                  }
                />
              </FormField>
            </div>

            <FormField id="book-pubdate" label="Publication Date">
              <Input
                type="date"
                value={form.publicationDate ?? ""}
                onChange={(e) =>
                  setForm((prev) => ({
                    ...prev,
                    publicationDate: e.target.value,
                  }))
                }
              />
            </FormField>

            <FormField
              id="book-cover"
              label="Cover Image Path"
              error={coverPathError}
            >
              <PathInputWithBrowser
                value={form.coverImagePath ?? ""}
                invalid={coverPathError !== null}
                onChange={(path) => {
                  setCoverPathError(null);
                  setForm((prev) => ({
                    ...prev,
                    coverImagePath: path,
                  }));
                }}
                onBrowseSelect={(path) => {
                  setCoverPathError(null);
                  setForm((prev) => ({
                    ...prev,
                    coverImagePath: coverPathRelativeToActiveRoot(
                      path,
                      activeCalibreRoot,
                      canonicalActiveCalibreRoot,
                    ),
                  }));
                }}
                browseInitialPath={canonicalActiveCalibreRoot ?? ""}
                browseDisabled={
                  calibreLibrariesQuery.isLoading ||
                  activeCalibreRootStatQuery.isLoading
                }
                mode="file"
                fileExtensions={COVER_IMAGE_EXTENSIONS}
                purposeHint="any"
                browseTitle="Select cover image"
                browseButtonLabel="Browse"
                placeholder="Cover image path (optional)"
              />
            </FormField>

            {formError && <Banner tone="error" title={formError} />}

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
    </PageShell>
  );
}

export default BookForm;
