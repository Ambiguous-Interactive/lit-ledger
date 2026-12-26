#!/usr/bin/env node
// Report and enforce MCP tool version currency.
//
// Compares every pin in scripts/mcp/versions.json against the live registries
// (npm, PyPI, GitHub releases) and against the versions hard-pinned in the
// devcontainer installers (.devcontainer/install-github-mcp.sh and
// .devcontainer/install-uv.sh) — the lockstep rule: a pin that moves must
// move everywhere at once.
//
// Network-dependent by design; run manually or from a scheduled workflow:
//   npm run check:mcp-versions
import fs from "node:fs";
import path from "node:path";
import process from "node:process";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(fileURLToPath(new URL("..", import.meta.url)));
const versions = JSON.parse(fs.readFileSync(new URL("./mcp/versions.json", import.meta.url), "utf8"));

const NPM_PACKAGES = ["@playwright/mcp", "@z_ai/mcp-server"];
const PYPI_PACKAGES = ["mcp-server-git", "awslabs.aws-iac-mcp-server", "awslabs.aws-documentation-mcp-server", "awslabs.aws-pricing-mcp-server"];

// AWS CLI v2 tags share the aws/aws-cli tag stream with v1 and are NOT
// published as GitHub Releases, so scan the tag list (newest first) and take
// the newest stable 2.x tag; preview suffixes are excluded.
async function latestAwsCli() {
  const doc = await fetchJson("https://api.github.com/repos/aws/aws-cli/tags?per_page=100");
  const latest = doc.map((tag) => String(tag.name)).find((name) => /^2\.\d+\.\d+$/.test(name));
  if (!latest) throw new Error("no stable 2.x tag in the first page of aws/aws-cli tags");
  return latest;
}

function pinFromInstaller(file) {
  const text = fs.readFileSync(path.join(ROOT, ".devcontainer", file), "utf8");
  const match = /^readonly version=(\S+)$/mu.exec(text);
  if (!match) throw new Error(`${file}: no "readonly version=" pin found`);
  return match[1].replace(/["']/g, "");
}

async function fetchJson(url) {
  const response = await fetch(url, { headers: { "User-Agent": "lit-ledger-mcp-versions" }, signal: AbortSignal.timeout(20_000) });
  if (!response.ok) throw new Error(`${url}: HTTP ${response.status}`);
  return response.json();
}

async function latestFor(name) {
  if (NPM_PACKAGES.includes(name)) {
    const doc = await fetchJson(`https://registry.npmjs.org/${encodeURIComponent(name)}`);
    return doc["dist-tags"].latest;
  }
  if (PYPI_PACKAGES.includes(name)) {
    const doc = await fetchJson(`https://pypi.org/pypi/${encodeURIComponent(name)}/json`);
    return doc.info.version;
  }
  if (name === "github-mcp-server") {
    const doc = await fetchJson("https://api.github.com/repos/github/github-mcp-server/releases/latest");
    return String(doc.tag_name).replace(/^v/, "");
  }
  if (name === "uv") {
    const doc = await fetchJson("https://api.github.com/repos/astral-sh/uv/releases/latest");
    return String(doc.tag_name).replace(/^v/, "");
  }
  if (name === "aws-cli") {
    return latestAwsCli();
  }
  throw new Error(`Unknown pin: ${name}`);
}

async function main() {
  const lockstep = {
    "github-mcp-server": pinFromInstaller("install-github-mcp.sh"),
    uv: pinFromInstaller("install-uv.sh"),
    "aws-cli": pinFromInstaller("install-aws-cli.sh"),
  };
  let drift = 0;
  for (const [name, current] of Object.entries(versions)) {
    if (lockstep[name] !== undefined && lockstep[name] !== current) {
      console.log(`${name}: LOCKSTEP BROKEN — versions.json pins ${current} but the devcontainer installer pins ${lockstep[name]}`);
      drift += 1;
      continue;
    }
    let latest;
    try {
      latest = await latestFor(name);
    } catch (error) {
      // A lookup that cannot complete is not a clean bill of health: count
      // it so a timeout or HTTP 429 fails the run instead of silently
      // certifying a pin nobody checked.
      console.log(`${name}: registry lookup failed (${error.message}); pin ${current} is UNVERIFIED`);
      drift += 1;
      continue;
    }
    if (latest !== current) {
      console.log(`${name}: ${current} -> ${latest} available (update scripts/mcp/versions.json${lockstep[name] !== undefined ? " and the devcontainer installer" : ""})`);
      drift += 1;
    } else {
      console.log(`${name}: ${current} is current`);
    }
  }
  if (drift > 0) {
    console.log(`${drift} pin(s) out of date or out of lockstep.`);
    process.exitCode = 1;
  }
}

main().catch((error) => {
  console.error(`check-mcp-versions: ${error.message}`);
  process.exitCode = 1;
});
