#!/usr/bin/env node
// Unit and contract tests for the MCP hydration layer. Everything here runs
// offline against fixtures; no .env.local is read and no network is touched.
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import process from "node:process";
import { test } from "node:test";

import {
  claudeEntry,
  clientWrites,
  codexBlock,
  MANAGED_BEGIN,
  MANAGED_END,
  mergeCodexToml,
  opencodeEntry,
  writeClients,
} from "./clients.mjs";
import {
  plannedServers,
  RETIRED_SERVER_NAMES,
  resolveSelection,
  SELECTOR_GROUPS,
  serverById,
  SERVER_NAMES,
  VERSIONS,
} from "./servers.mjs";

// A fake credential with realistic shape. The tests assert this string never
// reaches any generated config — the leak invariant of the whole layer.
const FAKE_KEY = "fake-key-abcdef0123456789";

function tempProject() {
  return fs.mkdtempSync(path.join(os.tmpdir(), "lit-ledger-mcp-test-"));
}

test("versions pins are present for every packaged server", () => {
  for (const name of [
    "github-mcp-server",
    "uv",
    "@playwright/mcp",
    "@z_ai/mcp-server",
    "mcp-server-git",
    "awslabs.aws-iac-mcp-server",
    "awslabs.aws-documentation-mcp-server",
    "awslabs.aws-pricing-mcp-server",
  ]) {
    assert.match(VERSIONS[name], /^\d/, `${name} must have a concrete pin`);
  }
});

test("selection defaults to every server in each group", () => {
  for (const [group, spec] of Object.entries(SELECTOR_GROUPS)) {
    assert.deepEqual(resolveSelection(group, {}), [...spec.ids]);
    assert.deepEqual(resolveSelection(group, { [spec.env]: "all" }), [...spec.ids]);
    assert.deepEqual(resolveSelection(group, { [spec.env]: "none" }), []);
  }
});

test("selection accepts subsets and rejects unknown ids", () => {
  assert.deepEqual(
    resolveSelection("DEV", { DEV_MCP_SERVERS: "git" }),
    ["git"],
  );
  assert.deepEqual(
    resolveSelection("AWS", { AWS_MCP_SERVERS: "aws_docs, aws_pricing" }),
    ["aws_docs", "aws_pricing"],
  );
  assert.throws(() => resolveSelection("DEV", { DEV_MCP_SERVERS: "godot" }), /Unknown DEV_MCP_SERVERS entry/);
  assert.throws(() => resolveSelection("NOPE", {}), /Unknown MCP selector group/);
});

test("planned servers follow the catalog order and are fresh objects", () => {
  const servers = plannedServers({});
  assert.deepEqual(servers.map((server) => server.name), [...SERVER_NAMES]);
  assert.notEqual(servers[0], serverById("github"));
});

test("selection env vars prune the plan", () => {
  const servers = plannedServers({ DEV_MCP_SERVERS: "none", AWS_MCP_SERVERS: "aws_docs" });
  assert.deepEqual(servers.map((server) => server.name), ["github", "zai_vision", "aws_docs"]);
});

test("claude entries reference credentials by ${VAR} name with defaults where defined", () => {
  const entry = claudeEntry(serverById("zai_vision"));
  assert.equal(entry.env.Z_AI_API_KEY, "${Z_AI_API_KEY}");
  assert.equal(entry.env.Z_AI_MODE, "${Z_AI_MODE:-ZAI}");
  assert.equal(entry.command, "npx");
  assert.equal(entry.type, "stdio");
  const github = claudeEntry(serverById("github"));
  assert.equal(github.env.GITHUB_PERSONAL_ACCESS_TOKEN, "${GITHUB_PERSONAL_ACCESS_TOKEN}");
});

test("claude entries carry literal env values but never secret values", () => {
  const entry = claudeEntry(serverById("aws_pricing"));
  assert.equal(entry.env.FASTMCP_LOG_LEVEL, "ERROR");
  assert.ok(!(entry.env.Z_AI_API_KEY === FAKE_KEY));
});

test("opencode entries match the mcp.servers encoded schema", () => {
  const entry = opencodeEntry(serverById("zai_vision"));
  assert.equal(entry.type, "local");
  assert.deepEqual(entry.command.slice(0, 2), ["npx", "-y"]);
  assert.equal(entry.environment.Z_AI_API_KEY, "{env:Z_AI_API_KEY}");
  assert.ok(!("Z_AI_MODE" in entry.environment), "an empty {env:Z_AI_MODE} would shadow an inherited value");
  assert.ok(!("enabled" in entry), "the encoded mcp.servers schema has no enabled key (only disabled)");
  assert.ok(!("timeout" in entry), "the encoded mcp.servers schema has no scalar timeout");
  const docs = opencodeEntry(serverById("aws_docs"));
  assert.deepEqual(docs.environment, { FASTMCP_LOG_LEVEL: "ERROR" });
});

test("codex blocks keep the contract-pinned github shape inside managed markers", () => {
  const block = codexBlock(serverById("github"));
  assert.ok(block.startsWith(`${MANAGED_BEGIN("github")}\n`));
  assert.ok(block.endsWith(`${MANAGED_END("github")}`));
  assert.match(block, /^\[mcp_servers\.github\]$/m);
  assert.match(block, /^command = "github-mcp-server"$/m);
  assert.match(block, /^args = \["stdio", "--toolsets", "default,actions"\]$/m);
  assert.match(block, /^env_vars = \["GITHUB_PERSONAL_ACCESS_TOKEN"\]$/m);
});

test("codex blocks list credential names only, never values", () => {
  const block = codexBlock(serverById("zai_vision"));
  assert.match(block, /^env_vars = \["Z_AI_API_KEY", "Z_AI_MODE"\]$/m);
  assert.ok(!block.includes(FAKE_KEY));
});

test("codex merge is idempotent and preserves foreign content", () => {
  const header = "# Managed MCP config — regenerated by scripts/mcp/configure.mjs.\n";
  const foreign = "[profile.testing]\nmodel = \"gpt-6.1\"\n";
  const servers = plannedServers({});
  const once = mergeCodexToml(`${header}\n${foreign}\n`, servers);
  const twice = mergeCodexToml(once, servers);
  assert.equal(once, twice);
  assert.ok(once.startsWith(header));
  assert.ok(once.includes(foreign));
  assert.equal([...once.matchAll(/# >>> lit-ledger mcp /gu)].length, servers.length);
});

test("codex merge strips stale managed regions and refuses broken markers", () => {
  const stale = `${MANAGED_BEGIN("removed_server")}\n[mcp_servers.removed_server]\ncommand = "gone"\n${MANAGED_END("removed_server")}\n\n`;
  const merged = mergeCodexToml(stale, [serverById("github")]);
  assert.ok(!merged.includes("removed_server"));
  assert.throws(
    () => mergeCodexToml(`${MANAGED_END("github")}\n`, [serverById("github")]),
    /Unbalanced managed MCP marker/,
  );
  assert.throws(
    () => mergeCodexToml(`${MANAGED_BEGIN("github")}\n`, [serverById("github")]),
    /Unterminated managed MCP region/,
  );
});

test("codex merge refuses mismatched and nested marker pairs", () => {
  // A lost END must not let a BEGIN swallow the next block.
  const mismatched = [
    MANAGED_BEGIN("github"),
    "[mcp_servers.github]",
    'command = "github-mcp-server"',
    MANAGED_END("git"),
    MANAGED_BEGIN("git"),
    "[mcp_servers.git]",
    MANAGED_END("git"),
    "",
  ].join("\n");
  assert.throws(() => mergeCodexToml(mismatched, [serverById("github")]), /Mismatched managed MCP markers/);
  const nested = [
    MANAGED_BEGIN("github"),
    MANAGED_BEGIN("git"),
    MANAGED_END("git"),
    MANAGED_END("github"),
    "",
  ].join("\n");
  assert.throws(() => mergeCodexToml(nested, [serverById("github")]), /Nested managed MCP region/);
});

test("codex merge rejects unmarked tables for managed names", () => {
  const foreign = "# user header\n\n[mcp_servers.github]\ncommand = \"github-mcp-server\"\n\n[other]\nkey = \"value\"\n";
  assert.throws(
    () => mergeCodexToml(foreign, [serverById("github")]),
    /unmarked \[mcp_servers\.github\] table/,
  );
  // Unrelated tables are not managed names and stay fine.
  const unrelated = "[other]\nkey = \"value\"\n";
  const merged = mergeCodexToml(unrelated, [serverById("github")]);
  assert.ok(merged.includes('[other]'));
  assert.ok(merged.includes('[mcp_servers.github]'));
});

test("json writers drop deselected and retired servers but keep user entries", () => {
  const project = tempProject();
  try {
    writeClients(plannedServers({}), { projectPath: project });
    const subset = plannedServers({ DEV_MCP_SERVERS: "none", AWS_MCP_SERVERS: "none" });
    const plannedNames = new Set(subset.map((server) => server.name));
    const removeNames = [...SERVER_NAMES, ...RETIRED_SERVER_NAMES].filter((name) => !plannedNames.has(name));
    writeClients(subset, { projectPath: project, removeNames });
    const claudeDoc = JSON.parse(fs.readFileSync(path.join(project, ".mcp.json"), "utf8"));
    assert.ok(claudeDoc.mcpServers.github, "selected servers stay");
    assert.ok(!("git" in claudeDoc.mcpServers), "deselected servers are removed from claude config");
    assert.ok(!("playwright" in claudeDoc.mcpServers), "deselected servers are removed from claude config");
    assert.ok(!("aws_iac" in claudeDoc.mcpServers), "deselected servers are removed from claude config");
    const opencodeDoc = JSON.parse(fs.readFileSync(path.join(project, "opencode.json"), "utf8"));
    assert.ok(opencodeDoc.mcp.servers.github, "selected servers stay");
    assert.ok(!("git" in opencodeDoc.mcp.servers), "deselected servers are removed from opencode config");
    // A user-defined server survives both the merge and the removal pass.
    claudeDoc.mcpServers.my_own_tool = { type: "stdio", command: "echo" };
    fs.writeFileSync(path.join(project, ".mcp.json"), `${JSON.stringify(claudeDoc, null, 2)}\n`);
    writeClients(subset, { projectPath: project, removeNames });
    const after = JSON.parse(fs.readFileSync(path.join(project, ".mcp.json"), "utf8"));
    assert.ok(after.mcpServers.my_own_tool, "user-defined servers survive");
  } finally {
    fs.rmSync(project, { recursive: true, force: true });
  }
});

test("clientWrites generates parseable configs with no secret values", () => {
  const project = tempProject();
  try {
    const writes = clientWrites(plannedServers({}), { projectPath: project });
    for (const [file, content] of writes) {
      assert.ok(!content.includes(FAKE_KEY), `${file} must never contain a secret value`);
      if (file.endsWith(".json")) JSON.parse(content);
    }
    const codex = writes.find(([file]) => file.endsWith("config.toml"));
    assert.match(codex[1], /\[mcp_servers\.github\]/);
    const opencode = writes.find(([file]) => file.endsWith("opencode.json"));
    const document = JSON.parse(opencode[1]);
    assert.ok(document.mcp.servers.github);
    assert.equal(document.$schema, "https://opencode.ai/config.json");
    const claude = writes.find(([file]) => file.endsWith(".mcp.json"));
    const claudeDoc = JSON.parse(claude[1]);
    assert.equal(claudeDoc.mcpServers.github.type, "stdio");
  } finally {
    fs.rmSync(project, { recursive: true, force: true });
  }
});

test("writeClients is deterministic and stable across runs", () => {
  const project = tempProject();
  try {
    writeClients(plannedServers({}), { projectPath: project });
    const before = Object.fromEntries(
      ["opencode.json", ".mcp.json", ".codex/config.toml"].map((file) => [
        file,
        fs.readFileSync(path.join(project, file), "utf8"),
      ]),
    );
    const writes = writeClients(plannedServers({}), { projectPath: project });
    for (const file of writes) {
      const relative = path.relative(project, file);
      assert.equal(fs.readFileSync(file, "utf8"), before[relative], `${relative} must be byte-stable`);
    }
  } finally {
    fs.rmSync(project, { recursive: true, force: true });
  }
});

test("clientWrites refuses to run without a project path", () => {
  assert.throws(() => clientWrites(plannedServers({})), /project path is required/);
});

test("check compares against the default plan regardless of local selectors", async () => {
  const project = tempProject();
  const previous = process.env.DEV_MCP_SERVERS;
  process.env.DEV_MCP_SERVERS = "none";
  try {
    writeClients(plannedServers({}), { projectPath: project });
    const { main } = await import("./configure.mjs");
    const code = await main(["check", "--project", project]);
    assert.equal(code, 0, "committed default-plan configs must pass check even when selectors opt out");
  } finally {
    if (previous === undefined) delete process.env.DEV_MCP_SERVERS;
    else process.env.DEV_MCP_SERVERS = previous;
    fs.rmSync(project, { recursive: true, force: true });
  }
});

test("generated configs never embed a secret even when one sits in the environment", () => {
  const project = tempProject();
  try {
    const previous = process.env.Z_AI_API_KEY;
    process.env.Z_AI_API_KEY = FAKE_KEY;
    try {
      const writes = clientWrites(plannedServers({}), { projectPath: project });
      for (const [file, content] of writes) {
        assert.ok(!content.includes(FAKE_KEY), `${file} must never contain a secret value`);
      }
    } finally {
      if (previous === undefined) delete process.env.Z_AI_API_KEY;
      else process.env.Z_AI_API_KEY = previous;
    }
  } finally {
    fs.rmSync(project, { recursive: true, force: true });
  }
});
