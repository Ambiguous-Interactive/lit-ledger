import type { AuthPrincipalPayload } from "@lit-ledger/domain";

export interface LibraryTarget {
  id: number;
  label: string;
}

export function adminLibraryTargets(
  principal: AuthPrincipalPayload | null,
): LibraryTarget[] {
  if (!principal || principal.instanceAdmin) {
    return [];
  }

  return Object.entries(principal.libraryRoles ?? {})
    .flatMap(([rawId, role]) => {
      const id = Number(rawId);
      if (
        role !== "library_admin" ||
        !Number.isSafeInteger(id) ||
        id <= 0 ||
        String(id) !== rawId
      ) {
        return [];
      }
      return [{ id, label: `Library #${id}` }];
    })
    .sort((a, b) => a.id - b.id);
}

export function defaultAdminLibraryId(
  principal: AuthPrincipalPayload | null,
): number | undefined {
  return adminLibraryTargets(principal)[0]?.id;
}
