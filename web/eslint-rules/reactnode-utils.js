function isReactNodeType(typeNode, aliases = new Set()) {
  if (!typeNode) return false;
  const node =
    typeNode.type === "TSTypeAnnotation" ? typeNode.typeAnnotation : typeNode;

  if (node.type === "TSTypeReference") {
    const typeName = node.typeName;
    if (typeName.type === "Identifier") {
      return typeName.name === "ReactNode" || aliases.has(typeName.name);
    }
    return (
      typeName.type === "TSQualifiedName" &&
      typeName.left.type === "Identifier" &&
      typeName.left.name === "React" &&
      typeName.right.type === "Identifier" &&
      typeName.right.name === "ReactNode"
    );
  }
  if (node.type === "TSUnionType") {
    return node.types.some((part) => isReactNodeType(part, aliases));
  }
  return false;
}

function staticPropertyName(key) {
  if (!key) return null;
  if (key.type === "Identifier") return key.name;
  if (key.type === "Literal" && typeof key.value === "string") {
    return key.value;
  }
  return null;
}

function unwrapExpression(expr) {
  let current = expr;
  while (
    current &&
    (current.type === "ChainExpression" ||
      current.type === "TSAsExpression" ||
      current.type === "TSTypeAssertion" ||
      current.type === "TSNonNullExpression")
  ) {
    current = current.expression;
  }
  return current;
}

function expressionHasReactNodeType(expr, context) {
  const services = context.sourceCode?.parserServices ?? context.parserServices;
  if (!services?.program || !services?.esTreeNodeToTSNodeMap) {
    return undefined;
  }
  const tsNode = services.esTreeNodeToTSNodeMap.get(expr);
  if (!tsNode) return undefined;
  const checker = services.program.getTypeChecker();
  const type = checker.getTypeAtLocation(tsNode);
  return typeLooksLikeReactNodeWithChecker(type, checker);
}

function typeLooksLikeReactNodeWithChecker(type, checker, seen = new Set()) {
  if (!type || seen.has(type)) return false;
  seen.add(type);

  const symbolName = type.symbol?.escapedName?.toString();
  const aliasName = type.aliasSymbol?.escapedName?.toString();
  if (symbolName === "ReactNode" || aliasName === "ReactNode") {
    return true;
  }
  if (typeof type.isUnion === "function" && type.isUnion()) {
    return type.types.some((part) =>
      typeLooksLikeReactNodeWithChecker(part, checker, seen),
    );
  }
  if (type.getCallSignatures?.().length > 0) {
    return false;
  }
  return /\bReactNode\b/.test(checker.typeToString(type));
}

function addReactNodePatternIdentifiers(
  pattern,
  typeNode,
  reactNodeNames,
  aliases,
) {
  const node =
    typeNode?.type === "TSTypeAnnotation" ? typeNode.typeAnnotation : typeNode;
  if (!pattern || !node) return;

  if (pattern.type === "Identifier" && isReactNodeType(node, aliases)) {
    reactNodeNames.add(pattern.name);
    return;
  }

  if (pattern.type !== "ObjectPattern" || node.type !== "TSTypeLiteral") {
    return;
  }

  const propertyTypes = new Map();
  for (const member of node.members) {
    if (member.type !== "TSPropertySignature") continue;
    const name = staticPropertyName(member.key);
    if (name) propertyTypes.set(name, member.typeAnnotation);
  }

  for (const property of pattern.properties) {
    if (property.type === "RestElement") continue;
    const name = staticPropertyName(property.key);
    if (!name) continue;
    addReactNodePatternIdentifiers(
      property.value,
      propertyTypes.get(name),
      reactNodeNames,
      aliases,
    );
  }
}

export {
  addReactNodePatternIdentifiers,
  expressionHasReactNodeType,
  isReactNodeType,
  staticPropertyName,
  unwrapExpression,
};
