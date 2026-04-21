// Barrel export for the filesystem component module. Downstream consumers
// (primarily Workstream E pages) should import from `@/components/filesystem`
// rather than reaching into individual files; that gives this module the
// freedom to reorganize internals without breaking callers.

export { DirectoryBrowser } from "./DirectoryBrowser";
export type { DirectoryBrowserProps } from "./DirectoryBrowser";

export { PathInputWithBrowser } from "./PathInputWithBrowser";
export type { PathInputWithBrowserProps } from "./PathInputWithBrowser";

export type { FSEntry, RootEntry, BrowseResponse } from "@/lib/fs-api";
export type { PurposeHint } from "./utils";
