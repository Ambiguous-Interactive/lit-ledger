// Resolve the native compiler explicitly because the TypeScript package
// used by web ESLint and Expo also provides a tsc executable.
await import(
  new URL("bin/tsc", import.meta.resolve("typescript-cli/package.json"))
);
