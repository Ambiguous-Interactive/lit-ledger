import { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Plus, X, Users, Tag, FolderTree } from "lucide-react";

import {
  getBookRelationships,
  setBookRelationships,
  getAuthors,
  getCategories,
  getTags,
  createAuthor,
} from "@/lib/api";
import type {
  BookRelationships,
  SetBookRelationshipsRequest,
} from "@/lib/types";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import DataErrorState from "@/components/DataErrorState";

interface MetadataEditorProps {
  bookId: number;
}

function MetadataEditor({ bookId }: MetadataEditorProps) {
  const queryClient = useQueryClient();
  const [newAuthorName, setNewAuthorName] = useState("");
  const [saveError, setSaveError] = useState<string | null>(null);

  const RELS_KEY = ["books", bookId, "relationships"] as const;

  const relationshipsQuery = useQuery({
    queryKey: RELS_KEY,
    queryFn: () => getBookRelationships(bookId),
  });

  const authorsQuery = useQuery({
    queryKey: ["authors"],
    queryFn: () => getAuthors({ limit: 1000 }),
  });

  const categoriesQuery = useQuery({
    queryKey: ["categories"],
    queryFn: () => getCategories(),
  });

  const tagsQuery = useQuery({
    queryKey: ["tags"],
    queryFn: () => getTags(),
  });

  const saveMutation = useMutation({
    mutationFn: (data: SetBookRelationshipsRequest) =>
      setBookRelationships(bookId, data),
    onMutate: async (data) => {
      setSaveError(null);
      await queryClient.cancelQueries({ queryKey: [...RELS_KEY] });
      const previous = queryClient.getQueryData<BookRelationships>([
        ...RELS_KEY,
      ]);
      queryClient.setQueryData<BookRelationships>([...RELS_KEY], {
        authors: data.authorIds.map((authorId) => ({
          bookId,
          authorId,
          role: "author",
        })),
        categoryIds: data.categoryIds,
        tagIds: data.tagIds,
      });
      return { previous };
    },
    onError: (err: Error, _data, context) => {
      if (context?.previous) {
        queryClient.setQueryData([...RELS_KEY], context.previous);
      }
      setSaveError(err.message);
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: [...RELS_KEY] });
    },
  });

  const createAuthorMutation = useMutation({
    mutationFn: (name: string) => createAuthor({ name }),
    onSuccess: (response) => {
      void queryClient.invalidateQueries({ queryKey: ["authors"] });
      setNewAuthorName("");
      const current = queryClient.getQueryData<BookRelationships>([
        ...RELS_KEY,
      ]);
      if (current) {
        saveRelationships((cur) => ({
          authorIds: [...cur.authors.map((a) => a.authorId), response.data.id],
          categoryIds: [...cur.categoryIds],
          tagIds: [...cur.tagIds],
        }));
      }
    },
    onError: (err: Error) => {
      setSaveError(err.message);
    },
  });

  const rels = relationshipsQuery.data;
  const allAuthors = authorsQuery.data?.data ?? [];
  const allCategories = categoriesQuery.data?.data ?? [];
  const allTags = tagsQuery.data?.data ?? [];

  const linkedAuthorIds = new Set(rels?.authors.map((a) => a.authorId) ?? []);
  const linkedCategoryIds = new Set(rels?.categoryIds ?? []);
  const linkedTagIds = new Set(rels?.tagIds ?? []);

  const availableAuthors = allAuthors.filter((a) => !linkedAuthorIds.has(a.id));
  const availableCategories = allCategories.filter(
    (c) => !linkedCategoryIds.has(c.id),
  );
  const availableTags = allTags.filter((t) => !linkedTagIds.has(t.id));

  function saveRelationships(
    updater: (current: BookRelationships) => SetBookRelationshipsRequest,
  ) {
    const current = queryClient.getQueryData<BookRelationships>([
      ...RELS_KEY,
    ]) ?? {
      authors: [],
      categoryIds: [],
      tagIds: [],
    };
    const data = updater(current);
    saveMutation.mutate(data);
  }

  function addAuthor(authorId: number) {
    saveRelationships((current) => ({
      authorIds: [...current.authors.map((a) => a.authorId), authorId],
      categoryIds: [...current.categoryIds],
      tagIds: [...current.tagIds],
    }));
  }

  function removeAuthor(authorId: number) {
    saveRelationships((current) => ({
      authorIds: current.authors
        .map((a) => a.authorId)
        .filter((id) => id !== authorId),
      categoryIds: [...current.categoryIds],
      tagIds: [...current.tagIds],
    }));
  }

  function addCategory(categoryId: number) {
    saveRelationships((current) => ({
      authorIds: [...current.authors.map((a) => a.authorId)],
      categoryIds: [...current.categoryIds, categoryId],
      tagIds: [...current.tagIds],
    }));
  }

  function removeCategory(categoryId: number) {
    saveRelationships((current) => ({
      authorIds: [...current.authors.map((a) => a.authorId)],
      categoryIds: current.categoryIds.filter((id) => id !== categoryId),
      tagIds: [...current.tagIds],
    }));
  }

  function addTag(tagId: number) {
    saveRelationships((current) => ({
      authorIds: [...current.authors.map((a) => a.authorId)],
      categoryIds: [...current.categoryIds],
      tagIds: [...current.tagIds, tagId],
    }));
  }

  function removeTag(tagId: number) {
    saveRelationships((current) => ({
      authorIds: [...current.authors.map((a) => a.authorId)],
      categoryIds: [...current.categoryIds],
      tagIds: current.tagIds.filter((id) => id !== tagId),
    }));
  }

  function handleQuickAddAuthor() {
    const name = newAuthorName.trim();
    if (!name) return;
    createAuthorMutation.mutate(name);
  }

  if (relationshipsQuery.isLoading) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>Metadata</CardTitle>
        </CardHeader>
        <CardContent>
          <p className="text-sm text-muted-foreground">
            Loading relationships...
          </p>
        </CardContent>
      </Card>
    );
  }

  if (relationshipsQuery.isError) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>Metadata</CardTitle>
        </CardHeader>
        <CardContent>
          <DataErrorState
            message="Couldn't load relationships."
            onRetry={() => relationshipsQuery.refetch()}
          />
        </CardContent>
      </Card>
    );
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Metadata</CardTitle>
      </CardHeader>
      <CardContent className="space-y-6">
        {saveError && <p className="text-sm text-destructive">{saveError}</p>}

        {/* Authors Section */}
        <div className="space-y-3">
          <div className="flex items-center gap-2">
            <Users className="h-4 w-4 text-muted-foreground" />
            <h3 className="text-sm font-medium text-foreground">Authors</h3>
          </div>

          <div className="flex flex-wrap gap-2">
            {rels?.authors.map((ba) => {
              const author = allAuthors.find((a) => a.id === ba.authorId);
              return (
                <Badge key={ba.authorId} variant="secondary" className="gap-1">
                  {author?.name ?? `Author #${ba.authorId}`}
                  <button
                    type="button"
                    onClick={() => removeAuthor(ba.authorId)}
                    disabled={saveMutation.isPending}
                    className="ml-1 rounded-full hover:bg-foreground/10"
                    aria-label={`Remove ${author?.name ?? "author"}`}
                  >
                    <X className="h-3 w-3" />
                  </button>
                </Badge>
              );
            })}
            {(!rels?.authors || rels.authors.length === 0) && (
              <p className="text-sm text-muted-foreground">
                No authors linked.
              </p>
            )}
          </div>

          <div className="flex items-center gap-2">
            <Select
              value=""
              onChange={(e) => {
                const val = Number(e.target.value);
                if (val > 0) addAuthor(val);
              }}
              disabled={saveMutation.isPending}
              className="flex-1"
            >
              <option value="">Add an author...</option>
              {availableAuthors.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                </option>
              ))}
            </Select>
          </div>

          <div className="flex items-center gap-2">
            <Input
              placeholder="Quick add new author..."
              value={newAuthorName}
              onChange={(e) => setNewAuthorName(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  handleQuickAddAuthor();
                }
              }}
              className="flex-1"
            />
            <Button
              type="button"
              variant="outline"
              size="icon"
              onClick={handleQuickAddAuthor}
              disabled={!newAuthorName.trim() || createAuthorMutation.isPending}
              aria-label="Add new author"
            >
              <Plus className="h-4 w-4" />
            </Button>
          </div>
        </div>

        {/* Categories Section */}
        <div className="space-y-3">
          <div className="flex items-center gap-2">
            <FolderTree className="h-4 w-4 text-muted-foreground" />
            <h3 className="text-sm font-medium text-foreground">Categories</h3>
          </div>

          <div className="flex flex-wrap gap-2">
            {rels?.categoryIds.map((catId) => {
              const category = allCategories.find((c) => c.id === catId);
              return (
                <Badge key={catId} variant="secondary" className="gap-1">
                  {category?.name ?? `Category #${catId}`}
                  <button
                    type="button"
                    onClick={() => removeCategory(catId)}
                    disabled={saveMutation.isPending}
                    className="ml-1 rounded-full hover:bg-foreground/10"
                    aria-label={`Remove ${category?.name ?? "category"}`}
                  >
                    <X className="h-3 w-3" />
                  </button>
                </Badge>
              );
            })}
            {(!rels?.categoryIds || rels.categoryIds.length === 0) && (
              <p className="text-sm text-muted-foreground">
                No categories linked.
              </p>
            )}
          </div>

          <div className="flex items-center gap-2">
            <Select
              value=""
              onChange={(e) => {
                const val = Number(e.target.value);
                if (val > 0) addCategory(val);
              }}
              disabled={saveMutation.isPending}
              className="flex-1"
            >
              <option value="">Add a category...</option>
              {availableCategories.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </Select>
          </div>
        </div>

        {/* Tags Section */}
        <div className="space-y-3">
          <div className="flex items-center gap-2">
            <Tag className="h-4 w-4 text-muted-foreground" />
            <h3 className="text-sm font-medium text-foreground">Tags</h3>
          </div>

          <div className="flex flex-wrap gap-2">
            {rels?.tagIds.map((tagId) => {
              const tag = allTags.find((t) => t.id === tagId);
              return (
                <Badge key={tagId} variant="secondary" className="gap-1">
                  {tag?.color && (
                    <span
                      className="inline-block h-2 w-2 rounded-full"
                      style={{ backgroundColor: tag.color }}
                    />
                  )}
                  {tag?.name ?? `Tag #${tagId}`}
                  <button
                    type="button"
                    onClick={() => removeTag(tagId)}
                    disabled={saveMutation.isPending}
                    className="ml-1 rounded-full hover:bg-foreground/10"
                    aria-label={`Remove ${tag?.name ?? "tag"}`}
                  >
                    <X className="h-3 w-3" />
                  </button>
                </Badge>
              );
            })}
            {(!rels?.tagIds || rels.tagIds.length === 0) && (
              <p className="text-sm text-muted-foreground">No tags linked.</p>
            )}
          </div>

          <div className="flex items-center gap-2">
            <Select
              value=""
              onChange={(e) => {
                const val = Number(e.target.value);
                if (val > 0) addTag(val);
              }}
              disabled={saveMutation.isPending}
              className="flex-1"
            >
              <option value="">Add a tag...</option>
              {availableTags.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.color ? `● ${t.name}` : t.name}
                </option>
              ))}
            </Select>
          </div>
        </div>
      </CardContent>
    </Card>
  );
}

export default MetadataEditor;
