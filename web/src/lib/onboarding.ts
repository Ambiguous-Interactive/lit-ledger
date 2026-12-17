const PENDING_LIBRARY_SEED_TARGET_KEY = "lit-ledger.pendingLibrarySeedTarget";

function validSeedTarget(value: string | null): string | null {
  if (!value || !value.startsWith("/") || value.startsWith("//")) {
    return null;
  }
  return value;
}

export function rememberLibrarySeedTarget(target: string): void {
  try {
    window.sessionStorage.setItem(PENDING_LIBRARY_SEED_TARGET_KEY, target);
  } catch {
    // Session storage can be unavailable in hardened browser contexts.
  }
}

export function consumeLibrarySeedTarget(): string | null {
  try {
    const target = validSeedTarget(
      window.sessionStorage.getItem(PENDING_LIBRARY_SEED_TARGET_KEY),
    );
    window.sessionStorage.removeItem(PENDING_LIBRARY_SEED_TARGET_KEY);
    return target;
  } catch {
    return null;
  }
}

export function clearLibrarySeedTarget(): void {
  try {
    window.sessionStorage.removeItem(PENDING_LIBRARY_SEED_TARGET_KEY);
  } catch {
    // Session storage can be unavailable in hardened browser contexts.
  }
}
