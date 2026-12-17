import { useState } from 'react';

interface ReviewEditorProps {
  initialText?: string;
  initialSpoilers?: boolean;
  onSave: (reviewText: string, containsSpoilers: boolean) => void | Promise<void>;
  onCancel?: () => void;
  onDelete?: () => void;
}

export function ReviewEditor({ initialText = '', initialSpoilers = false, onSave, onCancel, onDelete }: ReviewEditorProps) {
  const [text, setText] = useState(initialText);
  const [spoilers, setSpoilers] = useState(initialSpoilers);
  const [saving, setSaving] = useState(false);

  const handleSave = async () => {
    if (!text.trim()) return;
    setSaving(true);
    try {
      await onSave(text.trim(), spoilers);
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-3">
      <textarea
        value={text}
        onChange={(e) => setText(e.target.value)}
        placeholder="Write your review..."
        rows={4}
        className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm ring-offset-background placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      />
      <div className="flex items-center justify-between">
        <label className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            checked={spoilers}
            onChange={(e) => setSpoilers(e.target.checked)}
            className="rounded border-input"
          />
          Contains spoilers
        </label>
        <div className="flex gap-2">
          {onDelete && (
            <button
              type="button"
              onClick={onDelete}
              className="rounded-md px-3 py-1.5 text-sm text-destructive hover:bg-destructive/10"
            >
              Delete
            </button>
          )}
          {onCancel && (
            <button
              type="button"
              onClick={onCancel}
              className="rounded-md border border-input px-3 py-1.5 text-sm hover:bg-accent"
            >
              Cancel
            </button>
          )}
          <button
            type="button"
            onClick={handleSave}
            disabled={!text.trim() || saving}
            className="rounded-md bg-primary px-3 py-1.5 text-sm text-primary-foreground hover:bg-primary/90 disabled:opacity-50"
          >
            {saving ? 'Saving...' : initialText ? 'Update Review' : 'Save Review'}
          </button>
        </div>
      </div>
    </div>
  );
}
