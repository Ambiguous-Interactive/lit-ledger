import { readdirSync, statSync } from "node:fs";
import { join, resolve } from "node:path";
import { parseSync } from "rolldown/utils";

export const sourceRoot = resolve(__dirname, "..");

const skippedDirectories = new Set([".cache", "build", "dist", "node_modules"]);

export function* listTypeScriptFiles(
  directory: string,
  includeTests = false,
): Generator<string> {
  for (const entry of readdirSync(directory)) {
    const path = join(directory, entry);
    const stat = statSync(path);
    if (stat.isDirectory()) {
      if (
        !skippedDirectories.has(entry) &&
        (includeTests || entry !== "__tests__")
      ) {
        yield* listTypeScriptFiles(path, includeTests);
      }
    } else if (
      stat.isFile() &&
      (entry.endsWith(".ts") || entry.endsWith(".tsx"))
    ) {
      yield path;
    }
  }
}

export function parseSource(filename: string, source: string) {
  const result = parseSync(filename, source);
  if (result.errors.length > 0) {
    throw new Error(
      `Cannot parse ${filename}: ${result.errors.map(({ message }) => message).join("\n")}`,
    );
  }
  return result.program;
}

export function sourceLocation(
  filename: string,
  source: string,
  offset: number,
): string {
  const lines = source.slice(0, offset).split(/\r\n|[\r\n\u2028\u2029]/u);
  return `${filename}:${lines.length}:${(lines.at(-1)?.length ?? 0) + 1}`;
}
