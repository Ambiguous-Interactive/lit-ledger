import { readFileSync } from "node:fs";
import { relative, resolve } from "node:path";
import { type ESTree, Visitor } from "rolldown/utils";
import { describe, expect, it } from "vitest";

import {
  listTypeScriptFiles,
  parseSource,
  sourceLocation,
  sourceRoot,
} from "@/test/source-contracts";

const REPO_ROOT = resolve(sourceRoot, "..", "..");
const sourceSweepTimeoutMs = 60_000;

function libraryIdAcronymViolations(source: string, repoRel: string): string[] {
  const violations = new Set<string>();
  const dataProperties = new WeakSet<ESTree.Node>();
  const appendViolation = (offset: number, name: string) => {
    if (/[Ll]ibraryIDs?$/.test(name)) {
      violations.add(`${sourceLocation(repoRel, source, offset)}: ${name}`);
    }
  };
  const identifier = (node: { start: number; name: string }) => {
    appendViolation(node.start, node.name);
  };

  // Oxc uses the same pattern node types for assignment targets and bindings.
  // Follow assignment targets only, leaving declaration keys as wire names.
  function markAssignmentProperties(
    target:
      ESTree.AssignmentTargetMaybeDefault | ESTree.AssignmentTargetRest | null,
  ) {
    switch (target?.type) {
      case "ObjectPattern":
        for (const property of target.properties) {
          if (property.type === "Property") {
            dataProperties.add(property);
            markAssignmentProperties(property.value);
          } else {
            markAssignmentProperties(property.argument);
          }
        }
        break;
      case "ArrayPattern":
        target.elements.forEach(markAssignmentProperties);
        break;
      case "AssignmentPattern":
        markAssignmentProperties(target.left);
        break;
      case "RestElement":
        markAssignmentProperties(target.argument);
        break;
    }
  }

  function markLoopAssignment({
    left,
  }: ESTree.ForInStatement | ESTree.ForOfStatement) {
    if (left.type !== "VariableDeclaration") {
      markAssignmentProperties(left);
    }
  }

  new Visitor({
    Identifier: identifier,
    JSXIdentifier: identifier,
    ObjectExpression(node) {
      for (const property of node.properties) {
        if (property.type === "Property") {
          dataProperties.add(property);
        }
      }
    },
    AssignmentExpression(node) {
      markAssignmentProperties(node.left);
    },
    ForInStatement: markLoopAssignment,
    ForOfStatement: markLoopAssignment,
    Property(node) {
      if (
        dataProperties.has(node) &&
        !node.computed &&
        !node.method &&
        node.kind === "init" &&
        node.key.type === "Literal" &&
        typeof node.key.value === "string"
      ) {
        appendViolation(node.key.start, node.key.value);
      }
    },
    MemberExpression(node) {
      if (
        node.computed &&
        node.property.type === "Literal" &&
        typeof node.property.value === "string"
      ) {
        appendViolation(node.property.start, node.property.value);
      }
    },
  }).visit(parseSource(repoRel, source));
  return [...violations];
}

describe("library id naming contract", () => {
  it("detects library identifier acronym casing", () => {
    const source = `
        const libraryID = 1;
        const selectedLibraryID = libraryID;
        const targetLibraryId = selectedLibraryID;
        const payload = { "libraryID": targetLibraryId };
        payload["libraryID"] = 2;
        const emoji = "🐈"; const shorthand = { libraryID };
        const element = <Widget libraryID={1} />;
      `;

    const violations = libraryIdAcronymViolations(source, "sample.tsx");
    expect(violations).toEqual([
      "sample.tsx:2:15: libraryID",
      "sample.tsx:3:15: selectedLibraryID",
      "sample.tsx:3:35: libraryID",
      "sample.tsx:4:33: selectedLibraryID",
      "sample.tsx:5:27: libraryID",
      "sample.tsx:6:17: libraryID",
      "sample.tsx:7:49: libraryID",
      "sample.tsx:8:33: libraryID",
    ]);
  });

  it("distinguishes quoted data properties from bindings and methods", () => {
    const source = `const { "bindingLibraryID": bound } = source;
function read({ outer: [{ "parameterLibraryID": value }] }) {}
try {} catch ({ "catchLibraryID": error }) {}
for (const { "loopBindingLibraryID": item } of rows) {}
const methods = { "methodLibraryID"() {}, get "getterLibraryID"() {} };
const data = { "objectLibraryID": bound };
({ "assignmentLibraryID": bound } = source);
({ outer: [{ "nestedLibraryID": bound } = {}] } = source);
([...[{ "restLibraryID": bound }]] = rows);
for ({ "forInLibraryID": bound } in source) {}
for ([{ "forOfLibraryID": bound }] of rows) {}
const { "outerLibraryID": value = { "defaultLibraryID": 1 } } = source;`;

    expect(libraryIdAcronymViolations(source, "sample.ts")).toEqual([
      "sample.ts:6:16: objectLibraryID",
      "sample.ts:7:4: assignmentLibraryID",
      "sample.ts:8:14: nestedLibraryID",
      "sample.ts:9:9: restLibraryID",
      "sample.ts:10:8: forInLibraryID",
      "sample.ts:11:9: forOfLibraryID",
      "sample.ts:12:37: defaultLibraryID",
    ]);
  });

  it(
    "uses lower-camel libraryId identifiers in frontend source",
    () => {
      const violations: string[] = [];
      for (const abs of listTypeScriptFiles(sourceRoot, true)) {
        const repoRel = relative(REPO_ROOT, abs).split("\\").join("/");
        violations.push(
          ...libraryIdAcronymViolations(readFileSync(abs, "utf8"), repoRel),
        );
      }

      expect(violations.sort()).toEqual([]);
    },
    sourceSweepTimeoutMs,
  );
});
