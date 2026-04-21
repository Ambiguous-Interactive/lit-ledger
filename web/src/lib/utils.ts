import { type ClassValue, clsx } from 'clsx'
import { twMerge } from 'tailwind-merge'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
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
