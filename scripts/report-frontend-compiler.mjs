import { execFileSync } from "node:child_process";

function runCompiler(...args) {
  return execFileSync(process.execPath, ["scripts/tsc.mjs", ...args], {
    cwd: new URL("../", import.meta.url),
    encoding: "utf8",
    stdio: ["ignore", "pipe", "inherit"],
  });
}

const version = runCompiler("--version").trim();
console.log(`typescript=${version}`);
if (!version.startsWith("Version 7.")) {
  console.error("Expected the native TypeScript 7 compiler");
  process.exit(1);
}

const config = JSON.parse(
  runCompiler("--showConfig", "-p", "web/tsconfig.app.json"),
);
console.log(
  `tsconfig.app.compilerOptions.target=${config.compilerOptions.target}`,
);
console.log(
  `tsconfig.app.compilerOptions.strict=${config.compilerOptions.strict}`,
);
