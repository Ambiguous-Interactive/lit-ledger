import { Search, X } from 'lucide-react'
import { Button } from '@/components/ui/button'

function NoSearchResults({
  query,
  onClear,
}: {
  query: string
  onClear: () => void
}) {
  return (
    <div className="flex flex-col items-center justify-center gap-4 rounded-lg border border-dashed border-border py-20 text-center">
      <div className="flex h-16 w-16 items-center justify-center rounded-full bg-muted">
        <Search className="h-8 w-8 text-muted-foreground" />
      </div>
      <h2 className="text-xl font-semibold text-foreground">
        No books found for &lsquo;{query}&rsquo;
      </h2>
      <Button variant="outline" onClick={onClear}>
        <X className="mr-1 h-4 w-4" /> Clear search
      </Button>
    </div>
  )
}

export default NoSearchResults
