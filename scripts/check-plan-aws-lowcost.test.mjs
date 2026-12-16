#!/usr/bin/env node
// Tests for scripts/check-plan-aws-lowcost.mjs.
import assert from "node:assert/strict";
import { validatePlan } from "./check-plan-aws-lowcost.mjs";
import test from "node:test";

const lockedDecisions = `
## Locked Decisions

| Area                   | Decision                                                                                                                   |
| ---------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| Production persistence | Production app runtime is disposable: no durable app state on host; durable records live in RDS and durable blobs/backups live in S3. |
| Deployment             | AWS low-cost EC2 bootstrap in us-west-1 with private RDS Postgres, S3, SSM, Route53, Caddy, and optional ECS/Fargate/ALB scale-up. |
`;

const passingPhase10 = `
## Phase 10: Right-Sized AWS Production Skeleton

### Goal

Deploy a low-cost production bootstrap in us-west-1. The light-use target is
<$35/month, with a checked estimate of $34.73/month before taxes and usage over
the documented caps. A strict <$30/month profile is experimental until it
passes runtime validation.

### Implementation

- Use EC2 t4g.micro, Caddy, S3, ECR, GitHub OIDC, and SSM Run Command.
- Use RDS PostgreSQL db.t4g.micro as private RDS.
- Use Terraform in infra/aws-lowcost, S3 remote state, and a DynamoDB lock table.
- Use one public subnet for EC2 and two private subnets for the RDS DB subnet group.
- RDS is private and not publicly accessible.
- Default exclusions: ALB, ECS/Fargate, NAT Gateway, Multi-AZ, and no permanent staging.

| Item | Monthly estimate |
| ---- | ---------------- |
| EC2 t4g.micro, 730 hours | $7.30 |
| Public IPv4 / Elastic IP | $3.65 |
| EC2 20 GiB gp3 root volume | $1.92 |
| RDS PostgreSQL db.t4g.micro, 730 hours | $15.33 |
| RDS 20 GiB gp3 | $2.76 |
| S3 Standard 20 GiB cap | $0.52 |
| Route53 hosted zone | $0.50 |
| ECR + Terraform state + DynamoDB lock cap | <= $0.75 |
| CloudWatch logs/alarms cap | <= $1.50 |
| RDS backup overage cap | <= $0.50 |
| Checked estimate | $34.73/month |

- Configure DB_DIALECT=postgres and DATABASE_URL, open through
  db.NewDBWithDialect, and run RunMigrationsWithDialect.
- SQLite hot-backup APIs are disabled or replaced under Postgres.
- RDS backup/PITR retention is 7 days and RDS backup overage is capped at $0.50.
- No atomic DB+S3 point-in-time restore is promised.
- This is not high availability.
- CloudWatch uses 7-day retention and a $1.50 cap.
- Create one AWS Budget with $20, $25, and $30 thresholds.
- EC2 T4g Unlimited CPU credits and RDS T4g/T3 CPU credits can create
  overage charges above the checked estimate; alarms track EC2 CPU credit usage,
  EC2 CPU credit balance, RDS CPU credit usage, and RDS CPU credit balance.
- Keep no durable app state on host.

## Phase 11: Mobile App V1
`;

test("passes a right-sized us-west-1 low-cost AWS plan", () => {
  assert.deepEqual(validatePlan(`${lockedDecisions}\n${passingPhase10}`), []);
});

test("rejects the old ALB/ECS/staging production shape", () => {
  const content = `
## Locked Decisions

| Area                   | Decision                                                                                                                   |
| ---------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| Production persistence | ECS tasks are stateless: durable records live in RDS and durable blobs/backups live in S3, not task-local disk or volumes. |
| Deployment             | AWS ALB + ECS service + RDS Postgres + S3 + Secrets Manager/SSM + Route53/ACM + CloudWatch/OTEL. |

## Phase 10: AWS Production Walking Skeleton

- Add IaC for:
  - ALB.
  - ECS service/task.
- Deploy to staging.
- Promote to production.

### Acceptance Criteria

- Staging deploy works from CI.

## Phase 11: Mobile App V1
`;

  const findings = validatePlan(content);
  assert.ok(
    findings.some((finding) => finding.includes("right-sized Phase 10")),
  );
  assert.ok(
    findings.some((finding) =>
      finding.includes("old ALB/ECS locked deployment default"),
    ),
  );
  assert.ok(
    findings.some((finding) =>
      finding.includes("permanent staging deploy step"),
    ),
  );
});

test("rejects us-east-1 or under-$30 as the default target", () => {
  const content = `${lockedDecisions}\n${passingPhase10}`
    .replaceAll("us-west-1", "us-east-1")
    .replace("<$35/month", "<$30/month")
    .replaceAll("$34.73/month", "$29.00/month");

  const findings = validatePlan(content);
  assert.ok(findings.some((finding) => finding.includes("primary region")));
  assert.ok(findings.some((finding) => finding.includes("under $35/month")));
  assert.ok(findings.some((finding) => finding.includes("checked estimate")));
});

test("rejects missing Postgres runtime readiness", () => {
  const content = `${lockedDecisions}\n${passingPhase10}`.replace(
    "- Configure DB_DIALECT=postgres and DATABASE_URL, open through\n" +
      "  db.NewDBWithDialect, and run RunMigrationsWithDialect.\n",
    "",
  );

  const findings = validatePlan(content);
  assert.ok(
    findings.some((finding) => finding.includes("DB_DIALECT=postgres")),
  );
  assert.ok(findings.some((finding) => finding.includes("DATABASE_URL")));
  assert.ok(findings.some((finding) => finding.includes("NewDBWithDialect")));
  assert.ok(
    findings.some((finding) => finding.includes("RunMigrationsWithDialect")),
  );
});

test("rejects generic Terraform text without the low-cost infrastructure path", () => {
  const content = `${lockedDecisions}\n${passingPhase10}`.replace(
    "Use Terraform in infra/aws-lowcost",
    "Use Terraform for the default stack",
  );

  const findings = validatePlan(content);
  assert.ok(
    findings.some((finding) =>
      finding.includes("Terraform low-cost infrastructure path"),
    ),
  );
});

test("rejects locked-decision rows that rely on later Phase 10 text", () => {
  const content = `${lockedDecisions}\n${passingPhase10}`.replace(
    "| Deployment             | AWS low-cost EC2 bootstrap in us-west-1 with private RDS Postgres, S3, SSM, Route53, Caddy, and optional ECS/Fargate/ALB scale-up. |\n",
    "| Deployment             | AWS low-cost EC2 bootstrap only. |\n",
  );

  const findings = validatePlan(content);
  assert.ok(
    findings.some(
      (finding) =>
        finding.includes("locked deployment decision") &&
        finding.includes("private RDS") &&
        finding.includes("SSM"),
    ),
  );
});

test("rejects locked-decision row masking by later tables", () => {
  const laterMaskingTable = [
    "",
    "| Deployment | low-cost EC2 with private RDS, S3, SSM, Route53 |",
    "| Production persistence | runtime is disposable with RDS and S3 |",
    "",
  ].join("\n");
  const content = `${lockedDecisions}\n${passingPhase10}${laterMaskingTable}`
    .replace(
      "| Deployment             | AWS low-cost EC2 bootstrap in us-west-1 with private RDS Postgres, S3, SSM, Route53, Caddy, and optional ECS/Fargate/ALB scale-up. |\n",
      "| Deployment             | AWS low-cost EC2 bootstrap only. |\n",
    )
    .replace(
      "| Production persistence | Production app runtime is disposable: no durable app state on host; durable records live in RDS and durable blobs/backups live in S3. |\n",
      "| Production persistence | Production app runtime uses managed services. |\n",
    );

  const findings = validatePlan(content);
  assert.ok(
    findings.some(
      (finding) =>
        finding.includes("locked deployment decision") &&
        finding.includes("private RDS"),
    ),
  );
  assert.ok(
    findings.some(
      (finding) =>
        finding.includes("locked production persistence decision") &&
        finding.includes("runtime is disposable"),
    ),
  );
});

test("rejects missing BOM table even when prose includes the checked estimate", () => {
  const content = `${lockedDecisions}\n${passingPhase10}`.replace(
    /\n\| Item \| Monthly estimate \|[\s\S]*?\| Checked estimate \| \$34\.73\/month \|\n/,
    "\n",
  );

  const findings = validatePlan(content);
  assert.ok(findings.some((finding) => finding.includes("missing BOM row")));
});

test("rejects BOM row drift from the checked estimate", () => {
  const content = `${lockedDecisions}\n${passingPhase10}`.replace(
    "| EC2 t4g.micro, 730 hours | $7.30 |",
    "| EC2 t4g.micro, 730 hours | $1.00 |",
  );

  const findings = validatePlan(content);
  assert.ok(
    findings.some((finding) =>
      finding.includes("EC2 t4g.micro, 730 hours expected $7.30"),
    ),
  );
});

test("rejects unexpected BOM rows even when the checked estimate is unchanged", () => {
  const content = `${lockedDecisions}\n${passingPhase10}`.replace(
    "| Checked estimate | $34.73/month |",
    "| NAT Gateway | $32.85 |\n| Checked estimate | $34.73/month |",
  );

  const findings = validatePlan(content);
  assert.ok(
    findings.some((finding) =>
      finding.includes("unexpected BOM row: NAT Gateway"),
    ),
  );
  assert.ok(
    findings.some((finding) =>
      finding.includes("BOM rows sum to $67.58, expected $34.73"),
    ),
  );
});

test("rejects ECS/Fargate as the default runtime shape", () => {
  const content = `${lockedDecisions}\n${passingPhase10}`.replace(
    "- Default exclusions: ALB, ECS/Fargate, NAT Gateway, Multi-AZ, and no permanent staging.",
    "- Default runtime uses ECS/Fargate with an ALB and excludes only NAT Gateway, Multi-AZ, and permanent staging.",
  );

  const findings = validatePlan(content);
  assert.ok(
    findings.some((finding) =>
      finding.includes("default excludes ECS/Fargate"),
    ),
  );
  assert.ok(
    findings.some((finding) =>
      finding.includes("ECS/Fargate default runtime language"),
    ),
  );
});

test("rejects missing CPU-credit overage caveats", () => {
  const content = `${lockedDecisions}\n${passingPhase10}`.replace(
    "- EC2 T4g Unlimited CPU credits and RDS T4g/T3 CPU credits can create\n" +
      "  overage charges above the checked estimate; alarms track EC2 CPU credit usage,\n" +
      "  EC2 CPU credit balance, RDS CPU credit usage, and RDS CPU credit balance.\n",
    "",
  );

  const findings = validatePlan(content);
  assert.ok(findings.some((finding) => finding.includes("EC2 T4g CPU-credit")));
  assert.ok(findings.some((finding) => finding.includes("RDS T4g CPU-credit")));
});

test("the shared export-context helper drives the in-export skip", async () => {
  const { isPublicExportRun } = await import("./lib/public-export-context.mjs");
  assert.equal(isPublicExportRun({ LIT_LEDGER_PUBLIC_EXPORT: "1" }), true);
  assert.equal(isPublicExportRun({}), false);
});
