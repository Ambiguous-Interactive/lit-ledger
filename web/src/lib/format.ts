export function formatDate(isoDate: string): string {
  // Format as "Apr 6, 2026"
  return new Date(isoDate).toLocaleDateString('en-US', {
    month: 'short',
    day: 'numeric',
    year: 'numeric',
  })
}

export function formatRelativeTime(isoDate: string): string {
  const now = Date.now()
  const date = new Date(isoDate).getTime()
  const diffMs = now - date
  const diffSeconds = Math.floor(diffMs / 1000)
  const diffMinutes = Math.floor(diffSeconds / 60)
  const diffHours = Math.floor(diffMinutes / 60)
  const diffDays = Math.floor(diffHours / 24)

  if (diffSeconds < 60) return 'Just now'
  if (diffMinutes < 60) return `${diffMinutes}m ago`
  if (diffHours < 24) return `${diffHours}h ago`
  if (diffDays < 30) return `${diffDays}d ago`
  return formatDate(isoDate)
}

export function isLoanActive(loan: { actualReturnDate?: string | null }): boolean {
  return loan.actualReturnDate === null || loan.actualReturnDate === undefined
}

export function loanTypeBadgeVariant(type: string): 'default' | 'secondary' | 'outline' {
  switch (type) {
    case 'borrow': return 'secondary'
    case 'give': return 'outline'
    default: return 'default'
  }
}

/** Deterministic background color for a book's cover placeholder. */
export function coverColor(id: number): string {
  const palette = [
    'bg-amber-700/80',
    'bg-emerald-800/70',
    'bg-sky-800/70',
    'bg-rose-800/60',
    'bg-violet-800/60',
    'bg-orange-700/70',
  ]
  return palette[id % palette.length]
}
