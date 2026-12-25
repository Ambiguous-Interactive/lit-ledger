// MCP client-config writers for the harnesses lit-ledger hydrates: Codex
// (.codex/config.toml, marker-bounded managed blocks), Claude Code (.mcp.json)
// and OpenCode (opencode.json). Every dialect carries credentials by env-var
// NAME only — Codex `env_vars` lists, Claude `${VAR}` / `${VAR:-default}`
// expansion, OpenCode `{env:VAR}` substitution — plus non-secret literal env
// values (log levels). A secret value must never reach these functions, so a
// leak cannot originate here.
import { randomBytes } from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import process from "node:process";

export const MANAGED_BEGIN = (name) => `# >>> lit-ledger mcp ${name} >>>`;
export const MANAGED_END = (name) => `# <<< lit-ledger mcp ${name} <<<`;
const MANAGED_REGION = /^# >>> lit-ledger mcp [a-z0-9_]+ >>>\n(?:.*?\n)?# <<< lit-ledger mcp [a-z0-9_]+ <<<\n?/gmsu;
const CODEX_TOOL_TIMEOUT_SEC = 120;

export const CLIENT_FILES = Object.freeze({
  claude: ({ projectPath }) => path.join(projectPath, ".mcp.json"),
  codex: ({ projectPath }) => path.join(projectPath, ".codex", "config.toml"),
  opencode: ({ projectPath }) => path.join(projectPath, "opencode.json"),
});

function fail(message) {
  throw new Error(message);
}

// ---------- Codex (TOML, marker-bounded managed blocks) ----------

function tomlString(value) {
  return `"${value.replace(/\\/g, "\\\\").replace(/"/g, '\\"')}"`;
}

function tomlInlineTable(values) {
  const entries = Object.entries(values).map(([key, value]) => `${key} = ${tomlString(value)}`);
  return entries.length > 0 ? `{ ${entries.join(", ")} }` : "";
}

export function codexBlock(server) {
  const lines = [`[mcp_servers.${server.name}]`, `command = ${tomlString(server.command)}`];
  if (server.args.length > 0) {
    lines.push(`args = [${server.args.map(tomlString).join(", ")}]`);
  }
  const literal = tomlInlineTable(server.literalEnv ?? {});
  if (literal) lines.push(`env = ${literal}`);
  if ((server.envNames ?? []).length > 0) {
    lines.push(`env_vars = [${server.envNames.map(tomlString).join(", ")}]`);
  }
  lines.push(
    `startup_timeout_sec = ${server.codexStartupTimeoutSec ?? 20}`,
    `tool_timeout_sec = ${CODEX_TOOL_TIMEOUT_SEC}`,
  );
  return `${MANAGED_BEGIN(server.name)}\n${lines.join("\n")}\n${MANAGED_END(server.name)}`;
}

// Managed regions are stripped wholesale and re-appended; anything outside the
// markers (the header comment, operator-owned tables) is preserved verbatim.
// Orphan markers (an END without its BEGIN, or vice versa) are refused instead
// of silently keeping a half-managed region.
export function mergeCodexToml(raw, servers) {
  const stripped = raw.replace(MANAGED_REGION, "");
  const orphanBegin = stripped.match(/^# >>> lit-ledger mcp [a-z0-9_]+ >>>.*$/gmu);
  if (orphanBegin) fail(`Unbalanced managed MCP marker in Codex config: ${orphanBegin[0].trim()}`);
  const orphanEnd = stripped.match(/^# <<< lit-ledger mcp [a-z0-9_]+ <<<.*$/gmu);
  if (orphanEnd) fail(`Unbalanced managed MCP marker in Codex config: ${orphanEnd[0].trim()}`);
  const body = stripped.replace(/^\n+/, "").replace(/\n+$/, "");
  const appended = servers.map((server) => codexBlock(server)).join("\n\n");
  const result = `${body}${body ? "\n\n" : ""}${appended}\n`;
  const begins = [...result.matchAll(/^# >>> lit-ledger mcp [a-z0-9_]+ >>>$/gmu)].length;
  const ends = [...result.matchAll(/^# <<< lit-ledger mcp [a-z0-9_]+ <<<$/gmu)].length;
  if (begins !== servers.length || ends !== servers.length) {
    fail(`Generated Codex config has unbalanced managed markers (${begins} begins, ${ends} ends, ${servers.length} servers)`);
  }
  return result;
}

// ---------- Claude Code (.mcp.json, mcpServers) ----------

export function claudeEntry(server) {
  const env = { ...server.literalEnv };
  for (const name of server.envNames ?? []) {
    const fallback = server.claudeEnvDefaults?.[name];
    env[name] = fallback === undefined ? `\${${name}}` : `\${${name}:-${fallback}}`;
  }
  return { type: "stdio", command: server.command, args: [...server.args], env };
}

// ---------- OpenCode (opencode.json, mcp.servers) ----------

export function opencodeEntry(server) {
  const skip = new Set(server.opencodeSkipEnvNames ?? []);
  const environment = { ...server.literalEnv };
  for (const name of server.envNames ?? []) {
    if (!skip.has(name)) environment[name] = `{env:${name}}`;
  }
  const entry = { type: "local", command: [server.command, ...server.args], enabled: true };
  if (Object.keys(environment).length > 0) entry.environment = environment;
  entry.timeout = 120000;
  return entry;
}

// ---------- Shared JSON merge + transactional writes ----------

function readJsonObject(filePath) {
  if (!fs.existsSync(filePath) || !fs.readFileSync(filePath, "utf8").trim()) return {};
  let parsed;
  try {
    parsed = JSON.parse(fs.readFileSync(filePath, "utf8"));
  } catch (error) {
    fail(`Invalid JSON in ${filePath}: ${error.message}`);
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    fail(`Expected a JSON object in ${filePath}`);
  }
  return parsed;
}

function mergeJsonCollection(filePath, collection, entries) {
  const document = readJsonObject(filePath);
  let target = document[collection];
  if (target === undefined) target = {};
  if (!target || typeof target !== "object" || Array.isArray(target)) {
    fail(`Expected ${collection} to be an object in ${filePath}`);
  }
  const servers = { ...target };
  for (const [name, value] of entries) servers[name] = value;
  document[collection] = servers;
  return document;
}

const OPENCODE_SCHEMA = "https://opencode.ai/config.json";

// The OpenCode document nests servers under `mcp.servers` (current schema
// shape); `$schema` is defaulted so a fresh checkout still validates.
function opencodeDocument(projectPath, servers) {
  const filePath = CLIENT_FILES.opencode({ projectPath });
  const document = readJsonObject(filePath);
  const serversByName = Object.fromEntries(servers.map((server) => [server.name, opencodeEntry(server)]));
  const mcp = { ...(document.mcp ?? {}) };
  mcp.servers = { ...(mcp.servers ?? {}), ...serversByName };
  const result = { ...(document.$schema ? document : { $schema: OPENCODE_SCHEMA }), mcp };
  if (!result.$schema) result.$schema = OPENCODE_SCHEMA;
  return [filePath, `${JSON.stringify(result, null, 2)}\n`];
}

function claudeDocument(projectPath, servers) {
  const filePath = CLIENT_FILES.claude({ projectPath });
  const entries = servers.map((server) => [server.name, claudeEntry(server)]);
  return [filePath, `${JSON.stringify(mergeJsonCollection(filePath, "mcpServers", entries), null, 2)}\n`];
}

function stageFile(filePath, content) {
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  const temporary = `${filePath}.${process.pid}.${randomBytes(8).toString("hex")}.tmp`;
  fs.writeFileSync(temporary, content, { encoding: "utf8", mode: 0o644, flag: "wx" });
  return temporary;
}

export function atomicWrite(filePath, content) {
  const temporary = stageFile(filePath, content);
  try {
    fs.renameSync(temporary, filePath);
  } finally {
    fs.rmSync(temporary, { force: true });
  }
}

// Build the full [file, content] write set for the planned servers. Every
// managed name is rewritten in place on each run, so a server that left the
// catalog disappears and a retired spelling can be purged via removeNames.
export function clientWrites(servers, { projectPath } = {}) {
  if (!projectPath) fail("A project path is required to write MCP client configuration");
  const codexPath = CLIENT_FILES.codex({ projectPath });
  const codexRaw = fs.existsSync(codexPath) ? fs.readFileSync(codexPath, "utf8") : "";
  return [
    claudeDocument(projectPath, servers),
    [codexPath, mergeCodexToml(codexRaw, servers)],
    opencodeDocument(projectPath, servers),
  ];
}

export function writeClients(servers, options = {}) {
  const writes = clientWrites(servers, options);
  const changed = writes.filter(([filePath, content]) => {
    return !fs.existsSync(filePath) || fs.readFileSync(filePath, "utf8") !== content;
  });
  const staged = changed.map(([filePath, content]) => ({
    filePath,
    content,
    temporary: stageFile(filePath, content),
    existed: fs.existsSync(filePath),
    original: fs.existsSync(filePath) ? fs.readFileSync(filePath, "utf8") : undefined,
  }));
  const committed = [];
  try {
    for (const item of staged) {
      fs.renameSync(item.temporary, item.filePath);
      committed.push(item);
    }
  } catch (error) {
    for (const item of committed.reverse()) {
      if (item.existed) atomicWrite(item.filePath, item.original);
      else fs.rmSync(item.filePath, { force: true });
    }
    throw error;
  } finally {
    for (const item of staged) fs.rmSync(item.temporary, { force: true });
  }
  return writes.map(([filePath]) => filePath);
}
