#!/usr/bin/env node
// PLAN.md low-cost AWS deployment contract.
import { readFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import { cliArgs } from "./lib/cli-argv.mjs";
import { isMainModule } from "./lib/esm-entrypoint.mjs";
import { exportNotApplicableMessage, isPublicExportRun } from "./lib/public-export-context.mjs";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");

const HELP = `Usage: check-plan-aws-lowcost.mjs [--file=PATH]

Verifies that PLAN.md keeps the AWS production skeleton right-sized for the
current low-cost target:

  - primary region us-west-1
  - light-use target under $35/month, not a guaranteed under-$30 default
  - EC2 + private RDS + S3 bootstrap architecture
  - ALB/ECS/NAT/Multi-AZ/permanent staging only as optional scale-up choices
  - explicit bill of materials, exclusions, cost controls, and reliability
    limits

Exit codes:
  0  contract passes
  1  contract findings
  2  argument or I/O error
`;

const REQUIRED_PHASE10_PATTERNS = [
  {
    label: "right-sized Phase 10 heading",
    re: /^## Phase 10: Right-Sized AWS Production Skeleton\b/m,
  },
  { label: "primary region us-west-1", re: /\bus-west-1\b/ },
  {
    label: "light-use budget target under $35/month",
    re: /<\$35\/month|<\$35\/mo/i,
  },
  {
    label: "checked us-west-1 estimate",
    re: /\$34\.73\/month|\$34\.73\/mo/i,
  },
  {
    label: "strict under-$30 profile is experimental",
    re: /<\$30\/month[\s\S]{0,240}experimental|experimental[\s\S]{0,240}<\$30\/month|<\$30\/mo[\s\S]{0,240}experimental|experimental[\s\S]{0,240}<\$30\/mo/i,
  },
  { label: "EC2 t4g.micro runtime", re: /EC2\s+`?t4g\.micro`?/i },
  {
    label: "private RDS db.t4g.micro Postgres",
    re: /RDS[\s\S]{0,160}PostgreSQL[\s\S]{0,160}`?db\.t4g\.micro`?|`?db\.t4g\.micro`?[\s\S]{0,160}RDS[\s\S]{0,160}PostgreSQL/i,
  },
  { label: "S3 durable storage", re: /\bS3\b/ },
  { label: "Caddy TLS/proxy default", re: /\bCaddy\b/ },
  { label: "SSM Run Command deploy path", re: /SSM Run Command/i },
  { label: "GitHub OIDC deploy auth", re: /GitHub OIDC/i },
  { label: "ECR image registry", re: /\bECR\b/ },
  {
    label: "Terraform low-cost infrastructure path",
    re: /infra\/aws-lowcost/i,
  },
  {
    label: "remote Terraform state and DynamoDB lock",
    re: /S3 remote state[\s\S]{0,240}DynamoDB[\s\S]{0,120}lock|DynamoDB[\s\S]{0,120}lock[\s\S]{0,240}S3 remote state/i,
  },
  {
    label: "RDS subnet group uses two private subnets",
    re: /two private subnets[\s\S]{0,180}RDS DB subnet group|RDS DB subnet group[\s\S]{0,180}two private subnets/i,
  },
  {
    label: "RDS is private/not publicly accessible",
    re: /RDS is private|RDS is not publicly accessible|not public RDS|no public RDS/i,
  },
  {
    label: "default excludes ALB",
    re: /\bALB\b[\s\S]{0,160}(optional|scale-up|excluded|not default|default exclusion)|default exclusions?[\s\S]{0,240}\bALB\b/i,
  },
  {
    label: "default excludes ECS/Fargate",
    re: /default exclusions?:[\s\S]{0,240}\bECS\/Fargate\b|default exclusions?[\s\S]{0,240}\bECS\b[\s\S]{0,120}\bFargate\b/i,
  },
  {
    label: "default excludes NAT Gateway",
    re: /NAT Gateway[\s\S]{0,160}(optional|scale-up|excluded|not default|default exclusion)|default exclusions?[\s\S]{0,240}NAT Gateway/i,
  },
  {
    label: "default excludes Multi-AZ",
    re: /Multi-AZ[\s\S]{0,160}(optional|scale-up|excluded|not default|default exclusion)|default exclusions?[\s\S]{0,240}Multi-AZ/i,
  },
  {
    label: "no permanent staging default",
    re: /permanent staging[\s\S]{0,160}(optional|excluded|not default|default exclusion|no permanent)|no permanent staging/i,
  },
  { label: "DB_DIALECT=postgres runtime config", re: /DB_DIALECT=postgres/ },
  { label: "DATABASE_URL runtime config", re: /DATABASE_URL/ },
  {
    label: "Postgres opens through NewDBWithDialect",
    re: /db\.NewDBWithDialect/,
  },
  {
    label: "Postgres migrations use RunMigrationsWithDialect",
    re: /RunMigrationsWithDialect/,
  },
  {
    label: "SQLite hot backup disabled or replaced under Postgres",
    re: /SQLite hot-backup[\s\S]{0,160}(disabled|replaced)|disabled[\s\S]{0,160}SQLite hot-backup|replaced[\s\S]{0,160}SQLite hot-backup/i,
  },
  {
    label: "RDS backup/PITR retention and cost cap",
    re: /RDS[\s\S]{0,120}(backup|PITR)[\s\S]{0,120}7 days[\s\S]{0,240}\$0\.50|RDS[\s\S]{0,120}\$0\.50[\s\S]{0,240}(backup|PITR)[\s\S]{0,120}7 days/i,
  },
  {
    label: "no atomic DB+S3 point-in-time restore promise",
    re: /no atomic DB\+S3 point-in-time restore|No atomic DB\+S3 point-in-time restore/i,
  },
  {
    label: "host or AZ failure is not HA",
    re: /not high availability|not HA|Host, EC2 hardware, or AZ failure/i,
  },
  {
    label: "CloudWatch 7-day retention and cap",
    re: /CloudWatch[\s\S]{0,160}7-day retention[\s\S]{0,160}\$1\.50|CloudWatch[\s\S]{0,160}\$1\.50[\s\S]{0,160}7-day retention/i,
  },
  {
    label: "AWS Budget alert thresholds",
    re: /AWS Budget[\s\S]{0,240}\$20[\s\S]{0,120}\$25[\s\S]{0,120}\$30/i,
  },
  {
    label: "EC2 T4g CPU-credit overage caveat and alarms",
    re: /EC2\s+T4g[\s\S]{0,160}CPU credits[\s\S]{0,240}overage[\s\S]{0,240}EC2\s+CPU credit usage[\s\S]{0,160}EC2\s+CPU credit balance/i,
  },
  {
    label: "RDS T4g CPU-credit overage caveat and alarms",
    re: /RDS\s+T4g\/T3[\s\S]{0,160}CPU credits[\s\S]{0,240}overage[\s\S]{0,240}RDS\s+CPU credit usage[\s\S]{0,160}RDS\s+CPU credit balance/i,
  },
  {
    label: "no durable app state on host",
    re: /no durable app state on host/i,
  },
];

const REQUIRED_LOCKED_DECISION_ROWS = [
  {
    label: "locked deployment decision names low-cost EC2 bootstrap",
    rowLabel: "Deployment",
    terms: ["low-cost EC2", "private RDS", "S3", "SSM", "Route53"],
  },
  {
    label:
      "locked production persistence decision is runtime-disposable, not ECS-specific",
    rowLabel: "Production persistence",
    terms: ["runtime is disposable", "RDS", "S3"],
  },
];

const FORBIDDEN_FULL_PLAN_PATTERNS = [
  {
    label: "old ALB/ECS locked deployment default",
    re: /\| Deployment\s+\|\s+AWS ALB \+ ECS service \+ RDS Postgres \+ S3/i,
  },
  {
    label: "old ECS-specific persistence invariant",
    re: /\| Production persistence\s+\|\s+ECS tasks are stateless/i,
  },
];

const FORBIDDEN_PHASE10_PATTERNS = [
  { label: "permanent staging deploy step", re: /Deploy to staging/i },
  { label: "staging promotion step", re: /Promote to production/i },
  {
    label: "staging acceptance criterion",
    re: /Staging deploy works from CI/i,
  },
  {
    label: "ECS/Fargate default runtime language",
    re: /default runtime uses[\s\S]{0,120}\b(?:ECS\/Fargate|ECS|Fargate)\b|\b(?:ECS\/Fargate|ECS|Fargate)\b[\s\S]{0,80}(?:as|is)\s+the\s+default/i,
  },
  {
    label: "ALB default runtime language",
    re: /default runtime uses[\s\S]{0,120}\bALB\b|\bALB\b[\s\S]{0,80}(?:as|is)\s+the\s+default/i,
  },
];

const REQUIRED_BOM_ROWS = [
  { label: "EC2 t4g.micro, 730 hours", amount: 7.3 },
  { label: "Public IPv4 / Elastic IP", amount: 3.65 },
  { label: "EC2 20 GiB gp3 root volume", amount: 1.92 },
  { label: "RDS PostgreSQL db.t4g.micro, 730 hours", amount: 15.33 },
  { label: "RDS 20 GiB gp3", amount: 2.76 },
  { label: "S3 Standard 20 GiB cap", amount: 0.52 },
  { label: "Route53 hosted zone", amount: 0.5 },
  { label: "ECR + Terraform state + DynamoDB lock cap", amount: 0.75 },
  { label: "CloudWatch logs/alarms cap", amount: 1.5 },
  { label: "RDS backup overage cap", amount: 0.5 },
];

const CHECKED_ESTIMATE = 34.73;
const MONEY_TOLERANCE = 0.005;

export function phase10Section(content) {
  const start = content.match(/^## Phase 10: .+$/m);
  if (!start || start.index === undefined) {
    return "";
  }
  const rest = content.slice(start.index);
  const next = rest.slice(start[0].length).match(/\n## Phase 11: /);
  if (!next || next.index === undefined) {
    return rest;
  }
  return rest.slice(0, start[0].length + next.index);
}

export function sectionByHeading(content, heading) {
  const escapedHeading = heading.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const start = content.match(new RegExp(`^## ${escapedHeading}\\s*$`, "m"));
  if (!start || start.index === undefined) {
    return "";
  }
  const rest = content.slice(start.index);
  const next = rest.slice(start[0].length).match(/\n## /);
  if (!next || next.index === undefined) {
    return rest;
  }
  return rest.slice(0, start[0].length + next.index);
}

function normalizeCell(text) {
  return text
    .replace(/`/g, "")
    .replace(/\*\*/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

function markdownTableRows(section) {
  const rows = [];
  for (const line of section.split(/\r?\n/)) {
    const cells = markdownTableCells(line);
    if (!cells || cells.length === 0) {
      continue;
    }
    if (cells.length >= 2) {
      rows.push(cells);
    }
  }
  return rows;
}

function markdownTableCells(line) {
  const trimmed = line.trim();
  if (!trimmed.startsWith("|") || !trimmed.endsWith("|")) {
    return null;
  }
  const cells = trimmed
    .slice(1, -1)
    .split("|")
    .map((cell) => normalizeCell(cell));
  if (cells.every((cell) => /^:?-+:?$/.test(cell))) {
    return [];
  }
  return cells;
}

function lockedDecisionRows(lockedDecisionsSection) {
  const rows = new Map();
  for (const cells of markdownTableRows(lockedDecisionsSection)) {
    if (cells.length < 2) {
      continue;
    }
    rows.set(cells[0], cells[1]);
  }
  return rows;
}

function validateLockedDecisionRows(content) {
  const lockedDecisions = sectionByHeading(content, "Locked Decisions");
  const rows = lockedDecisionRows(lockedDecisions);
  const findings = [];
  if (lockedDecisions.length === 0) {
    findings.push("PLAN.md missing: Locked Decisions section");
    return findings;
  }
  for (const { label, rowLabel, terms } of REQUIRED_LOCKED_DECISION_ROWS) {
    const row = rows.get(rowLabel);
    if (!row) {
      findings.push(`PLAN.md missing: ${label}`);
      continue;
    }
    const missingTerms = terms.filter((term) => !row.includes(term));
    if (missingTerms.length > 0) {
      findings.push(
        `PLAN.md missing: ${label} (${rowLabel} row lacks ${missingTerms.join(
          ", ",
        )})`,
      );
    }
  }
  return findings;
}

function parseMoney(cell) {
  const match = cell.match(/\$([0-9]+(?:\.[0-9]+)?)/);
  if (!match) {
    return null;
  }
  return Number.parseFloat(match[1]);
}

function bomRows(phase10) {
  const rows = new Map();
  const duplicates = [];
  let inBomTable = false;

  for (const line of phase10.split(/\r?\n/)) {
    const cells = markdownTableCells(line);
    if (!inBomTable) {
      if (cells && cells[0] === "Item" && cells[1] === "Monthly estimate") {
        inBomTable = true;
      }
      continue;
    }

    if (cells === null) {
      break;
    }
    if (cells.length === 0 || cells.length < 2 || cells[0] === "Item") {
      continue;
    }
    if (rows.has(cells[0])) {
      duplicates.push(cells[0]);
    }
    rows.set(cells[0], cells[1]);
  }

  return { rows, duplicates };
}

function closeEnough(actual, expected) {
  return Math.abs(actual - expected) <= MONEY_TOLERANCE;
}

function validateBom(phase10) {
  const { rows, duplicates } = bomRows(phase10);
  const findings = [];
  const requiredLabels = new Set(REQUIRED_BOM_ROWS.map(({ label }) => label));
  let computed = 0;

  for (const duplicate of duplicates) {
    findings.push(`Phase 10 duplicate BOM row: ${duplicate}`);
  }

  for (const [label, cell] of rows) {
    if (label === "Checked estimate") {
      continue;
    }
    const parsed = parseMoney(cell);
    if (parsed === null) {
      findings.push(`Phase 10 BOM row has no dollar amount: ${label}`);
      continue;
    }
    computed += parsed;
    if (!requiredLabels.has(label)) {
      findings.push(`Phase 10 unexpected BOM row: ${label}`);
    }
  }

  for (const { label, amount } of REQUIRED_BOM_ROWS) {
    const cell = rows.get(label);
    if (!cell) {
      findings.push(`Phase 10 missing BOM row: ${label}`);
      continue;
    }
    const parsed = parseMoney(cell);
    if (parsed === null) {
      findings.push(`Phase 10 BOM row has no dollar amount: ${label}`);
      continue;
    }
    if (!closeEnough(parsed, amount)) {
      findings.push(
        `Phase 10 BOM row ${label} expected $${amount.toFixed(
          2,
        )}, found $${parsed.toFixed(2)}`,
      );
    }
  }

  const checkedCell = rows.get("Checked estimate");
  if (!checkedCell) {
    findings.push("Phase 10 missing BOM row: Checked estimate");
    return findings;
  }
  const checked = parseMoney(checkedCell);
  if (checked === null) {
    findings.push("Phase 10 checked estimate row has no dollar amount");
  } else if (!closeEnough(checked, CHECKED_ESTIMATE)) {
    findings.push(
      `Phase 10 checked estimate expected $${CHECKED_ESTIMATE.toFixed(
        2,
      )}, found $${checked.toFixed(2)}`,
    );
  }

  if (!closeEnough(computed, CHECKED_ESTIMATE)) {
    findings.push(
      `Phase 10 BOM rows sum to $${computed.toFixed(2)}, expected $${CHECKED_ESTIMATE.toFixed(
        2,
      )}`,
    );
  }

  return findings;
}

function missingPatterns(section, patterns, scope) {
  return patterns
    .filter(({ re }) => !re.test(section))
    .map(({ label }) => `${scope} missing: ${label}`);
}

function forbiddenPatterns(section, patterns, scope) {
  return patterns
    .filter(({ re }) => re.test(section))
    .map(({ label }) => `${scope} still contains: ${label}`);
}

export function validatePlan(content) {
  const phase10 = phase10Section(content);
  const findings = [];

  if (phase10.length === 0) {
    findings.push("PLAN.md missing Phase 10 section");
    return findings;
  }

  findings.push(
    ...missingPatterns(phase10, REQUIRED_PHASE10_PATTERNS, "Phase 10"),
    ...validateLockedDecisionRows(content),
    ...validateBom(phase10),
    ...forbiddenPatterns(content, FORBIDDEN_FULL_PLAN_PATTERNS, "PLAN.md"),
    ...forbiddenPatterns(phase10, FORBIDDEN_PHASE10_PATTERNS, "Phase 10"),
  );

  return findings;
}

function parseArgs(args) {
  const opts = { file: "PLAN.md" };
  for (const arg of args) {
    if (arg === "--help" || arg === "-h") {
      opts.help = true;
    } else if (arg.startsWith("--file=")) {
      opts.file = arg.slice("--file=".length);
    } else {
      throw new Error(`unknown argument: ${arg}`);
    }
  }
  return opts;
}

async function main() {
  let opts;
  try {
    opts = parseArgs(cliArgs());
  } catch (err) {
    console.error(err.message);
    console.error(HELP);
    process.exitCode = 2;
    return;
  }

  if (opts.help) {
    console.log(HELP);
    return;
  }

  const targetPath = resolve(repoRoot, opts.file);
  let content;
  try {
    content = await readFile(targetPath, "utf8");
  } catch (err) {
    if (isPublicExportRun() && err.code === "ENOENT" && opts.file === "PLAN.md") {
      // The public export excludes PLAN.md entirely (public-export
      // manifest), so the source-repo low-cost contract has no target.
      // scripts/export-public-tree.sh sets the export variable for the
      // whole gate suite; without it the missing file still fails below.
      // Only the manifest-excluded default target qualifies: any other
      // --file path must keep reporting its read error.
      console.log(exportNotApplicableMessage(opts.file));
      return;
    }
    console.error(`unable to read ${opts.file}: ${err.message}`);
    process.exitCode = 2;
    return;
  }

  const findings = validatePlan(content);
  if (findings.length === 0) {
    console.log(`PLAN.md AWS low-cost contract passed (${opts.file})`);
    return;
  }

  console.error(
    `PLAN.md AWS low-cost contract found ${findings.length} issue(s):`,
  );
  for (const finding of findings) {
    console.error(`- ${finding}`);
  }
  process.exitCode = 1;
}

if (isMainModule(import.meta.url)) {
  main();
}
