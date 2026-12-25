// MCP server catalog and per-machine selection for lit-ledger.
//
// The catalog is the single source of truth for every managed MCP server this
// repository hydrates into agent configs. Servers are described WITHOUT secret
// values: credentials travel by env-var NAME only (Codex `env_vars`, Claude
// `${VAR}` expansion, OpenCode `{env:VAR}` substitution), so no generated
// config ever carries a secret and no `.env.local` value is ever read here.
//
// Selection is deliberate and machine-local: the `*_MCP_SERVERS` selector env
// vars choose subsets, `all` (the default) or `none`. Secret presence never
// changes the generated output, so `npm run mcp:configure` is deterministic
// and never dirties the working tree behind the operator's back.
import fs from "node:fs";

const versions = JSON.parse(
  fs.readFileSync(new URL("./versions.json", import.meta.url), "utf8"),
);

export const VERSIONS = Object.freeze({ ...versions });

function fail(message) {
  throw new Error(message);
}

// The managed server catalog in write order. Names are bare TOML keys on
// purpose (no hyphens) so the Codex table headers never need quoting.
export const SERVER_NAMES = Object.freeze([
  "github",
  "git",
  "playwright",
  "zai_vision",
  "aws_docs",
  "aws_pricing",
  "aws_iac",
]);

export const RETIRED_SERVER_NAMES = Object.freeze([]);

// Selection groups: selector env var -> server ids it governs. Names follow
// the qora-redux convention (DEV_/ZAI_) with GITHUB and AWS added.
export const SELECTOR_GROUPS = Object.freeze({
  GITHUB: Object.freeze({ env: "GITHUB_MCP_SERVERS", ids: Object.freeze(["github"]) }),
  DEV: Object.freeze({ env: "DEV_MCP_SERVERS", ids: Object.freeze(["git", "playwright"]) }),
  ZAI: Object.freeze({ env: "ZAI_MCP_SERVERS", ids: Object.freeze(["zai_vision"]) }),
  AWS: Object.freeze({ env: "AWS_MCP_SERVERS", ids: Object.freeze(["aws_docs", "aws_pricing", "aws_iac"]) }),
});

function trimmed(value) {
  if (typeof value !== "string") return undefined;
  const text = value.trim();
  return text ? text : undefined;
}

// `subset|all|none`; `all` and unset mean every server in the group.
export function resolveSelection(group, env = process.env) {
  const spec = SELECTOR_GROUPS[group];
  if (!spec) fail(`Unknown MCP selector group: ${group}`);
  const requested = trimmed(env[spec.env]);
  if (requested === undefined || requested.toLowerCase() === "all") return [...spec.ids];
  if (requested.toLowerCase() === "none") return [];
  const ids = requested.split(",").map((id) => id.trim().toLowerCase()).filter(Boolean);
  for (const id of ids) {
    if (!spec.ids.includes(id)) {
      fail(`Unknown ${spec.env} entry: ${id} (known: ${spec.ids.join(", ")})`);
    }
  }
  return spec.ids.filter((id) => ids.includes(id));
}

// Credential vars pass by NAME in every dialect. Literal env entries are
// non-secret constants (log levels) and may be written inline everywhere.
// `claudeEnvDefaults` renders `${VAR:-default}` (Claude supports defaults,
// OpenCode does not, Codex forwards whatever the process has), and
// `opencodeSkipEnvNames` keeps vars out of OpenCode's `environment` map — an
// empty `{env:VAR}` there would shadow an inherited value with "".
const AWS_CREDENTIAL_NAMES = Object.freeze([
  "AWS_PROFILE",
  "AWS_REGION",
  "AWS_DEFAULT_REGION",
  "AWS_ACCESS_KEY_ID",
  "AWS_SECRET_ACCESS_KEY",
  "AWS_SESSION_TOKEN",
]);

export function serverById(id) {
  switch (id) {
    case "github":
      return {
        id,
        name: "github",
        summary: "issues, pull requests, checks, and workflows (native binary)",
        command: "github-mcp-server",
        args: ["stdio", "--toolsets", "default,actions"],
        envNames: ["GITHUB_PERSONAL_ACCESS_TOKEN"],
        literalEnv: {},
        codexStartupTimeoutSec: 20,
      };
    case "git": {
      const pkg = `mcp-server-git@${versions["mcp-server-git"]}`;
      return {
        id,
        name: "git",
        summary: "repository history, branches, diffs, and staging (mcp-server-git)",
        command: "uvx",
        args: [pkg, "--repository", "."],
        envNames: [],
        literalEnv: {},
        codexStartupTimeoutSec: 60,
      };
    }
    case "playwright":
      return {
        id,
        name: "playwright",
        summary: "headless Chromium screenshots and page automation (@playwright/mcp)",
        command: "npx",
        args: [
          "-y",
          `@playwright/mcp@${versions["@playwright/mcp"]}`,
          "--headless",
          "--no-sandbox",
          "--browser=chromium",
          "--idle-timeout=300000",
        ],
        envNames: [],
        literalEnv: {},
        codexStartupTimeoutSec: 60,
      };
    case "zai_vision":
      return {
        id,
        name: "zai_vision",
        summary: "image and video understanding (@z_ai/mcp-server, GLM Coding Plan)",
        command: "npx",
        args: ["-y", `@z_ai/mcp-server@${versions["@z_ai/mcp-server"]}`],
        envNames: ["Z_AI_API_KEY", "Z_AI_MODE"],
        literalEnv: {},
        claudeEnvDefaults: { Z_AI_MODE: "ZAI" },
        opencodeSkipEnvNames: ["Z_AI_MODE"],
        codexStartupTimeoutSec: 60,
      };
    case "aws_docs":
      return {
        id,
        name: "aws_docs",
        summary: "AWS documentation search and reading (awslabs)",
        command: "uvx",
        args: [`awslabs.aws-documentation-mcp-server@${versions["awslabs.aws-documentation-mcp-server"]}`],
        envNames: [],
        literalEnv: { FASTMCP_LOG_LEVEL: "ERROR" },
        codexStartupTimeoutSec: 60,
      };
    case "aws_pricing":
      return {
        id,
        name: "aws_pricing",
        summary: "AWS price list and cost estimates (awslabs)",
        command: "uvx",
        args: [`awslabs.aws-pricing-mcp-server@${versions["awslabs.aws-pricing-mcp-server"]}`],
        envNames: [...AWS_CREDENTIAL_NAMES],
        literalEnv: { FASTMCP_LOG_LEVEL: "ERROR" },
        codexStartupTimeoutSec: 60,
      };
    case "aws_iac":
      return {
        id,
        name: "aws_iac",
        summary: "AWS CDK/IaC patterns, CDK Nag, and CloudFormation (awslabs)",
        command: "uvx",
        args: [`awslabs.aws-iac-mcp-server@${versions["awslabs.aws-iac-mcp-server"]}`],
        envNames: [...AWS_CREDENTIAL_NAMES],
        literalEnv: { FASTMCP_LOG_LEVEL: "ERROR" },
        codexStartupTimeoutSec: 60,
      };
    default:
      return fail(`Unknown MCP server id: ${id}`);
  }
}

// The full plan in deterministic order; every builder returns a fresh object.
export function plannedServers(env = process.env) {
  const selected = new Set([
    ...resolveSelection("GITHUB", env),
    ...resolveSelection("DEV", env),
    ...resolveSelection("ZAI", env),
    ...resolveSelection("AWS", env),
  ]);
  return SERVER_NAMES.filter((id) => selected.has(id)).map((id) => serverById(id));
}
