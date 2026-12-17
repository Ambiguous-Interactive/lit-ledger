import { useId, useState } from "react";
import type { UploadEditionReview } from "@lit-ledger/domain";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";
import { useSources } from "@/lib/sources";
import type { Edition } from "@/lib/types";

export interface EPUBReviewBook {
  id: number;
  title: string;
  authors: string[];
  authorsIncomplete: boolean;
  editions: Edition[];
}

const distinctEdition = "distinct";

export function EPUBEditionReview({
  book,
  saved,
  pending,
  onSave,
  onPublish,
}: {
  book: EPUBReviewBook;
  saved?: UploadEditionReview;
  pending: boolean;
  onSave: (choice: UploadEditionReview) => void;
  onPublish: (choice: UploadEditionReview) => void;
}) {
  const inputId = useId();
  const { byId: sources } = useSources();
  const [draft, setDraft] = useState<string>();
  const savedHere = saved?.bookId === book.id ? saved : undefined;
  const savedEdition = savedHere?.editionId;
  const savedValue = savedHere?.newEdition
    ? distinctEdition
    : String(savedEdition ?? "");
  const value = draft ?? savedValue;
  const edition = book.editions.find((item) => String(item.id) === value);
  const choice: UploadEditionReview | undefined =
    value === distinctEdition
      ? { bookId: book.id, newEdition: true }
      : edition && { bookId: book.id, editionId: edition.id };
  const canSave = !!choice && value !== savedValue && !pending;

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        if (choice && canSave) onSave(choice);
      }}
    >
      <fieldset disabled={pending} className="space-y-3 rounded-md border p-3">
        <legend className="px-1 text-sm font-semibold">Review edition</legend>
        <div className="text-sm">
          <p className="text-muted-foreground">Catalog book</p>
          <p className="break-words font-medium">{book.title}</p>
          {book.authors.length > 0 && (
            <p className="break-words">{book.authors.join(", ")}</p>
          )}
          {book.authorsIncomplete && (
            <p className="text-muted-foreground">
              Catalog author information is incomplete.
            </p>
          )}
        </div>
        {saved && !savedHere && (
          <p className="text-sm">
            An edition choice is saved for another book. Saving here replaces
            that choice.
          </p>
        )}
        {savedEdition !== undefined &&
          !book.editions.some((item) => item.id === savedEdition) && (
            <p className="text-sm">
              The saved edition is no longer available. Choose an edition again.
            </p>
          )}
        <div className="space-y-1">
          <label htmlFor={inputId} className="text-sm font-medium">
            EPUB edition
          </label>
          <Select
            id={inputId}
            value={choice ? value : ""}
            onChange={(event) => setDraft(event.currentTarget.value)}
          >
            <option value="">Choose an edition</option>
            {book.editions.map((item) => (
              <option value={item.id} key={item.id}>
                {sources.get(item.sourceId)?.displayName ||
                  item.sourceId ||
                  "Local"}{" "}
                EPUB edition #{item.id}
                {item.externalId ? ` · Source ID ${item.externalId}` : ""}
              </option>
            ))}
            <option value={distinctEdition}>
              Create a distinct EPUB edition
            </option>
          </Select>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button type="submit" disabled={!canSave}>
            Save edition choice
          </Button>
          {choice && savedHere && value === savedValue && (
            <Button type="button" onClick={() => onPublish(savedHere)}>
              Publish EPUB
            </Button>
          )}
        </div>
      </fieldset>
    </form>
  );
}
