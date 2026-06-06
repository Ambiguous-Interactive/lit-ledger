import { describe, expect, it } from "vitest";
import type { AuthPrincipalPayload } from "@lit-ledger/domain";

import {
  adminLibraryTargets,
  defaultAdminLibraryID,
} from "@/lib/library-targets";
import { testPrincipal } from "@/test/msw-handlers";

function principal(
  overrides: Partial<AuthPrincipalPayload>,
): AuthPrincipalPayload {
  return {
    ...testPrincipal,
    libraryRoles: {},
    ...overrides,
  };
}

describe("library-targets", () => {
  it("returns no finite targets for instance admins", () => {
    const p = principal({
      instanceAdmin: true,
      libraryRoles: { "9": "library_admin" },
    });

    expect(adminLibraryTargets(p)).toEqual([]);
    expect(defaultAdminLibraryID(p)).toBeUndefined();
  });

  it("filters, validates, and sorts library-admin memberships", () => {
    const p = principal({
      instanceAdmin: false,
      libraryRoles: {
        "12": "reader",
        "8": "library_admin",
        "3": "library_admin",
        "4.5": "library_admin",
        "-2": "library_admin",
        "01": "library_admin",
      },
    });

    expect(adminLibraryTargets(p)).toEqual([
      { id: 3, label: "Library #3" },
      { id: 8, label: "Library #8" },
    ]);
    expect(defaultAdminLibraryID(p)).toBe(3);
  });
});
