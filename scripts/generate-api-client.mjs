#!/usr/bin/env node
import { readFile, writeFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { format } from "prettier";
import { parse } from "yaml";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const openapiPath = resolve(repoRoot, "docs/openapi.yaml");
const domainPath = resolve(repoRoot, "packages/domain/src/index.ts");
const outputPath = resolve(repoRoot, "packages/api-client/src/index.ts");
const checkOnly = process.argv.includes("--check");

const httpMethods = new Set([
  "delete",
  "get",
  "head",
  "options",
  "patch",
  "post",
  "put",
  "trace",
]);

const successResponse = (operation) =>
  operation?.responses?.["200"] ??
  operation?.responses?.[200] ??
  operation?.responses?.["201"] ??
  operation?.responses?.[201];

const operationResponseType = (operation) => {
  const schema =
    successResponse(operation)?.content?.["application/json"]?.schema;
  const ref = schema?.$ref;
  if (typeof ref !== "string" || !ref.startsWith("#/components/schemas/")) {
    throw new Error(
      `operation ${operation?.operationId ?? "<unknown>"} must reference a 200 or 201 JSON component schema`,
    );
  }
  return ref.slice("#/components/schemas/".length);
};

const operationRequestType = (path, method, operation) => {
  if (!operation?.requestBody) {
    return undefined;
  }
  const schema = operation.requestBody?.content?.["application/json"]?.schema;
  const ref = schema?.$ref;
  if (typeof ref !== "string" || !ref.startsWith("#/components/schemas/")) {
    throw new Error(
      `${method.toUpperCase()} ${path} requestBody must reference a JSON component schema`,
    );
  }
  return ref.slice("#/components/schemas/".length);
};

const ensureSupportedOperationShape = (path, method, pathItem, operation) => {
  const label = `${method.toUpperCase()} ${path}`;
  if (Array.isArray(pathItem?.parameters) && pathItem.parameters.length > 0) {
    throw new Error(
      `${label} uses path-level parameters, but the generator only supports parameterless 200 JSON routes`,
    );
  }
  if (Array.isArray(operation?.parameters) && operation.parameters.length > 0) {
    throw new Error(
      `${label} uses parameters, but the generator only supports parameterless 200 JSON routes`,
    );
  }
  operationRequestType(path, method, operation);

  for (const [status, response] of Object.entries(operation?.responses ?? {})) {
    if (status === "200" || status === "201") {
      continue;
    }
    if (response?.content?.["application/json"]) {
      throw new Error(
        `${label} documents a non-200 JSON response (${status}), but the generator does not support typed error bodies yet`,
      );
    }
  }
};

const operationRows = (document) => {
  const paths = document?.paths;
  if (!paths || typeof paths !== "object") {
    throw new Error("OpenAPI document must define a paths object");
  }

  const rows = [];
  for (const [path, pathItem] of Object.entries(paths)) {
    if (!path.startsWith("/api/")) {
      continue;
    }
    for (const [method, operation] of Object.entries(pathItem ?? {})) {
      const normalizedMethod = method.toLowerCase();
      if (!httpMethods.has(normalizedMethod)) {
        continue;
      }
      if (!operation?.operationId) {
        throw new Error(
          `${normalizedMethod.toUpperCase()} ${path} must define operationId`,
        );
      }
      ensureSupportedOperationShape(
        path,
        normalizedMethod,
        pathItem,
        operation,
      );
      rows.push({
        method: normalizedMethod.toUpperCase(),
        functionName: operation.operationId,
        path,
        requestType: operationRequestType(path, normalizedMethod, operation),
        responseType: operationResponseType(operation),
      });
    }
  }

  rows.sort(
    (a, b) => a.path.localeCompare(b.path) || a.method.localeCompare(b.method),
  );
  return rows;
};

const domainExportNames = (source) =>
  new Set(
    [...source.matchAll(/^export\s+(?:interface|type)\s+([A-Za-z_$][\w$]*)/gm)]
      .map((match) => match[1])
      .sort(),
  );

const assertSchemaDomainParity = (document, domainSource) => {
  const schemas = document?.components?.schemas;
  if (!schemas || typeof schemas !== "object") {
    throw new Error("OpenAPI document must define components.schemas");
  }

  const exports = domainExportNames(domainSource);
  const missing = Object.keys(schemas)
    .filter((schemaName) => !exports.has(schemaName))
    .sort();

  if (missing.length > 0) {
    throw new Error(
      `OpenAPI component schema(s) missing matching domain exports: ${missing.join(", ")}`,
    );
  }
};

const renderClient = (rows) => {
  const importedTypes = [
    ...new Set(
      rows.flatMap((row) =>
        row.requestType
          ? [row.requestType, row.responseType]
          : [row.responseType],
      ),
    ),
  ].sort();
  const imports = importedTypes.map((name) => `  ${name},`).join("\n");
  const paths = rows.map((row) => `  "${row.path}",`).join("\n");
  const functions = rows
    .map((row) =>
      row.requestType
        ? `export function ${row.functionName}(body: ${row.requestType}, options: ApiClientOptions = {}): Promise<${row.responseType}> {
  return requestJson<${row.responseType}>("${row.method}", "${row.path}", options, body);
}`
        : `export function ${row.functionName}(options: ApiClientOptions = {}): Promise<${row.responseType}> {
  return requestJson<${row.responseType}>("${row.method}", "${row.path}", options);
}`,
    )
    .join("\n\n");

  return `// Generated by scripts/generate-api-client.mjs from docs/openapi.yaml.
// Do not edit this file directly.

import type {
${imports}
} from "@lit-ledger/domain";

export interface ApiClientOptions {
  baseUrl?: string;
  fetch?: typeof fetch;
  headers?: HeadersInit;
}

export class ApiError extends Error {
  readonly status: number;
  readonly body: unknown;

  constructor(status: number, body: unknown) {
    super(apiErrorMessage(status, body));
    this.name = "ApiError";
    this.status = status;
    this.body = body;
  }
}

export const apiPaths = [
${paths}
] as const;

export type ApiPath = (typeof apiPaths)[number];

${functions}

async function requestJson<T>(
  method: string,
  path: ApiPath,
  options: ApiClientOptions,
  requestBody?: unknown,
): Promise<T> {
  const fetchImpl = options.fetch ?? globalThis.fetch;
  if (!fetchImpl) {
    throw new Error("No fetch implementation is available");
  }

  const init: RequestInit = { method };
  const headers = headersToPlainObject(options.headers);
  if (requestBody !== undefined) {
    if (!hasHeader(headers, "Content-Type")) {
      headers["Content-Type"] = "application/json";
    }
    init.body = JSON.stringify(requestBody);
  }
  if (Object.keys(headers).length > 0) {
    init.headers = headers;
  }

  const response = await fetchImpl(apiUrl(options.baseUrl, path), init);
  const responseBody = await readJson(response);
  if (!response.ok) {
    throw new ApiError(response.status, responseBody);
  }
  return responseBody as T;
}

function apiUrl(baseUrl: string | undefined, path: string): string {
  if (!baseUrl) {
    return path;
  }
  return \`\${baseUrl.replace(/\\/$/, "")}\${path}\`;
}

function headersToPlainObject(headers: HeadersInit | undefined): Record<string, string> {
  const result: Record<string, string> = {};
  if (!headers) {
    return result;
  }
  if (typeof Headers !== "undefined" && headers instanceof Headers) {
    headers.forEach((value, key) => {
      result[key] = value;
    });
    return result;
  }
  if (Array.isArray(headers)) {
    for (const [key, value] of headers) {
      result[key] = value;
    }
    return result;
  }
  return { ...(headers as Record<string, string>) };
}

function hasHeader(headers: Record<string, string>, name: string): boolean {
  const normalizedName = name.toLowerCase();
  return Object.keys(headers).some((key) => key.toLowerCase() === normalizedName);
}

async function readJson(response: Response): Promise<unknown> {
  const text = await response.text();
  if (text === "") {
    return undefined;
  }
  return JSON.parse(text) as unknown;
}

function apiErrorMessage(status: number, body: unknown): string {
  if (
    body &&
    typeof body === "object" &&
    "error" in body &&
    typeof body.error === "object" &&
    body.error &&
    "message" in body.error &&
    typeof body.error.message === "string"
  ) {
    return \`\${status}: \${body.error.message}\`;
  }
  return \`HTTP \${status}\`;
}
`;
};

const openapiSource = await readFile(openapiPath, "utf8");
const document = parse(openapiSource);
const domainSource = await readFile(domainPath, "utf8");
assertSchemaDomainParity(document, domainSource);
const generated = await format(renderClient(operationRows(document)), {
  parser: "typescript",
});

if (checkOnly) {
  const existing = await readFile(outputPath, "utf8").catch((error) => {
    if (error?.code === "ENOENT") {
      return "";
    }
    throw error;
  });
  if (existing !== generated) {
    console.error(
      "packages/api-client/src/index.ts is stale. Run npm run generate:api-client.",
    );
    process.exit(1);
  }
} else {
  await writeFile(outputPath, generated, "utf8");
}
