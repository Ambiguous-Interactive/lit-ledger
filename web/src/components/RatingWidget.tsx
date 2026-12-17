import { Stars } from "@/components/ui/stars";

interface RatingWidgetProps {
  rating: number; // 0 means no rating
  onRate: (rating: number) => void;
  onClear?: () => void;
  readonly?: boolean;
  size?: "sm" | "md" | "lg";
}

export function RatingWidget({
  rating,
  onRate,
  onClear,
  readonly = false,
  size = "md",
}: RatingWidgetProps) {
  return (
    <div className="flex items-center gap-1">
      <Stars
        value={rating}
        label="Rating"
        readOnly={readonly}
        size={size}
        onValueChange={readonly ? undefined : onRate}
      />
      {!readonly && rating > 0 && onClear && (
        <button
          type="button"
          onClick={onClear}
          className="ml-1 text-xs text-muted-foreground hover:text-foreground"
          aria-label="Clear rating"
        >
          Clear
        </button>
      )}
    </div>
  );
}
