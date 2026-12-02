// Resolve the native compiler explicitly because the JavaScript API package
// used by ESLint and source-analysis tests also provides a tsc executable.
await import(
  new URL("bin/tsc", import.meta.resolve("typescript-cli/package.json"))
);
