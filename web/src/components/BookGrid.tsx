import type { ComponentPropsWithoutRef } from "react";

import { cn } from "@/lib/utils";

type BookGridProps = ComponentPropsWithoutRef<"div">;

export const BOOK_GRID_CLASSNAME =
  "grid grid-cols-[repeat(auto-fill,minmax(min(100%,16rem),1fr))] gap-4 sm:gap-6";

function BookGrid({ children, className, ...props }: BookGridProps) {
  return (
    <div
      {...props}
      data-density="comfortable"
      data-testid="library-grid"
      className={cn(BOOK_GRID_CLASSNAME, className)}
    >
      {children}
    </div>
  );
}

export default BookGrid;
