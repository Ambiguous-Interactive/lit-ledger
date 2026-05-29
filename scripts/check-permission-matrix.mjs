#!/usr/bin/env node
// Internal-consistency check for docs/permissions/permission-matrix.yaml.
//
// Mirrors TestPermissionMatrixFixtureIsInternallyConsistent in
// internal/api/route_classification_contract_test.go so the matrix can
// be checked without a Go toolchain (e.g. in npm hooks). The check is
// intentionally narrow: it verifies the YAML's internal coherence
// (unique IDs, every grant references a declared permission, every
// declared role has a matrix entry, etc.) — it does NOT compare the
// matrix against route classifications, which Phase 6 will wire.
import { readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { parse } from "yaml";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const matrixPath = resolve(repoRoot, "docs/permissions/permission-matrix.yaml");

const ALLOWED_ROLE_SCOPES = new Set(["instance", "library", "user"]);
const ALLOWED_PERMISSION_SCOPES = new Set(["instance", "library", "user"]);

const errors = [];
const recordError = (message) => {
  errors.push(message);
};

const loadFixture = async () => {
  const raw = await readFile(matrixPath, "utf8");
  const parsed = parse(raw);
  if (!parsed || typeof parsed !== "object") {
    throw new Error(`failed to parse ${matrixPath}`);
  }
  if (parsed.version !== 1) {
    throw new Error(
      `${matrixPath}: version must be 1 (got ${JSON.stringify(parsed.version)})`,
    );
  }
  return parsed;
};

const fixture = await loadFixture();

const roleIds = new Set();
for (const role of fixture.roles ?? []) {
  const id = typeof role?.id === "string" ? role.id.trim() : "";
  if (!id) {
    recordError("role with empty id detected");
    continue;
  }
  if (roleIds.has(id)) {
    recordError(`duplicate role id ${JSON.stringify(id)}`);
  }
  roleIds.add(id);
  if (!ALLOWED_ROLE_SCOPES.has(role.scope)) {
    recordError(
      `role ${JSON.stringify(id)}: scope ${JSON.stringify(
        role.scope,
      )} not one of ${JSON.stringify([...ALLOWED_ROLE_SCOPES])}`,
    );
  }
  if (typeof role.description !== "string" || role.description.trim() === "") {
    recordError(`role ${JSON.stringify(id)}: description must be non-empty`);
  }
}

const permissionIds = new Set();
for (const permission of fixture.permissions ?? []) {
  const id = typeof permission?.id === "string" ? permission.id.trim() : "";
  if (!id) {
    recordError("permission with empty id detected");
    continue;
  }
  if (permissionIds.has(id)) {
    recordError(`duplicate permission id ${JSON.stringify(id)}`);
  }
  permissionIds.add(id);
  if (!ALLOWED_PERMISSION_SCOPES.has(permission.scope)) {
    recordError(
      `permission ${JSON.stringify(id)}: scope ${JSON.stringify(
        permission.scope,
      )} not one of ${JSON.stringify([...ALLOWED_PERMISSION_SCOPES])}`,
    );
  }
  if (
    typeof permission.description !== "string" ||
    permission.description.trim() === ""
  ) {
    recordError(
      `permission ${JSON.stringify(id)}: description must be non-empty`,
    );
  }
}

const matrix = fixture.matrix ?? {};
for (const [role, grants] of Object.entries(matrix)) {
  if (!roleIds.has(role)) {
    recordError(`matrix references undeclared role ${JSON.stringify(role)}`);
  }
  if (!Array.isArray(grants)) {
    recordError(`matrix[${JSON.stringify(role)}] must be an array`);
    continue;
  }
  const seen = new Set();
  for (const grant of grants) {
    if (!permissionIds.has(grant)) {
      recordError(
        `matrix[${JSON.stringify(role)}] references undeclared permission ${JSON.stringify(grant)}`,
      );
    }
    if (seen.has(grant)) {
      recordError(
        `matrix[${JSON.stringify(role)}] lists permission ${JSON.stringify(grant)} more than once`,
      );
    }
    seen.add(grant);
  }
}

for (const role of roleIds) {
  if (!(role in matrix)) {
    recordError(
      `matrix missing entry for declared role ${JSON.stringify(role)} (use [] for revoked-style empty grants)`,
    );
  }
}

// instance_admin must be a superset of every other role's grants:
// any permission granted anywhere in the matrix must also be granted
// to instance_admin. Phase 6 middleware relies on this invariant to
// shortcut the (caller, library) lookup when the caller is an
// instance_admin.
const instanceAdminGrants = Array.isArray(matrix.instance_admin)
  ? new Set(matrix.instance_admin)
  : new Set();
for (const [role, grants] of Object.entries(matrix)) {
  if (role === "instance_admin" || !Array.isArray(grants)) {
    continue;
  }
  for (const grant of grants) {
    if (!instanceAdminGrants.has(grant)) {
      recordError(
        `permission ${JSON.stringify(grant)} granted to role ${JSON.stringify(
          role,
        )} but missing from instance_admin (instance_admin must be a superset of every role)`,
      );
    }
  }
}

const contactStateIds = new Set();
for (const state of fixture.contact_states ?? []) {
  const id = typeof state?.id === "string" ? state.id.trim() : "";
  if (!id) {
    recordError("contact_state with empty id detected");
    continue;
  }
  if (contactStateIds.has(id)) {
    recordError(`duplicate contact_state id ${JSON.stringify(id)}`);
  }
  contactStateIds.add(id);
  if (
    typeof state.description !== "string" ||
    state.description.trim() === ""
  ) {
    recordError(
      `contact_state ${JSON.stringify(id)}: description must be non-empty`,
    );
  }
}

if (errors.length > 0) {
  console.error(
    `permission-matrix.yaml failed internal consistency check (${errors.length} error(s)):`,
  );
  for (const error of errors) {
    console.error(`  - ${error}`);
  }
  process.exit(1);
}

console.log(
  `permission-matrix.yaml ok (${roleIds.size} roles, ${permissionIds.size} permissions, ${contactStateIds.size} contact states)`,
);
