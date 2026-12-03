import fs from "node:fs";
import path from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

import { cliArgs } from "../../scripts/lib/cli-argv.mjs";

const defaultReportPath = fileURLToPath(
  new URL("../peer-deps-report.json", import.meta.url),
);
const reportPath = path.resolve(
  process.cwd(),
  process.env.PEER_DEPS_REPORT_PATH ?? defaultReportPath,
);

const args = [
  "ls",
  "--all",
  "--json",
  "--long=false",
  "--omit=optional",
  "--package-lock-only=false",
  "--global=false",
  "--depth=Infinity",
  "--link=false",
];
const env = { ...process.env };
const fullWorkspaceScope = cliArgs().includes("--workspaces");
if (fullWorkspaceScope) {
  args.push("--workspaces=null", "--include=dev");
  for (const name of Object.keys(env)) {
    if (name.toLowerCase() === "npm_config_workspace") {
      delete env[name];
    }
  }
}

let command = "npm";
const prefix = [];
if (env.npm_execpath) {
  command = process.execPath;
  prefix.push(env.npm_execpath);
} else if (process.platform === "win32") {
  command = "cmd.exe";
  prefix.push("/d", "/c", "npm");
}

function runNpm(npmArgs) {
  const result = spawnSync(command, [...prefix, ...npmArgs], {
    encoding: "utf8",
    env,
  });
  if (result.error) {
    throw result.error;
  }
  return result;
}

// npm config refuses to run when a workspace is selected through an npmrc.
const workspaceConfig = fullWorkspaceScope
  ? runNpm([
      "config",
      "get",
      "workspace",
      "--global=false",
      "--workspaces=null",
    ])
  : null;
const incompleteScope =
  workspaceConfig &&
  (workspaceConfig.status !== 0 || Boolean(workspaceConfig.stdout?.trim()));
const result = runNpm(args);
const rawStdout = result.stdout ?? "";
const rawStderr = `${incompleteScope ? (workspaceConfig.stderr ?? "") : ""}${result.stderr ?? ""}`;
const status = result.status ?? 1;

let tree;
try {
  tree = JSON.parse(rawStdout || "{}");
} catch (error) {
  console.error("dependency guard failed: unable to parse npm ls JSON output");
  if (rawStdout) {
    process.stdout.write(rawStdout);
  }
  if (rawStderr) {
    process.stderr.write(rawStderr);
  }
  throw error;
}

const missing = new Set();
const invalid = new Set();
const extraneous = new Set();

if (incompleteScope) {
  missing.add(
    "missing: full workspace coverage (check npm's workspace setting)",
  );
}

function addProblem(rawProblem) {
  const problem = String(rawProblem || "").trim();
  if (!problem) {
    return;
  }
  if (problem.startsWith("missing:")) {
    missing.add(problem);
    return;
  }
  if (problem.startsWith("invalid:")) {
    invalid.add(problem);
    return;
  }
  if (problem.startsWith("extraneous:")) {
    extraneous.add(problem);
  }
}

function visit(node, chain) {
  if (!node || typeof node !== "object") {
    return;
  }
  const deps = node.dependencies;
  if (!deps || typeof deps !== "object") {
    return;
  }

  for (const [name, dep] of Object.entries(deps)) {
    const location = `${chain} > ${name}`;
    if (dep?.missing) {
      missing.add(`missing: ${location}`);
    }
    if (dep?.invalid) {
      invalid.add(`invalid: ${location}`);
    }
    if (dep?.extraneous) {
      extraneous.add(`extraneous: ${location}`);
    }
    if (Array.isArray(dep?.problems)) {
      for (const problem of dep.problems) {
        addProblem(problem);
      }
    }
    visit(dep, location);
  }
}

visit(tree, tree.name || "workspace");

if (Array.isArray(tree.problems)) {
  for (const problem of tree.problems) {
    addProblem(problem);
  }
}

const diagnostics = {
  npmLsExitCode: status,
  counts: {
    missing: missing.size,
    invalid: invalid.size,
    extraneous: extraneous.size,
  },
  missing: Array.from(missing).sort(),
  invalid: Array.from(invalid).sort(),
  extraneous: Array.from(extraneous).sort(),
  npmProblems: Array.isArray(tree.problems) ? tree.problems : [],
  stderr: rawStderr.trim(),
};

fs.mkdirSync(path.dirname(reportPath), { recursive: true });
fs.writeFileSync(
  reportPath,
  `${JSON.stringify(diagnostics, null, 2)}\n`,
  "utf8",
);

const hasFatal = missing.size > 0 || invalid.size > 0;
const hasOnlyExtraneous = !hasFatal && status !== 0 && extraneous.size > 0;

console.log(
  `peer dependency diagnostics: missing=${missing.size} invalid=${invalid.size} extraneous=${extraneous.size} npm_ls_exit=${status} report=${reportPath}`,
);

if (hasFatal) {
  if (missing.size > 0) {
    console.error("Missing dependencies:");
    for (const item of Array.from(missing).slice(0, 50)) {
      console.error(`  - ${item}`);
    }
  }
  if (invalid.size > 0) {
    console.error("Invalid dependencies:");
    for (const item of Array.from(invalid).slice(0, 50)) {
      console.error(`  - ${item}`);
    }
  }
  process.exit(1);
}

if (hasOnlyExtraneous) {
  console.warn("npm reported extraneous packages only; treating as non-fatal.");
  process.exit(0);
}

if (status !== 0) {
  console.error(
    "npm ls returned a non-zero exit code without classified missing/invalid issues.",
  );
  if (rawStderr) {
    process.stderr.write(rawStderr);
  }
  process.exit(status);
}

process.exit(0);
