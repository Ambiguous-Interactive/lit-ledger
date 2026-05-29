import { realpathSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";

const canonicalPath = (path) => {
  const resolved = resolve(path);
  try {
    return realpathSync.native(resolved);
  } catch {
    return resolved;
  }
};

export const isMainModule = (metaUrl, argv = process.argv) => {
  const entrypoint = argv[1];
  return (
    Boolean(entrypoint) &&
    canonicalPath(entrypoint) === canonicalPath(fileURLToPath(metaUrl))
  );
};
