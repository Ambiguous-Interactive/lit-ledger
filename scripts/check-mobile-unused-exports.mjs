#!/usr/bin/env node
import { existsSync, readdirSync, statSync } from "node:fs";
import { createRequire } from "node:module";
import {
  dirname,
  extname,
  join,
  normalize,
  relative,
  resolve,
  sep,
} from "node:path";
import { fileURLToPath } from "node:url";

import * as ts from "typescript-cli/unstable/ast";
import { API, SymbolFlags } from "typescript-cli/unstable/sync";

import { isMainModule } from "./lib/esm-entrypoint.mjs";

const defaultRepoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const auditCompilerOptions = {
  allowSyntheticDefaultImports: true,
  jsx: "react-jsx",
  module: "esnext",
  moduleResolution: "bundler",
  noEmit: true,
  skipLibCheck: true,
  target: "esnext",
};
const sourceExtensions = new Set([".ts", ".tsx"]);
const ignoredDirectories = new Set([
  ".expo",
  "dist",
  "node_modules",
  "web-build",
]);

export function collectUnusedValueExports({
  repoRoot = defaultRepoRoot,
  checkedRoot = "apps/mobile/src",
  importRoots = ["apps/mobile/src", "apps/mobile/app"],
  extraImportFiles = ["apps/mobile/index.ts"],
} = {}) {
  const absoluteRepoRoot = resolve(repoRoot);
  const checkedFiles = sourceFilesUnder(absoluteRepoRoot, [checkedRoot]);
  if (checkedFiles.size === 0) {
    return [];
  }
  const importFiles = sourceFilesUnder(absoluteRepoRoot, importRoots);

  for (const file of extraImportFiles) {
    const absolute = resolve(absoluteRepoRoot, file);
    if (isExistingTypeScriptSourceFile(absolute)) {
      importFiles.add(absolute);
    }
  }

  const allFiles = new Set([...checkedFiles, ...importFiles]);
  return withTypeScriptProject(allFiles, absoluteRepoRoot, (project) =>
    analyzeExports(
      project,
      allFiles,
      checkedFiles,
      importFiles,
      absoluteRepoRoot,
    ),
  );
}

function analyzeExports(
  { program, checker },
  allFiles,
  checkedFiles,
  importFiles,
  absoluteRepoRoot,
) {
  const resolveModuleFile = createModuleResolver(absoluteRepoRoot);
  const exportsByFile = new Map();
  const explicitExportsByFile = new Map();
  const directStarExportTargetsByFile = new Map();
  const unsupportedStarReexportsByFile = new Map();
  for (const file of checkedFiles) {
    const valueExports = exportedValues(
      file,
      allFiles,
      directStarExportTargetsByFile,
      unsupportedStarReexportsByFile,
      program,
      checker,
      resolveModuleFile,
    );
    explicitExportsByFile.set(file, new Set(valueExports));
    if (valueExports.size > 0) {
      exportsByFile.set(file, valueExports);
    }
  }
  addStarReexportedValueExports(
    exportsByFile,
    directStarExportTargetsByFile,
    explicitExportsByFile,
  );

  const importedNamesByFile = new Map();
  const namespaceWholeImports = new Set();
  const namespaceMemberUsagesByFile = new Map();
  const namedReexportsByFile = new Map();
  const namespaceReexportsByFile = new Map();
  const starReexportsByFile = new Map();
  for (const file of importFiles) {
    const parsed = sourceFileFor(program, file);
    collectModuleUsage(
      file,
      parsed,
      allFiles,
      checker,
      resolveModuleFile,
      importedNamesByFile,
      namespaceWholeImports,
      namespaceMemberUsagesByFile,
      namedReexportsByFile,
      namespaceReexportsByFile,
      starReexportsByFile,
    );
  }
  propagateReexportUsage(
    importedNamesByFile,
    namespaceWholeImports,
    namespaceMemberUsagesByFile,
    namedReexportsByFile,
    namespaceReexportsByFile,
    starReexportsByFile,
    exportsByFile,
    explicitExportsByFile,
  );

  const violations = [];
  for (const [file, names] of exportsByFile) {
    if (namespaceWholeImports.has(file)) {
      continue;
    }
    const importedNames = importedNamesByFile.get(file) ?? new Set();
    for (const name of names) {
      if (!importedNames.has(name)) {
        violations.push({
          file: toRepoPath(absoluteRepoRoot, file),
          name,
        });
      }
    }
  }
  for (const [file, names] of unsupportedStarReexportsByFile) {
    for (const name of names) {
      violations.push({
        file: toRepoPath(absoluteRepoRoot, file),
        name,
      });
    }
  }

  return violations.sort((a, b) =>
    a.file === b.file
      ? a.name.localeCompare(b.name)
      : a.file.localeCompare(b.file),
  );
}

function createModuleResolver(repoRoot) {
  // The audit follows physical files, including scripts and paths shadowed by
  // ambient declarations. Use the mobile workspace's standalone resolver.
  const mobileRequire = createRequire(
    new URL("../apps/mobile/package.json", import.meta.url),
  );
  const legacyTs = mobileRequire("typescript");
  const configPath = join(repoRoot, "apps/mobile/tsconfig.json");
  const configDir = dirname(configPath);
  const fallbackOptions = legacyTs.convertCompilerOptionsFromJson(
    auditCompilerOptions,
    configDir,
  ).options;
  const config = legacyTs.readConfigFile(configPath, legacyTs.sys.readFile);
  const options = config.error
    ? fallbackOptions
    : legacyTs.parseJsonConfigFileContent(
        config.config,
        legacyTs.sys,
        configDir,
        fallbackOptions,
        configPath,
      ).options;

  return (importer, moduleSpecifier) => {
    if (!moduleSpecifier || !ts.isStringLiteral(moduleSpecifier)) {
      return undefined;
    }
    return legacyTs.resolveModuleName(
      moduleSpecifier.text,
      importer,
      options,
      legacyTs.sys,
    ).resolvedModule?.resolvedFileName;
  };
}

function withTypeScriptProject(allFiles, repoRoot, analyze) {
  // Select explicit audit roots without editing the app's config or the checkout.
  // Extending the app config preserves paths relative to their declaring config.
  const mobileConfig = join(repoRoot, "apps/mobile/tsconfig.json");
  const projectPath = join(repoRoot, ".lit-ledger-mobile-export-project.json");
  const config = JSON.stringify({
    extends: existsSync(mobileConfig) ? mobileConfig : undefined,
    compilerOptions: auditCompilerOptions,
    files: [...allFiles],
    include: [],
  });
  const api = new API({
    cwd: repoRoot,
    fs: {
      readFile: (file) =>
        normalize(file) === projectPath ? config : undefined,
      fileExists: (file) => normalize(file) === projectPath || undefined,
    },
  });
  try {
    const snapshot = api.updateSnapshot({ openProjects: [projectPath] });
    try {
      const project = snapshot.getProject(projectPath);
      if (!project)
        throw new Error("TypeScript could not create a mobile export project");
      return analyze(project);
    } finally {
      snapshot.dispose();
    }
  } finally {
    api.close();
  }
}

function sourceFileFor(program, file) {
  const source = program.getSourceFile(file);
  if (!source)
    throw new Error(`TypeScript could not load mobile source ${file}`);
  return source;
}

function sourceFilesUnder(repoRoot, roots) {
  const files = new Set();
  for (const root of roots) {
    collectSourceFiles(resolve(repoRoot, root), files);
  }
  return files;
}

function collectSourceFiles(root, files) {
  let info;
  try {
    info = statSync(root);
  } catch {
    return;
  }
  if (info.isFile()) {
    if (isProductionTypeScriptSourceFile(root)) {
      files.add(root);
    }
    return;
  }
  if (!info.isDirectory()) {
    return;
  }

  for (const entry of readdirSync(root, { withFileTypes: true })) {
    if (entry.isDirectory()) {
      if (!ignoredDirectories.has(entry.name)) {
        collectSourceFiles(join(root, entry.name), files);
      }
      continue;
    }
    if (entry.isFile()) {
      const path = join(root, entry.name);
      if (isProductionTypeScriptSourceFile(path)) {
        files.add(path);
      }
    }
  }
}

function isTypeScriptSourceFile(path) {
  return sourceExtensions.has(extname(path)) && !path.endsWith(".d.ts");
}

function isProductionTypeScriptSourceFile(path) {
  return isTypeScriptSourceFile(path) && !isTestSourceFile(path);
}

function isTestSourceFile(path) {
  return (
    /\.(?:test|spec)\.tsx?$/.test(path) || path.split(sep).includes("__tests__")
  );
}

function isExistingTypeScriptSourceFile(path) {
  try {
    return statSync(path).isFile() && isProductionTypeScriptSourceFile(path);
  } catch {
    return false;
  }
}

function exportedValues(
  file,
  allFiles,
  directStarExportTargetsByFile,
  unsupportedStarReexportsByFile,
  program,
  checker,
  resolveModuleFile,
) {
  const names = new Set();
  const parsed = sourceFileFor(program, file);
  const localValues = localValueNames(parsed);
  parsed.forEachChild((node) => {
    if (ts.isExportDeclaration(node)) {
      if (node.isTypeOnly) {
        return;
      }
      if (node.moduleSpecifier) {
        if (!node.exportClause) {
          const resolvedFile = resolveModuleFile(file, node.moduleSpecifier);
          const target = auditedModuleFile(resolvedFile, allFiles);
          if (target) {
            addDirectStarExportTarget(
              directStarExportTargetsByFile,
              file,
              target,
            );
            return;
          }
          const externalNames = externalStarReexportedValueNames(
            node.moduleSpecifier,
            resolvedFile,
            program,
            checker,
          );
          if (!externalNames) {
            addUnsupportedStarReexport(
              unsupportedStarReexportsByFile,
              file,
              moduleSpecifierText(node.moduleSpecifier),
            );
            return;
          }
          for (const name of externalNames) {
            names.add(name);
          }
          return;
        }
        if (ts.isNamespaceExport(node.exportClause)) {
          names.add(node.exportClause.name.text);
          return;
        }
        if (!ts.isNamedExports(node.exportClause)) {
          return;
        }
        for (const element of node.exportClause.elements) {
          if (!element.isTypeOnly && element.name.text !== "default") {
            names.add(element.name.text);
          }
        }
        return;
      }

      if (!node.exportClause || !ts.isNamedExports(node.exportClause)) {
        return;
      }
      for (const element of node.exportClause.elements) {
        if (element.isTypeOnly) {
          continue;
        }
        const localName = (element.propertyName ?? element.name).text;
        const exportedName = element.name.text;
        if (exportedName !== "default" && localValues.has(localName)) {
          names.add(exportedName);
        }
      }
      return;
    }
    if (!hasModifier(node, ts.SyntaxKind.ExportKeyword)) {
      return;
    }
    if (hasModifier(node, ts.SyntaxKind.DefaultKeyword)) {
      return;
    }
    if (
      ts.isFunctionDeclaration(node) ||
      ts.isClassDeclaration(node) ||
      ts.isEnumDeclaration(node)
    ) {
      if (node.name) {
        names.add(node.name.text);
      }
      return;
    }
    if (ts.isVariableStatement(node)) {
      for (const declaration of node.declarationList.declarations) {
        for (const name of bindingNames(declaration.name)) {
          names.add(name);
        }
      }
    }
  });
  return names;
}

function moduleSpecifierText(moduleSpecifier) {
  if (!moduleSpecifier || !ts.isStringLiteral(moduleSpecifier)) {
    return "<unknown>";
  }
  return moduleSpecifier.text;
}

function externalStarReexportedValueNames(
  moduleSpecifier,
  resolvedFile,
  program,
  checker,
) {
  if (!moduleSpecifier || !ts.isStringLiteral(moduleSpecifier)) {
    return null;
  }
  if (moduleSpecifier.text.startsWith(".")) {
    return null;
  }

  let moduleSymbol = checker.getSymbolAtLocation(moduleSpecifier);
  if (!moduleSymbol && resolvedFile) {
    const sourceFile = program.getSourceFile(resolvedFile);
    if (sourceFile) {
      moduleSymbol = checker.getSymbolAtLocation(sourceFile);
    }
  }
  if (!moduleSymbol) {
    return null;
  }

  const names = new Set();
  for (const symbol of checker.getExportsOfModule(moduleSymbol)) {
    if (symbol.name === "default") {
      continue;
    }
    if (isValueExportSymbol(symbol, checker)) {
      names.add(symbol.name);
    }
  }
  return names;
}

function isValueExportSymbol(symbol, checker) {
  let resolved = symbol;
  if ((resolved.flags & SymbolFlags.Alias) !== 0) {
    try {
      resolved = checker.getAliasedSymbol(resolved);
    } catch {
      return false;
    }
  }
  return (resolved.flags & SymbolFlags.Value) !== 0;
}

function addUnsupportedStarReexport(
  unsupportedStarReexportsByFile,
  file,
  specifier,
) {
  let names = unsupportedStarReexportsByFile.get(file);
  if (!names) {
    names = new Set();
    unsupportedStarReexportsByFile.set(file, names);
  }
  names.add(`export * from ${JSON.stringify(specifier)}`);
}

function addDirectStarExportTarget(
  directStarExportTargetsByFile,
  file,
  target,
) {
  let targets = directStarExportTargetsByFile.get(file);
  if (!targets) {
    targets = new Set();
    directStarExportTargetsByFile.set(file, targets);
  }
  targets.add(target);
}

function addStarReexportedValueExports(
  exportsByFile,
  directStarExportTargetsByFile,
  explicitExportsByFile,
) {
  let changed = true;
  while (changed) {
    changed = false;
    for (const [file, targets] of directStarExportTargetsByFile) {
      const explicitNames = explicitExportsByFile.get(file) ?? new Set();
      const nextNames = new Set(explicitNames);
      const starNamesByTargetCount = new Map();
      for (const target of targets) {
        for (const name of exportsByFile.get(target) ?? []) {
          if (!explicitNames.has(name)) {
            starNamesByTargetCount.set(
              name,
              (starNamesByTargetCount.get(name) ?? 0) + 1,
            );
          }
        }
      }
      for (const [name, count] of starNamesByTargetCount) {
        if (count === 1) {
          nextNames.add(name);
        }
      }
      if (!setsEqual(exportsByFile.get(file) ?? new Set(), nextNames)) {
        if (nextNames.size > 0) {
          exportsByFile.set(file, nextNames);
        } else {
          exportsByFile.delete(file);
        }
        changed = true;
      }
    }
  }
}

function localValueNames(parsed) {
  const names = new Set();
  parsed.forEachChild((node) => {
    if (
      ts.isFunctionDeclaration(node) ||
      ts.isClassDeclaration(node) ||
      ts.isEnumDeclaration(node)
    ) {
      if (node.name) {
        names.add(node.name.text);
      }
      return;
    }
    if (ts.isVariableStatement(node)) {
      for (const declaration of node.declarationList.declarations) {
        for (const name of bindingNames(declaration.name)) {
          names.add(name);
        }
      }
      return;
    }
    if (ts.isImportDeclaration(node)) {
      collectImportLocalValueNames(node, names);
    }
  });
  return names;
}

function hasModifier(node, kind) {
  return Boolean(node.modifiers?.some((modifier) => modifier.kind === kind));
}

function bindingNames(name) {
  if (ts.isIdentifier(name)) {
    return [name.text];
  }
  if (ts.isObjectBindingPattern(name) || ts.isArrayBindingPattern(name)) {
    return name.elements.flatMap((element) => {
      if (ts.isOmittedExpression(element)) {
        return [];
      }
      return bindingNames(element.name);
    });
  }
  return [];
}

function collectImportLocalValueNames(node, names) {
  if (!node.importClause || node.importClause.isTypeOnly) {
    return;
  }
  if (node.importClause.name) {
    names.add(node.importClause.name.text);
  }
  const namedBindings = node.importClause.namedBindings;
  if (!namedBindings) {
    return;
  }
  if (ts.isNamespaceImport(namedBindings)) {
    names.add(namedBindings.name.text);
    return;
  }
  for (const element of namedBindings.elements) {
    if (!element.isTypeOnly) {
      names.add(element.name.text);
    }
  }
}

function collectModuleUsage(
  file,
  parsed,
  allFiles,
  checker,
  resolveModuleFile,
  importedNamesByFile,
  namespaceWholeImports,
  namespaceMemberUsagesByFile,
  namedReexportsByFile,
  namespaceReexportsByFile,
  starReexportsByFile,
) {
  const importedBindings = new Map();
  const namespaceBindings = new Map();
  const localReexports = [];

  parsed.forEachChild((node) => {
    const isImport = ts.isImportDeclaration(node);
    if (!isImport && !ts.isExportDeclaration(node)) {
      return;
    }
    const target = auditedModuleFile(
      resolveModuleFile(file, node.moduleSpecifier),
      allFiles,
    );
    if (isImport) {
      if (target) {
        collectImportedBindings(
          node,
          target,
          checker,
          importedBindings,
          namespaceBindings,
        );
      }
    } else if (target) {
      collectDirectReexportEdges(
        file,
        node,
        target,
        namedReexportsByFile,
        namespaceReexportsByFile,
        starReexportsByFile,
      );
    } else if (!node.moduleSpecifier) {
      collectLocalReexports(node, localReexports);
    }
  });

  const runtimeReferences = runtimeIdentifierReferences(parsed, checker);
  for (const reexport of localReexports) {
    const binding = importedBindings.get(reexport.localName);
    if (binding) {
      addNamedReexportEdge(
        namedReexportsByFile,
        file,
        reexport.exportedName,
        binding.target,
        binding.importedName,
      );
      continue;
    }
    const namespaceTarget = namespaceBindings.get(reexport.localName);
    if (namespaceTarget) {
      addNamespaceReexportEdge(
        namespaceReexportsByFile,
        file,
        reexport.exportedName,
        namespaceTarget.target,
      );
    }
  }

  for (const binding of importedBindings.values()) {
    const references = runtimeReferencesForSymbol(
      runtimeReferences,
      binding.symbol,
    );
    if (references.length > 0) {
      markImportedName(
        importedNamesByFile,
        binding.target,
        binding.importedName,
      );
      markNamespaceMemberUsageFromReferences(
        namespaceMemberUsagesByFile,
        binding.target,
        binding.importedName,
        references,
      );
    }
  }
  for (const binding of namespaceBindings.values()) {
    const references = runtimeReferencesForSymbol(
      runtimeReferences,
      binding.symbol,
    );
    markNamespaceImportUsageFromReferences(
      importedNamesByFile,
      namespaceWholeImports,
      namespaceMemberUsagesByFile,
      binding.target,
      references,
    );
  }
}

function collectImportedBindings(
  node,
  target,
  checker,
  importedBindings,
  namespaceBindings,
) {
  if (!node.importClause || node.importClause.isTypeOnly) {
    return;
  }

  const namedBindings = node.importClause.namedBindings;
  if (!namedBindings) {
    return;
  }
  if (ts.isNamespaceImport(namedBindings)) {
    namespaceBindings.set(namedBindings.name.text, {
      target,
      symbol: checker.getSymbolAtLocation(namedBindings.name),
    });
    return;
  }
  for (const element of namedBindings.elements) {
    if (!element.isTypeOnly) {
      importedBindings.set(element.name.text, {
        target,
        importedName: (element.propertyName ?? element.name).text,
        symbol: checker.getSymbolAtLocation(element.name),
      });
    }
  }
}

function collectDirectReexportEdges(
  file,
  node,
  target,
  namedReexportsByFile,
  namespaceReexportsByFile,
  starReexportsByFile,
) {
  if (node.isTypeOnly) {
    return;
  }
  if (!node.exportClause) {
    addStarReexportEdge(starReexportsByFile, file, target);
    return;
  }
  if (ts.isNamespaceExport(node.exportClause)) {
    addNamespaceReexportEdge(
      namespaceReexportsByFile,
      file,
      node.exportClause.name.text,
      target,
    );
    return;
  }
  if (!ts.isNamedExports(node.exportClause)) {
    return;
  }
  for (const element of node.exportClause.elements) {
    if (element.isTypeOnly) {
      continue;
    }
    const exportedName = element.name.text;
    if (exportedName === "default") {
      continue;
    }
    addNamedReexportEdge(
      namedReexportsByFile,
      file,
      exportedName,
      target,
      (element.propertyName ?? element.name).text,
    );
  }
}

function collectLocalReexports(node, localReexports) {
  if (
    node.isTypeOnly ||
    !node.exportClause ||
    !ts.isNamedExports(node.exportClause)
  ) {
    return;
  }
  for (const element of node.exportClause.elements) {
    if (element.isTypeOnly || element.name.text === "default") {
      continue;
    }
    localReexports.push({
      localName: (element.propertyName ?? element.name).text,
      exportedName: element.name.text,
    });
  }
}

function runtimeIdentifierReferences(parsed, checker) {
  const references = new Map();
  const visit = (node) => {
    if (
      ts.isExpressionWithTypeArguments(node) &&
      isClassExtendsHeritageExpression(node)
    ) {
      visit(node.expression);
      return;
    }
    if (
      ts.isImportDeclaration(node) ||
      ts.isExportDeclaration(node) ||
      isTypeOnlySyntax(node)
    ) {
      return;
    }
    if (ts.isIdentifier(node) && isRuntimeIdentifierReference(node)) {
      const symbol = runtimeIdentifierSymbol(node, checker);
      if (symbol) {
        addRuntimeReference(references, symbol, node);
      }
    }
    node.forEachChild(visit);
  };
  parsed.forEachChild(visit);
  return references;
}

function addRuntimeReference(references, symbol, node) {
  let nodes = references.get(symbol);
  if (!nodes) {
    nodes = [];
    references.set(symbol, nodes);
  }
  nodes.push(node);
}

function runtimeReferencesForSymbol(references, symbol) {
  if (!symbol) {
    return [];
  }
  return references.get(symbol) ?? [];
}

function runtimeIdentifierSymbol(node, checker) {
  if (
    ts.isShorthandPropertyAssignment(node.parent) &&
    node.parent.name === node
  ) {
    return (
      checker.getShorthandAssignmentValueSymbol(node.parent) ??
      checker.getSymbolAtLocation(node)
    );
  }
  return checker.getSymbolAtLocation(node);
}

function isRuntimeIdentifierReference(node) {
  const parent = node.parent;
  if (!parent) {
    return true;
  }

  if (ts.isShorthandPropertyAssignment(parent) && parent.name === node) {
    return true;
  }
  if (ts.isPropertyAccessExpression(parent) && parent.name === node) {
    return false;
  }
  if (ts.isPropertyAssignment(parent) && parent.name === node) {
    return false;
  }
  if (ts.isLabeledStatement(parent) && parent.label === node) {
    return false;
  }
  if (
    (ts.isBreakStatement(parent) || ts.isContinueStatement(parent)) &&
    parent.label === node
  ) {
    return false;
  }
  if (ts.isJsxAttribute(parent) && parent.name === node) {
    return false;
  }
  if (ts.isJsxNamespacedName(parent)) {
    return false;
  }
  if (ts.isImportSpecifier(parent) || ts.isExportSpecifier(parent)) {
    return false;
  }
  if (
    ts.isImportClause(parent) ||
    ts.isNamespaceImport(parent) ||
    ts.isNamespaceExport(parent)
  ) {
    return false;
  }
  if (
    ts.isBindingElement(parent) &&
    (parent.name === node || parent.propertyName === node)
  ) {
    return false;
  }
  if (ts.isVariableDeclaration(parent) && parent.name === node) {
    return false;
  }
  if (ts.isParameterDeclaration(parent) && parent.name === node) {
    return false;
  }
  if (
    (ts.isFunctionDeclaration(parent) ||
      ts.isFunctionExpression(parent) ||
      ts.isClassDeclaration(parent) ||
      ts.isClassExpression(parent) ||
      ts.isEnumDeclaration(parent) ||
      ts.isTypeAliasDeclaration(parent) ||
      ts.isInterfaceDeclaration(parent)) &&
    parent.name === node
  ) {
    return false;
  }
  if (
    (ts.isMethodDeclaration(parent) ||
      parent.kind === ts.SyntaxKind.MethodSignature ||
      ts.isPropertyDeclaration(parent) ||
      parent.kind === ts.SyntaxKind.PropertySignature ||
      ts.isGetAccessorDeclaration(parent) ||
      ts.isSetAccessorDeclaration(parent) ||
      ts.isEnumMember(parent)) &&
    parent.name === node
  ) {
    return false;
  }
  return true;
}

function isTypeOnlySyntax(node) {
  return (
    ts.isTypeNode(node) ||
    ts.isTypeAliasDeclaration(node) ||
    ts.isInterfaceDeclaration(node) ||
    ts.isImportTypeNode(node)
  );
}

function isClassExtendsHeritageExpression(node) {
  const heritage = node.parent;
  const classNode = heritage?.parent;
  return (
    heritage &&
    ts.isHeritageClause(heritage) &&
    heritage.token === ts.SyntaxKind.ExtendsKeyword &&
    classNode &&
    (ts.isClassDeclaration(classNode) || ts.isClassExpression(classNode))
  );
}

function addNamedReexportEdge(
  namedReexportsByFile,
  file,
  exportedName,
  target,
  importedName,
) {
  let byName = namedReexportsByFile.get(file);
  if (!byName) {
    byName = new Map();
    namedReexportsByFile.set(file, byName);
  }
  let edges = byName.get(exportedName);
  if (!edges) {
    edges = [];
    byName.set(exportedName, edges);
  }
  edges.push({ target, importedName });
}

function addStarReexportEdge(starReexportsByFile, file, target) {
  let targets = starReexportsByFile.get(file);
  if (!targets) {
    targets = new Set();
    starReexportsByFile.set(file, targets);
  }
  targets.add(target);
}

function addNamespaceReexportEdge(
  namespaceReexportsByFile,
  file,
  exportedName,
  target,
) {
  let byName = namespaceReexportsByFile.get(file);
  if (!byName) {
    byName = new Map();
    namespaceReexportsByFile.set(file, byName);
  }
  let targets = byName.get(exportedName);
  if (!targets) {
    targets = new Set();
    byName.set(exportedName, targets);
  }
  targets.add(target);
}

function markImportedName(importedNamesByFile, target, name) {
  let names = importedNamesByFile.get(target);
  if (!names) {
    names = new Set();
    importedNamesByFile.set(target, names);
  }
  const before = names.size;
  names.add(name);
  return names.size !== before;
}

function markNamespaceImportUsageFromReferences(
  importedNamesByFile,
  namespaceWholeImports,
  namespaceMemberUsagesByFile,
  target,
  references,
) {
  for (const reference of references) {
    for (const usage of namespaceReferenceUsages(reference)) {
      if (usage.kind === "path") {
        markNamespacePathUsage(
          importedNamesByFile,
          namespaceWholeImports,
          namespaceMemberUsagesByFile,
          target,
          usage.path,
        );
        continue;
      }
      namespaceWholeImports.add(target);
    }
  }
}

function markNamespaceMemberUsageFromReferences(
  namespaceMemberUsagesByFile,
  target,
  importedName,
  references,
) {
  for (const reference of references) {
    for (const usage of namespaceReferenceUsages(reference)) {
      if (usage.kind === "path") {
        markNamespaceMemberPathUsage(
          namespaceMemberUsagesByFile,
          target,
          importedName,
          usage.path,
        );
        continue;
      }
      markNamespaceMemberWholeUsage(
        namespaceMemberUsagesByFile,
        target,
        importedName,
      );
    }
  }
}

function markNamespacePathUsage(
  importedNamesByFile,
  namespaceWholeImports,
  namespaceMemberUsagesByFile,
  target,
  path,
) {
  if (path.length === 0) {
    if (namespaceWholeImports.has(target)) {
      return false;
    }
    namespaceWholeImports.add(target);
    return true;
  }

  let changed = markImportedName(importedNamesByFile, target, path[0]);
  if (path.length > 1) {
    changed =
      markNamespaceMemberPathUsage(
        namespaceMemberUsagesByFile,
        target,
        path[0],
        path.slice(1),
      ) || changed;
  }
  return changed;
}

function namespaceReferenceUsages(reference) {
  const path = [];
  let expression = reference;

  while (true) {
    const parent = expression.parent;
    if (
      ts.isPropertyAccessExpression(parent) &&
      parent.expression === expression
    ) {
      path.push(parent.name.text);
      expression = parent;
      continue;
    }
    if (
      ts.isElementAccessExpression(parent) &&
      parent.expression === expression
    ) {
      const name = staticStringLiteralValue(parent.argumentExpression);
      if (!name) {
        return path.length > 0 ? [{ kind: "path", path }] : [{ kind: "whole" }];
      }
      path.push(name);
      expression = parent;
      continue;
    }
    break;
  }

  const destructured = namespaceDestructuringUsages(expression, path);
  if (destructured) {
    return destructured;
  }

  return path.length > 0 ? [{ kind: "path", path }] : [{ kind: "whole" }];
}

function namespaceDestructuringUsages(expression, prefix) {
  const parent = expression.parent;
  if (
    ts.isVariableDeclaration(parent) &&
    parent.initializer === expression &&
    ts.isObjectBindingPattern(parent.name)
  ) {
    return namespaceObjectBindingUsages(parent.name, prefix);
  }
  return null;
}

function namespaceObjectBindingUsages(pattern, prefix) {
  const usages = [];
  for (const element of pattern.elements) {
    if (element.dotDotDotToken) {
      usages.push(wholeNamespaceUsage(prefix));
      continue;
    }

    const name = staticBindingElementName(element);
    if (!name) {
      usages.push(wholeNamespaceUsage(prefix));
      continue;
    }

    const path = [...prefix, name];
    if (ts.isObjectBindingPattern(element.name)) {
      usages.push(...namespaceObjectBindingUsages(element.name, path));
      continue;
    }
    usages.push({ kind: "path", path });
  }
  return usages.length > 0 ? usages : [wholeNamespaceUsage(prefix)];
}

function wholeNamespaceUsage(prefix) {
  return prefix.length > 0 ? { kind: "path", path: prefix } : { kind: "whole" };
}

function staticBindingElementName(element) {
  const propertyName = element.propertyName;
  if (!propertyName) {
    return ts.isIdentifier(element.name) ? element.name.text : null;
  }
  if (ts.isIdentifier(propertyName)) {
    return propertyName.text;
  }
  return staticPropertyNameValue(propertyName);
}

function staticPropertyNameValue(node) {
  if (ts.isStringLiteral(node) || ts.isNumericLiteral(node)) {
    return node.text;
  }
  if (ts.isNoSubstitutionTemplateLiteral(node)) {
    return node.text;
  }
  return null;
}

function staticStringLiteralValue(node) {
  if (!node) {
    return null;
  }
  if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
    return node.text;
  }
  return null;
}

function markNamespaceMemberPathUsage(
  namespaceMemberUsagesByFile,
  file,
  exportedName,
  path,
) {
  if (path.length === 0) {
    return markNamespaceMemberWholeUsage(
      namespaceMemberUsagesByFile,
      file,
      exportedName,
    );
  }
  const usage = namespaceMemberUsage(
    namespaceMemberUsagesByFile,
    file,
    exportedName,
  );
  const encoded = encodeStaticPath(path);
  const before = usage.paths.size;
  usage.paths.add(encoded);
  return usage.paths.size !== before;
}

function markNamespaceMemberWholeUsage(
  namespaceMemberUsagesByFile,
  file,
  exportedName,
) {
  const usage = namespaceMemberUsage(
    namespaceMemberUsagesByFile,
    file,
    exportedName,
  );
  if (usage.whole) {
    return false;
  }
  usage.whole = true;
  return true;
}

function namespaceMemberUsage(namespaceMemberUsagesByFile, file, exportedName) {
  let byName = namespaceMemberUsagesByFile.get(file);
  if (!byName) {
    byName = new Map();
    namespaceMemberUsagesByFile.set(file, byName);
  }
  let usage = byName.get(exportedName);
  if (!usage) {
    usage = { whole: false, paths: new Set() };
    byName.set(exportedName, usage);
  }
  return usage;
}

function addNamespaceMemberUsage(
  namespaceMemberUsagesByFile,
  file,
  exportedName,
  usage,
) {
  let changed = false;
  if (usage.whole) {
    changed =
      markNamespaceMemberWholeUsage(
        namespaceMemberUsagesByFile,
        file,
        exportedName,
      ) || changed;
  }
  for (const path of usage.paths) {
    changed =
      markNamespaceMemberPathUsage(
        namespaceMemberUsagesByFile,
        file,
        exportedName,
        decodeStaticPath(path),
      ) || changed;
  }
  return changed;
}

function encodeStaticPath(path) {
  return JSON.stringify(path);
}

function decodeStaticPath(encoded) {
  return JSON.parse(encoded);
}

function applyNamespaceReexportUsage(
  importedNamesByFile,
  namespaceWholeImports,
  namespaceMemberUsagesByFile,
  usage,
  target,
) {
  let changed = false;
  if (!usage || usage.whole) {
    if (!namespaceWholeImports.has(target)) {
      namespaceWholeImports.add(target);
      changed = true;
    }
  }
  if (usage) {
    for (const encodedPath of usage.paths) {
      changed =
        markNamespacePathUsage(
          importedNamesByFile,
          namespaceWholeImports,
          namespaceMemberUsagesByFile,
          target,
          decodeStaticPath(encodedPath),
        ) || changed;
    }
  }
  return changed;
}

function propagateReexportUsage(
  importedNamesByFile,
  namespaceWholeImports,
  namespaceMemberUsagesByFile,
  namedReexportsByFile,
  namespaceReexportsByFile,
  starReexportsByFile,
  exportsByFile,
  explicitExportsByFile,
) {
  let changed = true;
  while (changed) {
    changed = false;
    for (const [file, names] of importedNamesByFile) {
      const namedReexports = namedReexportsByFile.get(file);
      if (namedReexports) {
        for (const name of names) {
          const namespaceUsage = namespaceMemberUsagesByFile
            .get(file)
            ?.get(name);
          for (const edge of namedReexports.get(name) ?? []) {
            if (
              markImportedName(
                importedNamesByFile,
                edge.target,
                edge.importedName,
              )
            ) {
              changed = true;
            }
            if (
              namespaceUsage &&
              addNamespaceMemberUsage(
                namespaceMemberUsagesByFile,
                edge.target,
                edge.importedName,
                namespaceUsage,
              )
            ) {
              changed = true;
            }
          }
        }
      }
      const namespaceReexports = namespaceReexportsByFile.get(file);
      if (namespaceReexports) {
        for (const name of names) {
          const usage = namespaceMemberUsagesByFile.get(file)?.get(name);
          for (const target of namespaceReexports.get(name) ?? []) {
            changed =
              applyNamespaceReexportUsage(
                importedNamesByFile,
                namespaceWholeImports,
                namespaceMemberUsagesByFile,
                usage,
                target,
              ) || changed;
          }
        }
      }
      for (const name of names) {
        const starTargets = starReexportContributorTargetsForName(
          file,
          name,
          starReexportsByFile,
          exportsByFile,
          explicitExportsByFile,
        );
        for (const target of starTargets) {
          const namespaceUsage = namespaceMemberUsagesByFile
            .get(file)
            ?.get(name);
          if (markImportedName(importedNamesByFile, target, name)) {
            changed = true;
          }
          if (
            namespaceUsage &&
            addNamespaceMemberUsage(
              namespaceMemberUsagesByFile,
              target,
              name,
              namespaceUsage,
            )
          ) {
            changed = true;
          }
        }
      }
    }

    for (const file of [...namespaceWholeImports]) {
      const namedReexports = namedReexportsByFile.get(file);
      if (namedReexports) {
        for (const edges of namedReexports.values()) {
          for (const edge of edges) {
            if (
              markImportedName(
                importedNamesByFile,
                edge.target,
                edge.importedName,
              )
            ) {
              changed = true;
            }
          }
        }
      }
      const namespaceReexports = namespaceReexportsByFile.get(file);
      if (namespaceReexports) {
        for (const targets of namespaceReexports.values()) {
          for (const target of targets) {
            if (!namespaceWholeImports.has(target)) {
              namespaceWholeImports.add(target);
              changed = true;
            }
          }
        }
      }
      for (const target of starReexportsByFile.get(file) ?? []) {
        if (!namespaceWholeImports.has(target)) {
          namespaceWholeImports.add(target);
          changed = true;
        }
      }
    }
  }
}

function starReexportContributorTargetsForName(
  file,
  name,
  starReexportsByFile,
  exportsByFile,
  explicitExportsByFile,
) {
  if (explicitExportsByFile.get(file)?.has(name)) {
    return [];
  }
  const targets = [];
  for (const target of starReexportsByFile.get(file) ?? []) {
    if (exportsByFile.get(target)?.has(name)) {
      targets.push(target);
    }
  }
  return targets.length === 1 ? targets : [];
}

function setsEqual(left, right) {
  if (left.size !== right.size) {
    return false;
  }
  for (const value of left) {
    if (!right.has(value)) {
      return false;
    }
  }
  return true;
}

function auditedModuleFile(resolvedFile, allFiles) {
  if (!resolvedFile) {
    return null;
  }
  const file = resolve(resolvedFile);
  return allFiles.has(file) ? file : null;
}

function toRepoPath(repoRoot, file) {
  return relative(repoRoot, file).split(sep).join("/");
}

if (isMainModule(import.meta.url)) {
  const violations = collectUnusedValueExports();
  if (violations.length > 0) {
    console.error("Unused mobile value exports detected:");
    for (const violation of violations) {
      console.error(`- ${violation.file}: ${violation.name}`);
    }
    console.error(
      "\nRemove the export, remove the dead wrapper, or add a real importing call site.",
    );
    process.exitCode = 1;
  } else {
    console.log("mobile unused export check passed");
  }
}
