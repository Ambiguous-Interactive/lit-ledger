/**
 * CandidatePicker renders the ranked top-K candidates from a metadata
 * enrichment as a *prelude* to the per-field grid. See the
 * `metadata-enrichment-ux` skill for the invariant; key rules:
 *
 *   1. Show expanded when (a) any source's top candidate confidence
 *      < 0.85, OR (b) different sources' top candidates disagree by
 *      ISBN-13 OR by normalized-title-author key.
 *   2. Otherwise show collapsed with an "Other matches (N)" expand
 *      affordance.
 *   3. Each row is one unique candidate (deduped across sources).
 *      Default selection = top-1 confidence across all sources.
 *   4. Switching the selected candidate notifies the parent via
 *      onSelect — the parent re-derives the per-field grid.
 *   5. Confidence badge MUST carry an aria-label so screen-reader
 *      users hear "Match confidence: 87%".
 */
import { useMemo, useState } from 'react'
import { Check, ChevronDown, ChevronUp } from 'lucide-react'

import type { Candidate, EnrichmentResult } from '@/lib/types'
import { cn } from '@/lib/utils'
import { sourceDisplayName } from '@/lib/enrichment'
import {
  collectCandidateGroups,
  shouldAutoExpand,
  type CandidateGroup,
} from '@/lib/candidates'

import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import CoverPreview from '@/components/CoverPreview'

/** Pretty-prints a confidence as "87%". */
function formatConfidence(c: number): string {
  return `${Math.round(c * 100)}%`
}

/** Extracts a 4-digit year from a publicationDate string when possible. */
function yearOf(meta: Candidate['metadata']): string {
  const date = meta.publicationDate ?? ''
  const m = /\b(\d{4})\b/.exec(date)
  return m ? m[1] : ''
}

interface CandidatePickerProps {
  result: EnrichmentResult
  /** Currently selected dedup key. */
  selectedKey: string | null
  /** Notify parent when the user picks a different candidate. */
  onSelect: (key: string, candidate: Candidate) => void
}

function CandidatePicker({ result, selectedKey, onSelect }: CandidatePickerProps) {
  const groups = useMemo(() => collectCandidateGroups(result), [result])
  const autoExpanded = useMemo(() => shouldAutoExpand(result), [result])
  const [expanded, setExpanded] = useState(autoExpanded)

  if (groups.length === 0) return null

  // The "primary" card (top of the list) is always shown; the
  // remainder is the "Other matches" set behind the expand toggle.
  const [primary, ...others] = groups
  const showOthers = expanded && others.length > 0

  return (
    <section
      className="space-y-3 rounded border border-border bg-muted/20 p-3"
      aria-label="Candidate picker"
      data-testid="candidate-picker"
      data-expanded={expanded ? 'true' : 'false'}
    >
      <div className="flex items-center justify-between">
        <p className="text-sm font-medium text-foreground">
          Candidate match
        </p>
        {others.length > 0 && (
          <Button
            variant="ghost"
            size="sm"
            onClick={() => setExpanded((v) => !v)}
            data-testid="candidate-picker-toggle"
            aria-expanded={expanded}
            className="h-7 gap-1 px-2 text-xs"
          >
            {expanded ? (
              <ChevronUp className="h-3.5 w-3.5" />
            ) : (
              <ChevronDown className="h-3.5 w-3.5" />
            )}
            Other matches ({others.length})
          </Button>
        )}
      </div>

      <CandidateRow
        group={primary}
        selected={selectedKey === primary.dedupKey}
        onSelect={onSelect}
      />

      {showOthers && (
        <div className="space-y-2 pl-2 border-l-2 border-border" data-testid="candidate-picker-others">
          {others.map((g) => (
            <CandidateRow
              key={g.dedupKey}
              group={g}
              selected={selectedKey === g.dedupKey}
              onSelect={onSelect}
            />
          ))}
        </div>
      )}
    </section>
  )
}

interface CandidateRowProps {
  group: CandidateGroup
  selected: boolean
  onSelect: (key: string, candidate: Candidate) => void
}

function CandidateRow({ group, selected, onSelect }: CandidateRowProps) {
  const { candidate, sources } = group
  const meta = candidate.metadata
  const title = meta.title ?? '(untitled)'
  const author = meta.authors?.[0] ?? ''
  const year = yearOf(meta)
  const confidencePct = formatConfidence(candidate.confidence)
  return (
    <button
      type="button"
      onClick={() => onSelect(group.dedupKey, candidate)}
      data-testid={`candidate-row-${group.dedupKey}`}
      data-selected={selected ? 'true' : 'false'}
      aria-pressed={selected}
      className={cn(
        'flex w-full items-start gap-3 rounded border p-2 text-left transition-colors',
        selected
          ? 'border-primary bg-primary/5'
          : 'border-border bg-background hover:bg-muted/40',
      )}
    >
      {meta.coverUrl && (
        <CoverPreview url={meta.coverUrl} alt={title} size="sm" />
      )}
      <div className="flex-1 min-w-0 space-y-1">
        <div className="flex items-center gap-2">
          <span className="text-sm font-medium text-foreground truncate">
            {title}
          </span>
          {selected && (
            <Check className="h-3.5 w-3.5 text-primary shrink-0" aria-label="Selected" />
          )}
        </div>
        {author && (
          <p className="text-xs text-muted-foreground truncate">
            {author}
            {year && <span className="ml-2 text-muted-foreground/70">({year})</span>}
          </p>
        )}
        <div className="flex flex-wrap items-center gap-1.5">
          <Badge
            variant="secondary"
            className="text-[10px]"
            aria-label={`Match confidence: ${confidencePct}`}
            data-testid={`candidate-confidence-${group.dedupKey}`}
          >
            {confidencePct}
          </Badge>
          {sources.map((s) => (
            <Badge key={s} variant="outline" className="text-[10px]">
              {sourceDisplayName(s)}
            </Badge>
          ))}
        </div>
      </div>
    </button>
  )
}

export default CandidatePicker
