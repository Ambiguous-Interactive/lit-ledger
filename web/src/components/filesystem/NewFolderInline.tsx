import { useEffect, useRef, useState } from "react";
import { Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useFSMkdir } from "@/lib/fs-api";

import { validateFolderName } from "./utils";

interface NewFolderInlineProps {
  parent: string;
  onCreated: (name: string) => void;
  onCancel: () => void;
}

export function NewFolderInline({
  parent,
  onCreated,
  onCancel,
}: NewFolderInlineProps) {
  const [name, setName] = useState("");
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const mutation = useFSMkdir();

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  const submit = () => {
    const validation = validateFolderName(name);
    if (validation) {
      setError(validation);
      return;
    }
    setError(null);
    mutation.mutate(
      { path: parent, name: name.trim() },
      {
        onSuccess: () => {
          onCreated(name.trim());
          setName("");
        },
        onError: (err: Error) => {
          setError(err.message || "Failed to create folder");
        },
      },
    );
  };

  return (
    <div
      data-testid="fs-new-folder-form"
      className="flex flex-col gap-1 rounded-md border border-border bg-muted/30 p-2"
    >
      <div className="flex items-center gap-2">
        <Input
          ref={inputRef}
          value={name}
          onChange={(e) => {
            setName(e.target.value);
            if (error) setError(null);
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              submit();
            } else if (e.key === "Escape") {
              e.preventDefault();
              onCancel();
            }
          }}
          aria-label="New folder name"
          aria-invalid={error ? "true" : undefined}
          aria-describedby={error ? "fs-new-folder-error" : undefined}
          placeholder="Folder name"
          className="h-8 text-sm"
          disabled={mutation.isPending}
        />
        <Button
          type="button"
          size="sm"
          onClick={submit}
          disabled={mutation.isPending || !name.trim()}
        >
          {mutation.isPending ? (
            <Loader2 className="h-3.5 w-3.5 animate-spin" />
          ) : (
            "Create"
          )}
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={onCancel}
          disabled={mutation.isPending}
        >
          Cancel
        </Button>
      </div>
      {error && (
        <p
          id="fs-new-folder-error"
          role="alert"
          className="px-1 text-xs text-destructive"
        >
          {error}
        </p>
      )}
    </div>
  );
}
