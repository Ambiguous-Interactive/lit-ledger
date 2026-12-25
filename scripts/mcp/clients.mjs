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
const MANAGED_BEGIN_LINE = /^# >>> lit-ledger mcp ([a-z0-9_]+) >>>$/u;
const MANAGED_END_LINE = /^# <<< lit-ledger mcp ([a-z0-9_]+) <<<$/u;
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

// Pair managed markers line by line so a region is only removed when its END
// belongs to the open BEGIN — a lost END can never swallow a later block, and
// mismatched, nested, or unterminated regions are refused outright.
function stripManagedRegions(raw) {
  const lines = raw.replace(/\r\n/g, "\n").split("\n");
  const kept = [];
  const open = [];
  for (const line of lines) {
    const begin = MANAGED_BEGIN_LINE.exec(line);
    const end = MANAGED_END_LINE.exec(line);
    if (begin) {
      if (open.length > 0) {
        fail(`Nested managed MCP region in Codex config: "${begin[1]}" opens inside "${open[open.length - 1]}"`);
      }
      open.push(begin[1]);
      continue;
    }
    if (end) {
      const current = open.pop();
      if (current === undefined) {
        fail(`Unbalanced managed MCP marker in Codex config: END "${end[1]}" has no BEGIN`);
      }
      if (current !== end[1]) {
        fail(`Mismatched managed MCP markers in Codex config: BEGIN "${current}" closed by END "${end[1]}"`);
      }
      continue;
    }
    if (open.length === 0) kept.push(line);
  }
  if (open.length > 0) {
    fail(`Unterminated managed MCP region in Codex config: BEGIN "${open[open.length - 1]}" has no END`);
  }
  return kept;
}

const MANAGED_TABLE_LINE = /^\[mcp_servers\."?([A-Za-z0-9_-]+)"?\]$/u;

// Managed regions are stripped wholesale and re-appended; anything outside the
// markers (the header comment, operator-owned tables) is preserved verbatim.
// A surviving unmarked table for a name this generator owns would produce a
// duplicate TOML table (invalid), so it is rejected with the fix spelled out.
export function mergeCodexToml(raw, servers, removeNames = []) {
  const managed = new Set([...servers.map((server) => server.name), ...removeNames]);
  const kept = stripManagedRegions(raw);
  for (const line of kept) {
    const table = MANAGED_TABLE_LINE.exec(line.trim());
    if (table && managed.has(table[1])) {
      fail(
        `Codex config has an unmarked [mcp_servers.${table[1]}] table outside the lit-ledger mcp markers; `
          + `delete it or wrap it in "# >>> lit-ledger mcp ${table[1]} >>>" / "# <<< lit-ledger mcp ${table[1]} <<<" markers`,
      );
    }
  }
  const body = kept.join("\n").replace(/^\n+/, "").replace(/\s+$/, "");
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
//
// Entries under `mcp.servers` must match the encoded LocalConfig shape:
// `disabled` (not `enabled`) and no scalar `timeout`, so the minimal valid
// entry is type/command/environment only — anything the harness needs to
// tune lives in machine-local overrides, not in the tracked config.

export function opencodeEntry(server) {
  const skip = new Set(server.opencodeSkipEnvNames ?? []);
  const environment = { ...server.literalEnv };
  for (const name of server.envNames ?? []) {
    if (!skip.has(name)) environment[name] = `{env:${name}}`;
  }
  const entry = { type: "local", command: [server.command, ...server.args] };
  if (Object.keys(environment).length > 0) entry.environment = environment;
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

// Merge the planned servers into a harness's server collection and delete
// every known managed/retired name that the plan does not select — Codex
// regeneration already drops deselected blocks, and the JSON harnesses must
// follow the same selection. Unrelated user-defined servers are preserved.
function mergeJsonCollection(filePath, collection, entries, removeNames) {
  const document = readJsonObject(filePath);
  let target = document[collection];
  if (target === undefined) target = {};
  if (!target || typeof target !== "object" || Array.isArray(target)) {
    fail(`Expected ${collection} to be an object in ${filePath}`);
  }
  const servers = { ...target };
  for (const name of removeNames) delete servers[name];
  for (const [name, value] of entries) servers[name] = value;
  document[collection] = servers;
  return document;
}

const OPENCODE_SCHEMA = "https://opencode.ai/config.json";

// The OpenCode document nests servers under `mcp.servers` (current schema
// shape); `$schema` is defaulted so a fresh checkout still validates. The
// document is always spread whole, so unrelated settings (model, providers,
// ...) survive a configure run untouched.
function opencodeDocument(projectPath, servers, removeNames) {
  const filePath = CLIENT_FILES.opencode({ projectPath });
  const document = readJsonObject(filePath);
  const serversByName = Object.fromEntries(servers.map((server) => [server.name, opencodeEntry(server)]));
  const mcp = { ...(document.mcp ?? {}) };
  mcp.servers = { ...(mcp.servers ?? {}), ...serversByName };
  for (const name of removeNames) {
    if (mcp.servers) delete mcp.servers[name];
  }
  const result = { ...document, mcp };
  if (!result.$schema) result.$schema = OPENCODE_SCHEMA;
  return [filePath, `${JSON.stringify(result, null, 2)}\n`];
}

function claudeDocument(projectPath, servers, removeNames) {
  const filePath = CLIENT_FILES.claude({ projectPath });
  const entries = servers.map((server) => [server.name, claudeEntry(server)]);
  return [filePath, `${JSON.stringify(mergeJsonCollection(filePath, "mcpServers", entries, removeNames), null, 2)}\n`];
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

// Build the full [file, content] write set for the planned servers.
// `removeNames` must carry every catalog/retired name the plan does NOT
// select, so deselected servers vanish from all three harnesses alike.
export function clientWrites(servers, { projectPath, removeNames = [] } = {}) {
  if (!projectPath) fail("A project path is required to write MCP client configuration");
  const codexPath = CLIENT_FILES.codex({ projectPath });
  const codexRaw = fs.existsSync(codexPath) ? fs.readFileSync(codexPath, "utf8") : "";
  return [
    claudeDocument(projectPath, servers, removeNames),
    [codexPath, mergeCodexToml(codexRaw, servers, removeNames)],
    opencodeDocument(projectPath, servers, removeNames),
  ];
}

// Every write is staged to a temporary file first, then committed by rename;
// a failure part-way rolls back the committed files and removes every
// temporary — including ones staged by the failing call itself.
export function writeClients(servers, options = {}) {
  const writes = clientWrites(servers, options);
  const changed = writes.filter(([filePath, content]) => {
    return !fs.existsSync(filePath) || fs.readFileSync(filePath, "utf8") !== content;
  });
  const staged = [];
  const committed = [];
  try {
    for (const [filePath, content] of changed) {
      staged.push({
        filePath,
        temporary: stageFile(filePath, content),
        existed: fs.existsSync(filePath),
        original: fs.existsSync(filePath) ? fs.readFileSync(filePath, "utf8") : undefined,
      });
    }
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
  // Only the files that actually changed — "Updated:" output stays truthful
  // and a no-op configure reports nothing.
  return committed.map((item) => item.filePath);
}
