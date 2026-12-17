import type { MutableRefObject, Ref } from 'react'
import { type ClassValue, clsx } from 'clsx'
import { extendTailwindMerge } from 'tailwind-merge'

// Tailwind 4 font sizes respect an explicit leading-* utility unless the size
// has its own line-height modifier, such as text-lg/7.
const mergeTailwindClasses = extendTailwindMerge({
  override: { conflictingClassGroups: { 'font-size': [] } },
})

export function cn(...inputs: ClassValue[]) {
  return mergeTailwindClasses(clsx(inputs))
}

/**
 * mergeRefs composes several React refs (callback or object form) into a single
 * callback ref, so a component can keep its own internal ref while also
 * honoring a forwarded ref. Wrap the result in `useMemo`/`useCallback` keyed on
 * the forwarded ref to avoid detaching/reattaching on every render.
 */
export function mergeRefs<T>(
  ...refs: Array<Ref<T> | undefined>
): (node: T | null) => void {
  return (node: T | null) => {
    for (const ref of refs) {
      if (!ref) continue
      if (typeof ref === 'function') {
        ref(node)
      } else {
        ;(ref as MutableRefObject<T | null>).current = node
      }
    }
  }
}

/**
 * normalizeLibraryPath returns a canonical form of a filesystem path for
 * equality comparisons: whitespace is trimmed and any trailing slash (or
 * backslash, for Windows operator tolerance) is removed, except when the
 * trimmed value is itself just a root separator.
 *
 * This is intentionally narrow — it is NOT a full path canonicalizer
 * (no case folding, no .. collapsing, no symlink resolution). It exists
 * to make "did the user type the same library path as the one the server
 * already has registered?" comparisons robust to trailing-slash and
 * whitespace differences.
 */
export function normalizeLibraryPath(input: string): string {
  const trimmed = input.trim()
  if (trimmed === '/' || trimmed === '\\') {
    return trimmed
  }
  return trimmed.replace(/[\\/]+$/, '')
}
