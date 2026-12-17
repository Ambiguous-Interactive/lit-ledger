#!/usr/bin/env node
import { readFile, writeFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { format } from "prettier";
import { parse } from "yaml";
import { cliArgv } from "./lib/cli-argv.mjs";
import { isMainModule } from "./lib/esm-entrypoint.mjs";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const openapiPath = resolve(repoRoot, "docs/openapi.yaml");
const domainPath = resolve(repoRoot, "packages/domain/src/index.ts");
const outputPath = resolve(repoRoot, "packages/api-client/src/index.ts");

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

export const VOID_RESPONSE_TYPE = "void";
const BINARY_REQUEST_TYPE = "BodyInit";
const BINARY_RESPONSE_TYPE = "Response";
const SUPPORTED_QUERY_PARAMETER_DESCRIPTION =
  "integer and string query parameters";

// normalizeLineEndings collapses CRLF/CR to LF so the --check byte-equality
// comparison is autocrlf-immune. Mirrors the Go-side helper in
// cmd/generate-settings-registry/main.go (and the postgres-contract-step
// generator). Exported for the test suite so a regression that drops or
// splits the normalization is caught at the helper level, not just
// end-to-end. CRLF is collapsed first so a lone-CR pass cannot turn each
// CRLF into a double newline.
export const normalizeLineEndings = (value) =>
  value.replace(/\r\n/g, "\n").replace(/\r/g, "\n");

const isSuccessStatus = (status) => /^2\d\d$/.test(String(status));

// Returns the chosen success (2xx) status code as a string, or undefined when
// no 2xx response is declared. Lowest 2xx wins for deterministic precedence.
export const successResponseStatus = (operation) => {
  const responses = operation?.responses;
  if (!responses || typeof responses !== "object") {
    return undefined;
  }
  return Object.keys(responses)
    .filter(isSuccessStatus)
    .sort((a, b) => Number(a) - Number(b))[0];
};

export const operationResponseType = (operation) => {
  const status = successResponseStatus(operation);
  if (status === undefined) {
    throw new Error(
      `operation ${operation?.operationId ?? "<unknown>"} must declare a 2xx success response`,
    );
  }
  const content = operation.responses[status]?.content;
  if (!content?.["application/json"]) {
    if (
      Object.values(content ?? {}).some(
        ({ schema }) => schema?.type === "string" && schema.format === "binary",
      )
    ) {
      return BINARY_RESPONSE_TYPE;
    }
    return VOID_RESPONSE_TYPE;
  }
  const ref = content["application/json"].schema?.$ref;
  if (typeof ref !== "string" || !ref.startsWith("#/components/schemas/")) {
    throw new Error(
      `operation ${operation?.operationId ?? "<unknown>"} ${status} JSON response must reference a component schema`,
    );
  }
  return ref.slice("#/components/schemas/".length);
};

const operationRequestType = (path, method, operation) => {
  if (!operation?.requestBody) {
    return undefined;
  }
  const content = operation.requestBody.content;
  const binary = content?.["application/octet-stream"]?.schema;
  if (
    binary?.type === "string" &&
    binary.format === "binary" &&
    Object.keys(content).length === 1
  ) {
    return BINARY_REQUEST_TYPE;
  }
  const schema = content?.["application/json"]?.schema;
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
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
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

export const operationPathParameters = (path, method, operation) => {
  const label = `${method.toUpperCase()} ${path}`;
  const parameters = operation?.parameters ?? [];
  if (!Array.isArray(parameters)) {
    throw new Error(`${label} parameters must be an array when present`);
  }

  return parameters
    .filter((parameter) => parameter?.in === "path")
    .map((parameter) => {
      if (parameter.required !== true) {
        throw new Error(
          `${label} uses an optional path parameter, but path parameters are always required`,
        );
      }
      const schemaType = parameter?.schema?.type;
      if (schemaType !== "integer" && schemaType !== "string") {
        throw new Error(
          `${label} uses an unsupported path parameter type, but the generator only supports ${SUPPORTED_QUERY_PARAMETER_DESCRIPTION}`,
        );
      }
      if (typeof parameter.name !== "string" || parameter.name.trim() === "") {
        throw new Error(`${label} path parameter must define a name`);
      }
      if (!path.includes(`{${parameter.name}}`)) {
        throw new Error(
          `${label} declares path parameter {${parameter.name}}, which the path template does not contain`,
        );
      }

      return {
        name: parameter.name,
        variableName: parameterVariableName(parameter.name),
        tsType: schemaType === "integer" ? "number" : "string",
      };
    });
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

export const operationQueryParameters = (path, method, operation) => {
  const label = `${method.toUpperCase()} ${path}`;
  const parameters = operation?.parameters ?? [];
  if (!Array.isArray(parameters)) {
    throw new Error(`${label} parameters must be an array when present`);
  }

  return parameters
    .filter((parameter) => parameter?.in === "query")
    .map((parameter) => {
      const schemaType = parameter?.schema?.type;
      if (schemaType !== "integer" && schemaType !== "string") {
        throw new Error(
          `${label} uses an unsupported query parameter type, but the generator only supports ${SUPPORTED_QUERY_PARAMETER_DESCRIPTION}`,
        );
      }
      if (typeof parameter.name !== "string" || parameter.name.trim() === "") {
        throw new Error(`${label} query parameter must define a name`);
      }

      return {
        name: parameter.name,
        variableName: parameterVariableName(parameter.name),
        tsType: schemaType === "integer" ? "number" : "string",
        required: parameter.required === true,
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
    if (parameter?.in === "path" || parameter?.in === "query") {
      continue;
    }
    if (parameter?.in !== "header") {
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
      `${label} uses path-level parameters, but the generator only supports operation-level header, query and path parameters`,
    );
  }
  assertSupportedParameters(path, method, operation);
  operationRequestType(path, method, operation);

  for (const [status, response] of Object.entries(operation?.responses ?? {})) {
    if (isSuccessStatus(status)) {
      continue;
    }
    if (response?.content?.["application/json"]) {
      throw new Error(
        `${label} documents a non-2xx JSON response (${status}), but the generator does not support typed error bodies yet`,
      );
    }
  }
};

export const operationRows = (document) => {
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
        pathParameters: operationPathParameters(
          path,
          normalizedMethod,
          operation,
        ),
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

/**
 * The request-path expression for an operation: a string literal for
 * query-only routes, `withPath(...)` when path parameters need
 * substitution, composed into `withQuery(...)` when the operation also
 * takes a query. `withPath` returns a plain string, so the generated
 * `withQuery` accepts one instead of only the `ApiPath` literal union.
 */
export const requestPathSource = (row) => {
  let path = JSON.stringify(row.path);
  if (row.pathParameters.length > 0) {
    const pathFields = row.pathParameters
      .map(
        (parameter) =>
          `${JSON.stringify(parameter.name)}: ${parameter.variableName}`,
      )
      .join(", ");
    path = `withPath(${path}, { ${pathFields} })`;
  }
  if (row.queryParameters.length === 0) {
    return path;
  }
  const queryFields = row.queryParameters
    .map(
      (parameter) =>
        `${JSON.stringify(parameter.name)}: query.${parameter.variableName}`,
    )
    .join(", ");
  return `withQuery(${path}, { ${queryFields} })`;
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
  ]
    .filter(
      (name) =>
        ![
          VOID_RESPONSE_TYPE,
          BINARY_REQUEST_TYPE,
          BINARY_RESPONSE_TYPE,
        ].includes(name),
    )
    .sort();
  const imports = importedTypes.map((name) => `  ${name},`).join("\n");
  const paths = [...new Set(rows.map((row) => row.path))]
    .map((path) => `  "${path}",`)
    .join("\n");
  const functionArgs = (row) => {
    const args = [];
    for (const parameter of row.pathParameters) {
      args.push(`${parameter.variableName}: ${parameter.tsType}`);
    }
    if (row.requestType) {
      args.push(`body: ${row.requestType}`);
    }
    if (row.queryParameters.length > 0) {
      const hasRequiredQuery = row.queryParameters.some(
        (parameter) => parameter.required,
      );
      args.push(
        `query: { ${row.queryParameters
          .map(
            (parameter) =>
              `${parameter.variableName}${parameter.required ? "" : "?"}: ${parameter.tsType}`,
          )
          .join("; ")} }${hasRequiredQuery ? "" : " = {}"}`,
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
  const functions = rows
    .map((row) => {
      const request =
        row.responseType === BINARY_RESPONSE_TYPE
          ? "requestResponse"
          : `requestJson<${row.responseType}>`;
      const args = [
        JSON.stringify(row.method),
        requestPathSource(row),
        requestOptions(row),
      ];
      if (row.requestType === BINARY_REQUEST_TYPE)
        args.push("undefined", "body");
      else if (row.requestType) args.push("body");
      return `export function ${row.functionName}(${functionArgs(row)}): Promise<${row.responseType}> {
  return ${request}(${args.join(", ")});
}`;
    })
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
  binaryBody?: BodyInit,
): Promise<T> {
  const response = await requestResponse(method, path, options, requestBody, binaryBody);
  const responseBody = await readJson(response);
  if (!response.ok) {
    throw new ApiError(response.status, responseBody);
  }
  return responseBody as T;
}

async function requestResponse(
  method: string,
  path: string,
  options: ApiClientOptions,
  requestBody?: unknown,
  binaryBody?: BodyInit,
): Promise<Response> {
  const fetchImpl = options.fetch ?? globalThis.fetch;
  if (!fetchImpl) {
    throw new Error("No fetch implementation is available");
  }

  const init: RequestInit = { method };
  const headers = headersToPlainObject(options.headers);
  if (binaryBody !== undefined) {
    for (const key of Object.keys(headers)) {
      if (key.toLowerCase() === "content-type") delete headers[key];
    }
    headers["Content-Type"] = "application/octet-stream";
    init.body = binaryBody;
  } else if (requestBody !== undefined) {
    if (!hasHeader(headers, "Content-Type")) {
      headers["Content-Type"] = "application/json";
    }
    init.body = JSON.stringify(requestBody);
  }
  if (Object.keys(headers).length > 0) {
    init.headers = headers;
  }

  return fetchImpl(apiUrl(options.baseUrl, path), init);
}

function apiUrl(baseUrl: string | undefined, path: string): string {
  if (!baseUrl) {
    return path;
  }
  return \`\${baseUrl.replace(/\\/$/, "")}\${path}\`;
}

function withQuery(
  path: string,
  query: Record<string, string | number | undefined>,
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

function withPath(
  path: ApiPath,
  values: Record<string, string | number>,
): string {
  return path.replace(/\{([^}/]+)\}/g, (_segment: string, name: string) => {
    const value = values[name];
    if (value === undefined) {
      throw new Error(\`Missing value for path parameter {\${name}} in \${path}\`);
    }
    return encodeURIComponent(String(value));
  });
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

const main = async (argv = cliArgv()) => {
  const checkOnly = argv.includes("--check");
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
    // Normalize line endings before comparing: a worktree autocrlf
    // conversion on Windows can rewrite the on-disk file to CRLF even
    // though the generator's output (from prettier) is always LF-only.
    // Without this, a Windows clone whose checkout pre-dated
    // .gitattributes's `* text=auto eol=lf` would spuriously report
    // "stale" with a diff that is exclusively line endings. Mirror the
    // Go-side helper (cmd/generate-settings-registry/main.go's
    // normalizeLineEndings): collapse CRLF first, then any lone CR (rare
    // classic-Mac line endings, but cheap defense).
    const existingLF = normalizeLineEndings(existing);
    const generatedLF = normalizeLineEndings(generated);
    if (existingLF !== generatedLF) {
      console.error(
        "packages/api-client/src/index.ts is stale. Run npm run generate:api-client. (line-ending-normalized comparison)",
      );
      process.exit(1);
    }
  } else {
    await writeFile(outputPath, generated, "utf8");
  }
};

if (isMainModule(import.meta.url)) {
  await main();
}
