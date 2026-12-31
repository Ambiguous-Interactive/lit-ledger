#!/usr/bin/env node
import assert from "node:assert/strict";
import {
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import test from "node:test";

import { collectUnusedValueExports } from "./check-mobile-unused-exports.mjs";
import {
  createAuditedModuleResolver,
  probeModulePath,
} from "./lib/mobile-module-resolution.mjs";

test("check-mobile-unused-exports does not load the legacy TypeScript package", () => {
  const source = readFileSync(
    new URL("./check-mobile-unused-exports.mjs", import.meta.url),
    "utf8",
  );
  assert.doesNotMatch(
    source,
    /\bcreateRequire\b|["']typescript["']/,
    "the audit must resolve modules without the legacy typescript package",
  );
});

test("probeModulePath probes TypeScript sources before JavaScript files", () => {
  const table = [
    {
      name: "prefers .ts over .tsx",
      files: ["src/api.ts", "src/api.tsx"],
      specifier: "src/api",
      expected: "src/api.ts",
    },
    {
      name: "prefers .tsx over .d.ts",
      files: ["src/api.tsx", "src/api.d.ts"],
      specifier: "src/api",
      expected: "src/api.tsx",
    },
    {
      name: "resolves a declaration-only module",
      files: ["src/api.d.ts"],
      specifier: "src/api",
      expected: "src/api.d.ts",
    },
    {
      name: "substitutes an explicit .js specifier onto TypeScript sources",
      files: ["src/api.ts"],
      specifier: "src/api.js",
      expected: "src/api.ts",
    },
    {
      name: "prefers the TypeScript substitution over an explicit .js file",
      files: ["src/api.js", "src/api.ts"],
      specifier: "src/api.js",
      expected: "src/api.ts",
    },
    {
      name: "reaches a .jsx file from an explicit .js specifier",
      files: ["src/api.jsx"],
      specifier: "src/api.js",
      expected: "src/api.jsx",
    },
    {
      name: "prefers .mts over an explicit .mjs file",
      files: ["src/api.mjs", "src/api.mts"],
      specifier: "src/api.mjs",
      expected: "src/api.mts",
    },
    {
      name: "does not substitute .mts onto a .ts file",
      files: ["src/api.ts"],
      specifier: "src/api.mts",
      expected: undefined,
    },
    {
      name: "does not probe .mjs, .cjs or .json from an extensionless specifier",
      files: ["src/api.mjs", "src/api.cjs", "src/api.json"],
      specifier: "src/api",
      expected: undefined,
    },
    {
      name: "resolves a directory index",
      files: ["src/auth/index.ts", "src/auth/api.ts"],
      specifier: "src/auth",
      expected: "src/auth/index.ts",
    },
    {
      name: "prefers a file over a directory index",
      files: ["src/auth.ts", "src/auth/index.ts"],
      specifier: "src/auth",
      expected: "src/auth.ts",
    },
    {
      name: "reports unresolved specifiers as undefined",
      files: [],
      specifier: "src/missing",
      expected: undefined,
    },
  ];
  for (const { name, files, specifier, expected } of table) {
    const repoRoot = mkdtempSync(join(tmpdir(), "mobile-module-resolution-"));
    try {
      for (const file of files) {
        writeProjectFile(repoRoot, file, "export const value = 1;\n");
      }
      assert.equal(
        probeModulePath(join(repoRoot, specifier)),
        expected ? join(repoRoot, expected) : undefined,
        name,
      );
    } finally {
      rmSync(repoRoot, { recursive: true, force: true });
    }
  }
});

test("createAuditedModuleResolver leaves bare specifiers to the checker and honors alias precedence", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-module-resolution-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/tsconfig.json",
      JSON.stringify({
        compilerOptions: {
          baseUrl: ".",
          paths: {
            "@src/*": ["src/*"],
            "@src/auth/*": ["src/auth/*"],
          },
        },
      }),
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/api.ts",
      "export const value = 1;\n",
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      "export const value = 1;\n",
    );
    const resolve = createAuditedModuleResolver(repoRoot);
    assert.equal(
      resolve(join(repoRoot, "apps/mobile/app/index.ts"), "@src/auth/api"),
      join(repoRoot, "apps/mobile/src/auth/api.ts"),
    );
    assert.equal(resolve("ignored-importer", "react-native"), undefined);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("a trailing slash and dot specifiers name directories directly", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-module-resolution-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth.ts",
      "export const value = 1;\n",
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      "export const value = 1;\n",
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/index.ts",
      "export const value = 1;\n",
    );
    const resolve = createAuditedModuleResolver(repoRoot);
    const importer = join(repoRoot, "apps/mobile/app/index.ts");
    assert.equal(
      resolve(importer, "../src/auth/"),
      join(repoRoot, "apps/mobile/src/auth/index.ts"),
    );
    assert.equal(
      resolve(importer, "../src/auth"),
      join(repoRoot, "apps/mobile/src/auth.ts"),
    );
    assert.equal(
      resolve(join(repoRoot, "apps/mobile/src/auth/index.ts"), "."),
      join(repoRoot, "apps/mobile/src/auth/index.ts"),
    );
    assert.equal(
      resolve(join(repoRoot, "apps/mobile/app/index.ts"), ".."),
      join(repoRoot, "apps/mobile/index.ts"),
    );
    assert.equal(
      resolve(join(repoRoot, "apps/mobile/app/index.ts"), "../src/missing/"),
      undefined,
    );
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("createAuditedModuleResolver selects one alias pattern without falling through", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-module-resolution-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/tsconfig.json",
      JSON.stringify({
        compilerOptions: {
          baseUrl: ".",
          paths: {
            "@app/*": ["broad/*"],
            "@app/admin/*": ["missing/*"],
          },
        },
      }),
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/broad/target.ts",
      "export const value = 1;\n",
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/broad/other.ts",
      "export const value = 1;\n",
    );
    const resolve = createAuditedModuleResolver(repoRoot);
    assert.equal(
      resolve(join(repoRoot, "apps/mobile/app/index.ts"), "@app/admin/target"),
      undefined,
    );
    assert.equal(
      resolve(join(repoRoot, "apps/mobile/app/index.ts"), "@app/other"),
      join(repoRoot, "apps/mobile/broad/other.ts"),
    );
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("createAuditedModuleResolver checks exact alias keys before wildcard keys", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-module-resolution-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/tsconfig.json",
      JSON.stringify({
        compilerOptions: {
          baseUrl: ".",
          paths: {
            "@api*": ["wild/*"],
            "@api": ["exact.ts"],
          },
        },
      }),
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/wild/anything.ts",
      "export const value = 1;\n",
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/exact.ts",
      "export const value = 1;\n",
    );
    const resolve = createAuditedModuleResolver(repoRoot);
    assert.equal(
      resolve(join(repoRoot, "apps/mobile/app/index.ts"), "@api"),
      join(repoRoot, "apps/mobile/exact.ts"),
    );
    assert.equal(
      resolve(join(repoRoot, "apps/mobile/app/index.ts"), "@apianything"),
      join(repoRoot, "apps/mobile/wild/anything.ts"),
    );
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("createAuditedModuleResolver merges extends entries and retries .json paths", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-module-resolution-"));
  try {
    writeProjectFile(
      repoRoot,
      "configs/first.json",
      JSON.stringify({
        compilerOptions: { paths: { "@p/*": ["first/*"] } },
      }),
    );
    writeProjectFile(
      repoRoot,
      "configs/second.json",
      JSON.stringify({
        compilerOptions: {
          paths: { "@p/*": ["second/*"], "@q/*": ["q/*"] },
        },
      }),
    );
    writeProjectFile(
      repoRoot,
      "configs/first/t.ts",
      "export const value = 1;\n",
    );
    writeProjectFile(
      repoRoot,
      "configs/second/t.ts",
      "export const value = 1;\n",
    );
    writeProjectFile(repoRoot, "configs/q/t.ts", "export const value = 1;\n");
    writeProjectFile(
      repoRoot,
      "apps/mobile/tsconfig.json",
      JSON.stringify({
        extends: ["../../configs/first.json", "../../configs/second"],
      }),
    );
    const resolve = createAuditedModuleResolver(repoRoot);
    const importer = join(repoRoot, "apps/mobile/app/index.ts");
    assert.equal(
      resolve(importer, "@p/t"),
      join(repoRoot, "configs/second/t.ts"),
    );
    assert.equal(resolve(importer, "@q/t"), join(repoRoot, "configs/q/t.ts"));
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("createAuditedModuleResolver clears inherited aliases and survives a broken config", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-module-resolution-"));
  try {
    writeProjectFile(
      repoRoot,
      "configs/aliases.json",
      JSON.stringify({
        compilerOptions: { paths: { "@old/*": ["src/old/*"] } },
      }),
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/old/api.ts",
      "export const value = 1;\n",
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/tsconfig.json",
      JSON.stringify({
        extends: "../../configs/aliases.json",
        compilerOptions: { paths: {} },
      }),
    );
    const withClearedAliases = createAuditedModuleResolver(repoRoot);
    assert.equal(
      withClearedAliases(
        join(repoRoot, "apps/mobile/app/index.ts"),
        "@old/api",
      ),
      undefined,
    );
    writeProjectFile(repoRoot, "apps/mobile/tsconfig.json", "{ not json");
    const withBrokenConfig = createAuditedModuleResolver(repoRoot);
    assert.equal(
      withBrokenConfig(join(repoRoot, "apps/mobile/app/index.ts"), "@old/api"),
      undefined,
    );
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports reports exported values with no importing call site", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
        export function deadRequest(): string { return "dead"; }
        export type Payload = { value: string };
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { usedRequest } from "../src/auth/api";
        usedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "deadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports does not count type-only imports as value usage", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export const runtimeValue = "value";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import type { runtimeValue } from "../src/auth/api";
        type RuntimeValue = typeof runtimeValue;
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "runtimeValue" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports ignores mobile source tests as import sites", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function deadRequest(): string { return "dead"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.test.ts",
      `
        import { deadRequest } from "./api";

        deadRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "deadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports does not count unused named imports as value usage", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function deadRequest(): string { return "dead"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { deadRequest } from "../src/auth/api";

        export const screen = "home";
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "deadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports does not count shadowed named imports as value usage", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function deadRequest(): string { return "dead"; }
        export function usedRequest(): string { return "used"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { deadRequest, usedRequest } from "../src/auth/api";

        function invokeShadow(deadRequest) {
          return deadRequest();
        }

        usedRequest();
        void invokeShadow;
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "deadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports counts named imports used as class bases", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export class Dead {}
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { Dead } from "../src/auth/api";

        class Example extends Dead {}

        void Example;
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports keeps class base type arguments type-only", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export class Dead<T = unknown> {}
        export class TypeArg {}
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { Dead, TypeArg } from "../src/auth/api";

        class Example extends Dead<TypeArg> {}

        void Example;
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "TypeArg" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports only counts real named import references", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export const objectKey = "object";
        export const propertyName = "property";
        export const jsxAttr = "jsx";
        export const labelName = "label";
        export const memberName = "member";
        export const NamedClass = "class";
        export const destructureKey = "destructure";
        export const shorthandUsed = "shorthand";
        export function callUsed(): string { return "call"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import {
          objectKey,
          propertyName,
          jsxAttr,
          labelName,
          memberName,
          NamedClass,
          destructureKey,
          shorthandUsed,
          callUsed,
        } from "../src/auth/api";

        const labels = { objectKey: "copy", shorthandUsed };
        const holder = { value: true };
        holder.propertyName;
        const source = { destructureKey: "copy" };
        const { destructureKey: localValue } = source;

        function Screen() {
          return <View jsxAttr="copy" />;
        }

        labelName: for (const value of [1]) {
          if (value) break labelName;
        }

        class Example {
          memberName() {
            return "member";
          }
        }

        const classHolder = { NamedClass: class NamedClass {} };

        callUsed();
        void labels;
        void Screen;
        void Example;
        void classHolder;
        void localValue;
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "destructureKey" },
      { file: "apps/mobile/src/auth/api.ts", name: "jsxAttr" },
      { file: "apps/mobile/src/auth/api.ts", name: "labelName" },
      { file: "apps/mobile/src/auth/api.ts", name: "memberName" },
      { file: "apps/mobile/src/auth/api.ts", name: "NamedClass" },
      { file: "apps/mobile/src/auth/api.ts", name: "objectKey" },
      { file: "apps/mobile/src/auth/api.ts", name: "propertyName" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports tracks static namespace property usage by export name", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function first(): string { return "first"; }
        export function second(): string { return "second"; }
        export function third(): string { return "third"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import * as api from "../src/auth/api";
        api.first();
        api["second"]();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "third" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports tracks namespace destructuring by export name", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function first(): string { return "first"; }
        export function second(): string { return "second"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import * as api from "../src/auth/api";

        const { first } = api;

        first();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "second" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports keeps dynamic namespace usage conservative", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function first(): string { return "first"; }
        export function second(): string { return "second"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import * as api from "../src/auth/api";

        function register(surface: unknown) {
          return surface;
        }

        register(api);
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports counts namespace imports used as class bases", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export class Dead {}
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import * as api from "../src/auth/api";

        class Example extends api.Dead {}

        void Example;
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports does not count namespace non-references as module usage", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function first(): string { return "first"; }
        export function second(): string { return "second"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import * as api from "../src/auth/api";

        const labels = { api: "copy" };
        const holder = { value: true };
        holder.api;

        function Screen() {
          return <View api="copy" />;
        }

        api: for (const value of [1]) {
          if (value) break api;
        }

        class Example {
          api() {
            return "member";
          }
        }

        const classHolder = { api: class api {} };

        void labels;
        void Screen;
        void Example;
        void classHolder;
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "first" },
      { file: "apps/mobile/src/auth/api.ts", name: "second" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports keeps implements-only heritage type-only", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export class Dead {}
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { Dead } from "../src/auth/api";
        import * as api from "../src/auth/api";

        class NamedExample implements Dead {}
        class NamespaceExample implements api.Dead {}

        void NamedExample;
        void NamespaceExample;
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "Dead" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports does not count unused namespace imports as module usage", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function first(): string { return "first"; }
        export function second(): string { return "second"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import * as api from "../src/auth/api";

        export const screen = "home";
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "first" },
      { file: "apps/mobile/src/auth/api.ts", name: "second" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports does not count shadowed namespace imports as module usage", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function first(): string { return "first"; }
        export function second(): string { return "second"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import * as api from "../src/auth/api";

        function invokeShadow(api) {
          return api.first();
        }

        void invokeShadow;
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "first" },
      { file: "apps/mobile/src/auth/api.ts", name: "second" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports reports unused local export-list values by exported alias", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        const usedRequest = "used";
        const deadRequest = "dead";
        type Payload = { value: string };

        export {
          usedRequest as publicUsedRequest,
          deadRequest as publicDeadRequest,
          type Payload,
        };
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { publicUsedRequest } from "../src/auth/api";
        publicUsedRequest.toUpperCase();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "publicDeadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports propagates static namespace reexport property usage", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function first(): string { return "first"; }
        export function second(): string { return "second"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        import * as api from "./api";
        export { api };
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { api } from "../src/auth";
        api.first();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "second" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports keeps dynamic namespace reexports conservative", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function first(): string { return "first"; }
        export function second(): string { return "second"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * as api from "./api";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { api } from "../src/auth";

        function register(surface: unknown) {
          return surface;
        }

        register(api);
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports propagates nested namespace reexport static access", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function first(): string { return "first"; }
        export function second(): string { return "second"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * as api from "./api";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import * as auth from "../src/auth";

        auth.api.first();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "second" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports keeps nested dynamic namespace reexports conservative", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function first(): string { return "first"; }
        export function second(): string { return "second"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * as api from "./api";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import * as auth from "../src/auth";

        const key = "first";

        auth.api[key]();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports does not let unimported barrels mask source exports", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function deadRequest(): string { return "dead"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        import { deadRequest } from "./api";
        export { deadRequest };
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        export const screen = "home";
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "deadRequest" },
      { file: "apps/mobile/src/auth/index.ts", name: "deadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports propagates real imports through aliased barrels", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        import { usedRequest as localUsedRequest } from "./api";
        export { localUsedRequest as publicUsedRequest };
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { publicUsedRequest } from "../src/auth";
        publicUsedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports reports unused direct named re-export surfaces", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export { usedRequest } from "./api";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { usedRequest } from "../src/auth/api";

        usedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/index.ts", name: "usedRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports reports unused direct star re-export surfaces", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * from "./api";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { usedRequest } from "../src/auth/api";

        usedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/index.ts", name: "usedRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports reports unused direct namespace re-export surfaces", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * as api from "./api";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { usedRequest } from "../src/auth/api";

        usedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/index.ts", name: "api" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports reports unused external named re-export surfaces", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export { startOidcLogin } from "@lit-ledger/api-client";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        export const screen = "home";
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/index.ts", name: "startOidcLogin" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports counts used external named re-export surfaces", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export { startOidcLogin } from "@lit-ledger/api-client";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { startOidcLogin } from "../src/auth";

        startOidcLogin();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports reports unused external namespace re-export surfaces", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * as api from "@lit-ledger/api-client";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        export const screen = "home";
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/index.ts", name: "api" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports counts used external namespace re-export surfaces", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * as api from "@lit-ledger/api-client";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { api } from "../src/auth";

        api.startOidcLogin();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports reports unused resolvable external star re-export values", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeExternalApiClientModule(repoRoot);
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * from "@lit-ledger/api-client";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        export const screen = "home";
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/index.ts", name: "startOidcLogin" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports counts used resolvable external star re-export values", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeExternalApiClientModule(repoRoot);
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * from "@lit-ledger/api-client";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { startOidcLogin } from "../src/auth";

        startOidcLogin();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports resolves external star re-exports through package exports maps", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeMobileTsconfig(repoRoot);
    writeExportsOnlyExternalModule(repoRoot);
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * from "exports-only-pkg";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { usedRequest } from "../src/auth";

        usedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/index.ts", name: "deadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports reports unresolved external star re-export surfaces", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * from "@missing/api-client";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        export const screen = "home";
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      {
        file: "apps/mobile/src/auth/index.ts",
        name: 'export * from "@missing/api-client"',
      },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports propagates real imports through direct re-exports", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export { usedRequest as publicUsedRequest } from "./api";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { publicUsedRequest } from "../src/auth";
        publicUsedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports resolves local .js imports to TypeScript sources", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeMobileTsconfig(repoRoot);
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
        export function deadRequest(): string { return "dead"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { usedRequest } from "../src/auth/api.js";
        usedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "deadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports resolves local .js direct named re-exports to TypeScript sources", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeMobileTsconfig(repoRoot);
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export { usedRequest as publicUsedRequest } from "./api.js";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { publicUsedRequest } from "../src/auth";
        publicUsedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports resolves local .js star re-exports to TypeScript sources", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeMobileTsconfig(repoRoot);
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
        export function deadRequest(): string { return "dead"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * from "./api.js";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { usedRequest } from "../src/auth";
        usedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "deadRequest" },
      { file: "apps/mobile/src/auth/index.ts", name: "deadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports resolves local .js namespace re-exports to TypeScript sources", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeMobileTsconfig(repoRoot);
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
        export function deadRequest(): string { return "dead"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * as api from "./api.js";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { api } from "../src/auth";
        api.usedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "deadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports resolves tsconfig path alias imports", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeMobileTsconfigWithSrcAlias(repoRoot);
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
        export function deadRequest(): string { return "dead"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { usedRequest } from "@src/auth/api";
        usedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "deadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports audits explicit roots with inherited aliases without writing a config", (t) => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  t.after(() => rmSync(repoRoot, { recursive: true, force: true }));
  writeProjectFile(
    repoRoot,
    "configs/mobile.json",
    JSON.stringify({
      compilerOptions: { paths: { "@src/*": ["../apps/mobile/src/*"] } },
    }),
  );
  writeProjectFile(
    repoRoot,
    "apps/mobile/tsconfig.json",
    JSON.stringify({ extends: "../../configs/mobile.json", include: ["app"] }),
  );
  writeProjectFile(
    repoRoot,
    "apps/mobile/src/api.ts",
    "export const used = 1; export const unused = 2;",
  );
  writeProjectFile(
    repoRoot,
    "apps/mobile/app/index.ts",
    'import { used } from "@src/api"; console.log(used);',
  );
  const entries = readdirSync(repoRoot, { recursive: true }).sort();
  assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
    { file: "apps/mobile/src/api.ts", name: "unused" },
  ]);
  assert.deepEqual(readdirSync(repoRoot, { recursive: true }).sort(), entries);
});

test("collectUnusedValueExports follows the runtime file for an alias with an ambient declaration", (t) => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  t.after(() => rmSync(repoRoot, { recursive: true, force: true }));
  writeProjectFile(
    repoRoot,
    "apps/mobile/tsconfig.json",
    JSON.stringify({
      compilerOptions: { paths: { "@api": ["./src/api.ts"] } },
    }),
  );
  writeProjectFile(
    repoRoot,
    "apps/mobile/src/api.ts",
    "export const used = 1; export const unused = 2;",
  );
  writeProjectFile(
    repoRoot,
    "apps/mobile/src/ambient.ts",
    'declare module "@api" { export const used = 5; }',
  );
  writeProjectFile(
    repoRoot,
    "apps/mobile/app/index.ts",
    'import { used } from "@api"; console.log(used);',
  );
  assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
    { file: "apps/mobile/src/api.ts", name: "unused" },
  ]);
});

test("collectUnusedValueExports reports star exports from an ambient module declared in a scanned file", (t) => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  t.after(() => rmSync(repoRoot, { recursive: true, force: true }));
  writeProjectFile(
    repoRoot,
    "apps/mobile/src/ambient.ts",
    'declare module "declared" { export const ambientValue: number; }',
  );
  writeProjectFile(
    repoRoot,
    "apps/mobile/src/barrel.ts",
    'export * from "declared";',
  );

  assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
    { file: "apps/mobile/src/barrel.ts", name: "ambientValue" },
  ]);
});

test("collectUnusedValueExports uses bundler resolution even when the app specifies Node16", (t) => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  t.after(() => rmSync(repoRoot, { recursive: true, force: true }));
  writeProjectFile(repoRoot, "apps/mobile/package.json", '{"type":"module"}');
  writeProjectFile(
    repoRoot,
    "apps/mobile/tsconfig.json",
    JSON.stringify({
      compilerOptions: {
        module: "node16",
        moduleResolution: "node16",
        paths: { "@ext": ["./external"] },
      },
    }),
  );
  writeProjectFile(
    repoRoot,
    "apps/mobile/external.d.ts",
    "export declare const visible: number;",
  );
  writeProjectFile(
    repoRoot,
    "apps/mobile/src/barrel.ts",
    'export * from "@ext";',
  );

  assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
    { file: "apps/mobile/src/barrel.ts", name: "visible" },
  ]);
});

test("collectUnusedValueExports follows a physical star target without a module symbol", (t) => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  t.after(() => rmSync(repoRoot, { recursive: true, force: true }));
  writeProjectFile(
    repoRoot,
    "apps/mobile/src/global.ts",
    "const globalValue = 1;",
  );
  writeProjectFile(
    repoRoot,
    "apps/mobile/src/barrel.ts",
    'export * from "./global";',
  );

  assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
});

test("collectUnusedValueExports resolves tsconfig path alias direct re-exports", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeMobileTsconfigWithSrcAlias(repoRoot);
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export { usedRequest as publicUsedRequest } from "@src/auth/api";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { publicUsedRequest } from "../src/auth";
        publicUsedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), []);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports resolves tsconfig path alias star re-exports", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeMobileTsconfigWithSrcAlias(repoRoot);
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/api.ts",
      `
        export function usedRequest(): string { return "used"; }
        export function deadRequest(): string { return "dead"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * from "@src/auth/api";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { usedRequest } from "../src/auth";
        usedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/api.ts", name: "deadRequest" },
      { file: "apps/mobile/src/auth/index.ts", name: "deadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports honors explicit exports shadowing star exports", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/a.ts",
      `
        export function usedRequest(): string { return "a"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/b.ts",
      `
        export function usedRequest(): string { return "b"; }
        export function deadRequest(): string { return "dead"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export { usedRequest } from "./a";
        export * from "./b";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { usedRequest } from "../src/auth";
        usedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/b.ts", name: "deadRequest" },
      { file: "apps/mobile/src/auth/b.ts", name: "usedRequest" },
      { file: "apps/mobile/src/auth/index.ts", name: "deadRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

test("collectUnusedValueExports does not propagate ambiguous duplicate star exports", () => {
  const repoRoot = mkdtempSync(join(tmpdir(), "mobile-unused-exports-"));
  try {
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/a.ts",
      `
        export function usedRequest(): string { return "a"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/b.ts",
      `
        export function usedRequest(): string { return "b"; }
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/src/auth/index.ts",
      `
        export * from "./a";
        export * from "./b";
      `,
    );
    writeProjectFile(
      repoRoot,
      "apps/mobile/app/index.tsx",
      `
        import { usedRequest } from "../src/auth";
        usedRequest();
      `,
    );

    assert.deepEqual(collectUnusedValueExports({ repoRoot }), [
      { file: "apps/mobile/src/auth/a.ts", name: "usedRequest" },
      { file: "apps/mobile/src/auth/b.ts", name: "usedRequest" },
    ]);
  } finally {
    rmSync(repoRoot, { recursive: true, force: true });
  }
});

function writeProjectFile(repoRoot, relativePath, body) {
  const path = join(repoRoot, relativePath);
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(path, `${body.trim()}\n`, "utf8");
}

function writeExternalApiClientModule(repoRoot) {
  writeProjectFile(
    repoRoot,
    "node_modules/@lit-ledger/api-client/index.d.ts",
    `
      export declare function startOidcLogin(): string;
      export type StartOidcLoginPayload = { redirectUri: string };
    `,
  );
}

function writeMobileTsconfig(repoRoot) {
  writeProjectFile(
    repoRoot,
    "apps/mobile/tsconfig.json",
    `
      {
        "compilerOptions": {
          "target": "ES2022",
          "module": "ESNext",
          "moduleResolution": "Bundler",
          "jsx": "react-jsx",
          "noEmit": true,
          "skipLibCheck": true
        },
        "include": [
          "app/**/*.ts",
          "app/**/*.tsx",
          "src/**/*.ts",
          "src/**/*.tsx",
          "index.ts"
        ]
      }
    `,
  );
}

function writeMobileTsconfigWithSrcAlias(repoRoot) {
  writeProjectFile(
    repoRoot,
    "apps/mobile/tsconfig.json",
    `
      {
        "compilerOptions": {
          "target": "ES2022",
          "module": "ESNext",
          "moduleResolution": "Bundler",
          "jsx": "react-jsx",
          "baseUrl": ".",
          "paths": {
            "@src/*": ["src/*"]
          },
          "noEmit": true,
          "skipLibCheck": true
        },
        "include": [
          "app/**/*.ts",
          "app/**/*.tsx",
          "src/**/*.ts",
          "src/**/*.tsx",
          "index.ts"
        ]
      }
    `,
  );
}

function writeExportsOnlyExternalModule(repoRoot) {
  writeProjectFile(
    repoRoot,
    "node_modules/exports-only-pkg/package.json",
    `
      {
        "name": "exports-only-pkg",
        "version": "1.0.0",
        "exports": {
          ".": {
            "types": "./dist/index.d.ts",
            "default": "./dist/index.js"
          }
        }
      }
    `,
  );
  writeProjectFile(
    repoRoot,
    "node_modules/exports-only-pkg/dist/index.d.ts",
    `
      export declare function usedRequest(): string;
      export declare function deadRequest(): string;
      export type RequestPayload = { redirectUri: string };
    `,
  );
}
