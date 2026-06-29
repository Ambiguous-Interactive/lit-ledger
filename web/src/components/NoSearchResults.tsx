import { Search, X } from "lucide-react";

import EmptyState from "@/components/EmptyState";

function NoSearchResults({
  query,
  onClear,
}: {
  query: string;
  onClear: () => void;
}) {
  return (
    <EmptyState
      icon={Search}
      title={`No books found for \u2018${query}\u2019`}
      action={{
        label: "Clear search",
        icon: X,
        onClick: onClear,
        variant: "outline",
      }}
    />
  );
}

export default NoSearchResults;
