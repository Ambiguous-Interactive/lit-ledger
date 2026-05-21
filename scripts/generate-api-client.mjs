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

const parameterVariableName = (name) => {
  const words = name
    .split(/[^A-Za-z0-9]+/)
    .filter((word) => word.length > 0)
    .map((word) => word.toLowerCase());
  if (words.length === 0) {
    throw new Error(
      `parameter ${name} cannot be converted to an argument name`,
    );
  }
  const variableName = words
    .map((word, index) =>
      index === 0 ? word : `${word[0].toUpperCase()}${word.slice(1)}`,
    )
    .join("");
  if (/^[0-9]/.test(variableName)) {
    return `param${variableName[0].toUpperCase()}${variableName.slice(1)}`;
  }
  return variableName;
};

const operationHeaderParameters = (path, method, operation) => {
  const label = `${method.toUpperCase()} ${path}`;
  const parameters = operation?.parameters ?? [];
  if (!Array.isArray(parameters)) {
    throw new Error(`${label} parameters must be an array when present`);
  }

  return parameters
    .filter((parameter) => parameter?.in === "header")
    .map((parameter) => {
      if (parameter.required !== true) {
        throw new Error(
          `${label} uses an optional header parameter, but the generator only supports required string header parameters`,
        );
      }
      if (parameter?.schema?.type !== "string") {
        throw new Error(
          `${label} uses a non-string header parameter, but the generator only supports required string header parameters`,
        );
      }
      if (typeof parameter.name !== "string" || parameter.name.trim() === "") {
        throw new Error(`${label} header parameter must define a name`);
      }

      return {
        name: parameter.name,
        variableName: parameterVariableName(parameter.name),
      };
    });
};

const operationQueryParameters = (path, method, operation) => {
  const label = `${method.toUpperCase()} ${path}`;
  const parameters = operation?.parameters ?? [];
  if (!Array.isArray(parameters)) {
    throw new Error(`${label} parameters must be an array when present`);
  }

  return parameters
    .filter((parameter) => parameter?.in === "query")
    .map((parameter) => {
      if (parameter.required === true) {
        throw new Error(
          `${label} uses a required query parameter, but the generator only supports optional integer query parameters`,
        );
      }
      if (parameter?.schema?.type !== "integer") {
        throw new Error(
          `${label} uses a non-integer query parameter, but the generator only supports optional integer query parameters`,
        );
      }
      if (typeof parameter.name !== "string" || parameter.name.trim() === "") {
        throw new Error(`${label} query parameter must define a name`);
      }

      return {
        name: parameter.name,
        variableName: parameterVariableName(parameter.name),
      };
    });
};

const assertSupportedParameters = (path, method, operation) => {
  const label = `${method.toUpperCase()} ${path}`;
  const parameters = operation?.parameters ?? [];
  if (!Array.isArray(parameters)) {
    throw new Error(`${label} parameters must be an array when present`);
  }

  for (const parameter of parameters) {
    if (parameter?.in !== "header") {
      if (parameter?.in === "query") {
        continue;
      }
      throw new Error(`${label} uses an unsupported parameter location`);
    }
  }
  operationHeaderParameters(path, method, operation);
  operationQueryParameters(path, method, operation);
};

const ensureSupportedOperationShape = (path, method, pathItem, operation) => {
  const label = `${method.toUpperCase()} ${path}`;
  if (Array.isArray(pathItem?.parameters) && pathItem.parameters.length > 0) {
    throw new Error(
      `${label} uses path-level parameters, but the generator only supports parameterless 200 JSON routes`,
    );
  }
  assertSupportedParameters(path, method, operation);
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
        headerParameters: operationHeaderParameters(
          path,
          normalizedMethod,
          operation,
        ),
        queryParameters: operationQueryParameters(
          path,
          normalizedMethod,
          operation,
        ),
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
  const paths = [...new Set(rows.map((row) => row.path))]
    .map((path) => `  "${path}",`)
    .join("\n");
  const functionArgs = (row) => {
    const args = [];
    if (row.requestType) {
      args.push(`body: ${row.requestType}`);
    }
    if (row.queryParameters.length > 0) {
      args.push(
        `query: { ${row.queryParameters
          .map((parameter) => `${parameter.variableName}?: number`)
          .join("; ")} } = {}`,
      );
    }
    for (const parameter of row.headerParameters) {
      args.push(`${parameter.variableName}: string`);
    }
    args.push("options: ApiClientOptions = {}");
    return args.join(", ");
  };
  const requestOptions = (row) => {
    if (row.headerParameters.length === 0) {
      return "options";
    }
    const headers = row.headerParameters
      .map(
        (parameter) =>
          `${JSON.stringify(parameter.name)}: ${parameter.variableName}`,
      )
      .join(", ");
    return `withHeaders(options, { ${headers} })`;
  };
  const requestPath = (row) => {
    if (row.queryParameters.length === 0) {
      return JSON.stringify(row.path);
    }
    const queryFields = row.queryParameters
      .map(
        (parameter) =>
          `${JSON.stringify(parameter.name)}: query.${parameter.variableName}`,
      )
      .join(", ");
    return `withQuery(${JSON.stringify(row.path)}, { ${queryFields} })`;
  };
  const functions = rows
    .map((row) =>
      row.requestType
        ? `export function ${row.functionName}(${functionArgs(row)}): Promise<${row.responseType}> {
  return requestJson<${row.responseType}>("${row.method}", ${requestPath(row)}, ${requestOptions(row)}, body);
}`
        : `export function ${row.functionName}(${functionArgs(row)}): Promise<${row.responseType}> {
  return requestJson<${row.responseType}>("${row.method}", ${requestPath(row)}, ${requestOptions(row)});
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
  path: string,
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

function withQuery(
  path: ApiPath,
  query: Record<string, number | undefined>,
): string {
  const params = new URLSearchParams();
  for (const [name, value] of Object.entries(query)) {
    if (value !== undefined) {
      params.set(name, String(value));
    }
  }
  const encoded = params.toString();
  return encoded === "" ? path : \`\${path}?\${encoded}\`;
}

interface HeaderForEachLike {
  forEach(callback: (value: string, key: string) => void): void;
}

function headersToPlainObject(headers: HeadersInit | undefined): Record<string, string> {
  const result: Record<string, string> = {};
  if (!headers) {
    return result;
  }
  if (hasHeaderForEach(headers)) {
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
  const objectHeaders = { ...(headers as Record<string, string>) };
  if (Object.keys(objectHeaders).length > 0) {
    return objectHeaders;
  }
  if (typeof Headers !== "undefined") {
    try {
      const normalizedHeaders = new Headers(headers);
      normalizedHeaders.forEach((value, key) => {
        result[key] = value;
      });
      return result;
    } catch {
      // Fall through to structural handling for non-standard HeadersInit shapes.
    }
  }
  return objectHeaders;
}

function hasHeaderForEach(headers: unknown): headers is HeaderForEachLike {
  return (
    !Array.isArray(headers) &&
    typeof (headers as { forEach?: unknown }).forEach === "function"
  );
}

function hasHeader(headers: Record<string, string>, name: string): boolean {
  const normalizedName = name.toLowerCase();
  return Object.keys(headers).some((key) => key.toLowerCase() === normalizedName);
}

function withHeaders(options: ApiClientOptions, headers: Record<string, string>): ApiClientOptions {
  const result = headersToPlainObject(options.headers);
  for (const [name, value] of Object.entries(headers)) {
    const normalizedName = name.toLowerCase();
    for (const existingName of Object.keys(result)) {
      if (existingName.toLowerCase() === normalizedName) {
        delete result[existingName];
      }
    }
    result[name] = value;
  }
  return { ...options, headers: result };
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
