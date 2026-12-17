// Shared public-export context for guardrails that read files the public
// export excludes (Focus item O6a, #373; decision ADR 0011).
//
// scripts/export-public-tree.sh sets LIT_LEDGER_PUBLIC_EXPORT=1 while it
// runs the gate suite inside the export directory. Guardrails that guard
// files the manifest excludes (PLAN.md, GOAL.md, progress/) call
// isPublicExportRun to treat a missing guarded file as "not applicable"
// instead of an error. Without the variable, a missing file still fails,
// so deleting PLAN.md from the source repo stays a hard error.

export const PUBLIC_EXPORT_ENV_VAR = "LIT_LEDGER_PUBLIC_EXPORT";

export const isPublicExportRun = (env = process.env) =>
  env[PUBLIC_EXPORT_ENV_VAR] === "1";

export const exportNotApplicableMessage = (file) =>
  `${file} is not part of a public export tree; contract not applicable`;
