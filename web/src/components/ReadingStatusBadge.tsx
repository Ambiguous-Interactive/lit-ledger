interface ReadingStatusBadgeProps {
  status: string | null; // null means no status set
  onStatusChange: (status: string) => void;
  onClear?: () => void;
  compact?: boolean;
}

const STATUS_CONFIG: Record<string, { label: string; color: string; bg: string }> = {
  want_to_read: { label: 'Want to Read', color: 'text-blue-700', bg: 'bg-blue-100' },
  reading: { label: 'Reading', color: 'text-green-700', bg: 'bg-green-100' },
  read: { label: 'Read', color: 'text-purple-700', bg: 'bg-purple-100' },
  abandoned: { label: 'Abandoned', color: 'text-gray-700', bg: 'bg-gray-100' },
};

const ALL_STATUSES = ['want_to_read', 'reading', 'read', 'abandoned'] as const;

export function ReadingStatusBadge({ status, onStatusChange, onClear, compact = false }: ReadingStatusBadgeProps) {
  if (compact && status) {
    const config = STATUS_CONFIG[status] ?? { label: status, color: 'text-gray-700', bg: 'bg-gray-100' };
    return (
      <span className={`inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium ${config.color} ${config.bg}`}>
        {config.label}
      </span>
    );
  }

  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {ALL_STATUSES.map((s) => {
        const config = STATUS_CONFIG[s];
        const isActive = status === s;
        return (
          <button
            key={s}
            type="button"
            onClick={() => onStatusChange(s)}
            className={`rounded-full px-3 py-1 text-xs font-medium transition-colors ${
              isActive
                ? `${config.color} ${config.bg} ring-2 ring-offset-1 ring-current`
                : 'text-muted-foreground bg-muted hover:bg-accent'
            }`}
          >
            {config.label}
          </button>
        );
      })}
      {status && onClear && (
        <button
          type="button"
          onClick={onClear}
          className="text-xs text-muted-foreground hover:text-foreground"
        >
          Clear
        </button>
      )}
    </div>
  );
}
