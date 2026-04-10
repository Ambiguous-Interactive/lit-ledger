import { useState, useEffect, useRef, useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Filter, SortAsc, X } from 'lucide-react'

import { getCategories, getTags } from '@/lib/api'
import type { BookFilters } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'

interface FilterPanelProps {
  filters: BookFilters
  onFiltersChange: (filters: BookFilters) => void
}

const SORT_OPTIONS = [
  { value: '', label: 'Default' },
  { value: 'title', label: 'Title A-Z' },
  { value: '-title', label: 'Title Z-A' },
  { value: '-created', label: 'Newest First' },
  { value: 'created', label: 'Oldest First' },
  { value: '-updated', label: 'Recently Updated' },
] as const

function FilterPanel({ filters, onFiltersChange }: FilterPanelProps) {
  const [languageInputDraft, setLanguageInputDraft] = useState<string | null>(null)
  const debounceTimerRef = useRef<ReturnType<typeof setTimeout>>(undefined)
  const languageInput = languageInputDraft ?? (filters.language ?? '')

  // Keep refs to latest values so debounce callback never captures stale state
  const onFiltersChangeRef = useRef(onFiltersChange)
  const filtersRef = useRef(filters)

  useEffect(() => {
    onFiltersChangeRef.current = onFiltersChange
  }, [onFiltersChange])

  useEffect(() => {
    filtersRef.current = filters
  }, [filters])

  const { data: categoriesData } = useQuery({
    queryKey: ['categories'],
    queryFn: getCategories,
  })

  const { data: tagsData } = useQuery({
    queryKey: ['tags'],
    queryFn: getTags,
  })

  const categories = categoriesData?.data ?? []
  const tags = tagsData?.data ?? []

  const hasActiveFilters =
    filters.category !== undefined ||
    filters.tag !== undefined ||
    (filters.language !== undefined && filters.language !== '') ||
    (filters.sort !== undefined && filters.sort !== '') ||
    (filters.readingStatus !== undefined && filters.readingStatus !== '')

  // Debounced language handler uses refs for current values to avoid stale closures
  const debouncedLanguageChange = useMemo(() => {
    return (value: string) => {
      clearTimeout(debounceTimerRef.current)
      debounceTimerRef.current = setTimeout(() => {
        onFiltersChangeRef.current({
          ...filtersRef.current,
          language: value || undefined,
        })
        setLanguageInputDraft(null)
      }, 300)
    }
  }, []) // no deps needed since we use refs

  const handleLanguageChange = (value: string) => {
    setLanguageInputDraft(value)
    debouncedLanguageChange(value)
  }

  useEffect(() => {
    return () => {
      clearTimeout(debounceTimerRef.current)
    }
  }, [])

  const clearFilters = () => {
    clearTimeout(debounceTimerRef.current)
    setLanguageInputDraft(null)
    onFiltersChange({})
  }

  return (
    <div className="flex flex-wrap items-center gap-3">
      <div className="flex items-center gap-1.5 text-sm text-muted-foreground">
        <Filter className="h-4 w-4" />
        <span>Filters</span>
      </div>

      <Select
        value={filters.category?.toString() ?? ''}
        onChange={(e) =>
          onFiltersChange({
            ...filters,
            category: e.target.value ? Number(e.target.value) : undefined,
          })
        }
        className="w-auto min-w-[150px]"
      >
        <option value="">All Categories</option>
        {categories.map((cat) => (
          <option key={cat.id} value={cat.id}>
            {cat.name}
          </option>
        ))}
      </Select>

      <Select
        value={filters.tag?.toString() ?? ''}
        onChange={(e) =>
          onFiltersChange({
            ...filters,
            tag: e.target.value ? Number(e.target.value) : undefined,
          })
        }
        className="w-auto min-w-[130px]"
      >
        <option value="">All Tags</option>
        {tags.map((tag) => (
          <option key={tag.id} value={tag.id}>
            {tag.color ? '\u25CF ' : ''}
            {tag.name}
          </option>
        ))}
      </Select>

      <Input
        value={languageInput}
        onChange={(e) => handleLanguageChange(e.target.value)}
        placeholder="Filter by language..."
        className="w-auto min-w-[160px] max-w-[200px]"
      />

      <Select
        value={filters.readingStatus ?? ''}
        onChange={(e) =>
          onFiltersChange({
            ...filters,
            readingStatus: e.target.value || undefined,
          })
        }
        className="w-auto min-w-[160px]"
      >
        <option value="">All Statuses</option>
        <option value="want_to_read">Want to Read</option>
        <option value="reading">Currently Reading</option>
        <option value="read">Read</option>
        <option value="abandoned">Abandoned</option>
      </Select>

      <div className="flex items-center gap-1.5 text-sm text-muted-foreground">
        <SortAsc className="h-4 w-4" />
      </div>

      <Select
        value={filters.sort ?? ''}
        onChange={(e) =>
          onFiltersChange({
            ...filters,
            sort: e.target.value || undefined,
          })
        }
        className="w-auto min-w-[160px]"
      >
        {SORT_OPTIONS.map((opt) => (
          <option key={opt.value} value={opt.value}>
            {opt.label}
          </option>
        ))}
      </Select>

      {hasActiveFilters && (
        <Button
          variant="ghost"
          size="sm"
          onClick={clearFilters}
          className="text-muted-foreground hover:text-foreground"
        >
          <X className="mr-1 h-3 w-3" />
          Clear
        </Button>
      )}
    </div>
  )
}

export default FilterPanel
