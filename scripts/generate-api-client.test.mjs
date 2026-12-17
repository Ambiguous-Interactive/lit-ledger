#!/usr/bin/env node
import test from "node:test";
import assert from "node:assert/strict";

import {
  VOID_RESPONSE_TYPE,
  normalizeLineEndings,
  operationPathParameters,
  operationQueryParameters,
  operationRows,
  operationResponseType,
  requestPathSource,
  successResponseStatus,
} from "./generate-api-client.mjs";

const jsonResponse = (ref) => ({
  content: { "application/json": { schema: { $ref: ref } } },
});

// Data-driven coverage of operationResponseType's success-response selection:
// a 200/201 JSON $ref maps to its type name, a bodyless 2xx maps to void, a 2xx
// JSON response without a component $ref throws, and a route with no 2xx throws.
const cases = [
  {
    name: "200 JSON ref resolves to the component type",
    operation: {
      operationId: "getProfile",
      responses: {
        200: jsonResponse("#/components/schemas/ProfileResponse"),
        401: { description: "Unauthorized" },
      },
    },
    expected: "ProfileResponse",
  },
  {
    name: "201 JSON ref resolves to the component type",
    operation: {
      operationId: "createInvitation",
      responses: {
        201: jsonResponse("#/components/schemas/CreateInvitationResponse"),
      },
    },
    expected: "CreateInvitationResponse",
  },
  {
    name: "204 with no body resolves to void",
    operation: {
      operationId: "deleteAccount",
      responses: {
        204: { description: "No content." },
        401: { description: "Unauthorized" },
        409: { description: "Conflict" },
      },
    },
    expected: VOID_RESPONSE_TYPE,
  },
  {
    name: "an EPUB binary response maps to a native Response",
    operation: {
      operationId: "downloadBookEPUBAsset",
      responses: {
        200: {
          content: {
            "application/epub+zip": {
              schema: { type: "string", format: "binary" },
            },
          },
        },
      },
    },
    expected: "Response",
  },
  {
    name: "lowest 2xx wins when several success statuses are declared",
    operation: {
      operationId: "ambiguousSuccess",
      responses: {
        202: jsonResponse("#/components/schemas/AcceptedResponse"),
        200: jsonResponse("#/components/schemas/OkResponse"),
      },
    },
    expected: "OkResponse",
  },
  {
    name: "2xx JSON response without a $ref throws",
    operation: {
      operationId: "inlineSchema",
      responses: {
        200: {
          content: { "application/json": { schema: { type: "object" } } },
        },
      },
    },
    throws: /200 JSON response must reference a component schema/,
  },
  {
    name: "no 2xx response throws",
    operation: {
      operationId: "noSuccess",
      responses: {
        401: { description: "Unauthorized" },
        500: { description: "Server error" },
      },
    },
    throws: /must declare a 2xx success response/,
  },
];

for (const testCase of cases) {
  test(`operationResponseType: ${testCase.name}`, () => {
    if (testCase.throws) {
      assert.throws(
        () => operationResponseType(testCase.operation),
        testCase.throws,
      );
      return;
    }
    assert.equal(operationResponseType(testCase.operation), testCase.expected);
  });
}

test("successResponseStatus prefers the lowest 2xx code", () => {
  assert.equal(
    successResponseStatus({ responses: { 204: {}, 200: {}, 201: {} } }),
    "200",
  );
  assert.equal(
    successResponseStatus({ responses: { 401: {}, 500: {} } }),
    undefined,
  );
});

test("operationQueryParameters supports optional integer and string query params", () => {
  assert.deepEqual(
    operationQueryParameters("/api/audit/events", "get", {
      parameters: [
        {
          name: "limit",
          in: "query",
          required: false,
          schema: { type: "integer" },
        },
        {
          name: "eventType",
          in: "query",
          required: false,
          schema: { type: "string" },
        },
      ],
    }),
    [
      {
        name: "limit",
        variableName: "limit",
        tsType: "number",
        required: false,
      },
      {
        name: "eventType",
        variableName: "eventType",
        tsType: "string",
        required: false,
      },
    ],
  );
});

test("operationQueryParameters supports required integer and string query params", () => {
  assert.deepEqual(
    operationQueryParameters("/api/library-memberships", "get", {
      parameters: [
        {
          name: "libraryId",
          in: "query",
          required: true,
          schema: { type: "integer" },
        },
        {
          name: "filter",
          in: "query",
          required: true,
          schema: { type: "string" },
        },
      ],
    }),
    [
      {
        name: "libraryId",
        variableName: "libraryId",
        tsType: "number",
        required: true,
      },
      {
        name: "filter",
        variableName: "filter",
        tsType: "string",
        required: true,
      },
    ],
  );
});

test("operationQueryParameters rejects unsupported query param types", () => {
  assert.throws(
    () =>
      operationQueryParameters("/api/audit/events", "get", {
        parameters: [
          {
            name: "active",
            in: "query",
            required: false,
            schema: { type: "boolean" },
          },
        ],
      }),
    /only supports integer and string query parameters/,
  );
});

test("operationRows rejects path-level parameters with operation-level diagnostic", () => {
  assert.throws(
    () =>
      operationRows({
        paths: {
          "/api/books/{id}": {
            parameters: [
              {
                name: "id",
                in: "path",
                required: true,
                schema: { type: "integer" },
              },
            ],
            get: {
              operationId: "getBook",
              responses: {
                200: jsonResponse("#/components/schemas/BookResponse"),
              },
            },
          },
        },
      }),
    /only supports operation-level header, query and path parameters/,
  );
});

test("operationPathParameters maps required integer and string path params", () => {
  assert.deepEqual(
    operationPathParameters("/api/books/{id}/formats/{format}", "get", {
      parameters: [
        {
          name: "id",
          in: "path",
          required: true,
          schema: { type: "integer" },
        },
        {
          name: "format",
          in: "path",
          required: true,
          schema: { type: "string" },
        },
      ],
    }),
    [
      { name: "id", variableName: "id", tsType: "number" },
      { name: "format", variableName: "format", tsType: "string" },
    ],
  );
});

test("operationPathParameters rejects optional, mistyped and orphaned path params", () => {
  const optional = {
    paths: ["/api/books/{id}"],
    parameters: [
      { name: "id", in: "path", required: false, schema: { type: "integer" } },
    ],
  };
  assert.throws(
    () =>
      operationPathParameters(optional.paths[0], "get", {
        parameters: optional.parameters,
      }),
    /path parameters are always required/,
  );
  assert.throws(
    () =>
      operationPathParameters("/api/books/{id}", "get", {
        parameters: [
          {
            name: "id",
            in: "path",
            required: true,
            schema: { type: "boolean" },
          },
        ],
      }),
    /only supports integer and string query parameters/,
  );
  assert.throws(
    () =>
      operationPathParameters("/api/books/{bookId}", "get", {
        parameters: [
          {
            name: "id",
            in: "path",
            required: true,
            schema: { type: "integer" },
          },
        ],
      }),
    /path template does not contain/,
  );
});

test("operationRows supports an operation-level path parameter end to end", () => {
  const rows = operationRows({
    paths: {
      "/api/books/{id}": {
        get: {
          operationId: "getBook",
          parameters: [
            {
              name: "id",
              in: "path",
              required: true,
              schema: { type: "integer" },
            },
          ],
          responses: {
            200: jsonResponse("#/components/schemas/BookDetailResponse"),
          },
        },
      },
    },
  });
  assert.deepEqual(rows, [
    {
      method: "GET",
      functionName: "getBook",
      path: "/api/books/{id}",
      pathParameters: [{ name: "id", variableName: "id", tsType: "number" }],
      headerParameters: [],
      queryParameters: [],
      requestType: undefined,
      responseType: "BookDetailResponse",
    },
  ]);
});

// normalizeLineEndings is the autocrlf-immunity helper that the --check
// path uses to compare the on-disk client to a fresh generation. These
// tests pin its contract directly (a) so the Windows-clone failure mode
// the helper was added to fix cannot silently regress, and (b) so the
// lone-CR (classic-Mac) defense-in-depth pass is covered alongside the
// common CRLF path. The Go-side mirror in
// cmd/generate-settings-registry/main_test.go's TestCheckModeIgnoresCRLFOnDisk
// pins the symmetric helper for the settings registry generator.
test("normalizeLineEndings: CRLF on-disk file is byte-equal-after-normalization to the LF generator output", () => {
  const lfBody =
    "// Generated by scripts/generate-api-client.mjs from docs/openapi.yaml.\n" +
    "export const apiPaths = [] as const;\n";
  const crlfBody = lfBody.replace(/\n/g, "\r\n");

  assert.notEqual(
    lfBody,
    crlfBody,
    "precondition: LF and CRLF strings should differ before normalization",
  );
  assert.equal(
    normalizeLineEndings(crlfBody),
    normalizeLineEndings(lfBody),
    "CRLF on-disk file must compare equal to the LF generator output after normalization",
  );
  // Idempotence: an already-LF input is unchanged. Catches a regression
  // that introduces a "every \n becomes \r\n then \n" double-pass bug.
  assert.equal(normalizeLineEndings(lfBody), lfBody);
});

test("normalizeLineEndings: genuine content drift still fails the --check comparison after normalization", () => {
  const lfBody =
    "// Generated by scripts/generate-api-client.mjs from docs/openapi.yaml.\n" +
    'export const apiPaths = ["/api/profile"] as const;\n';
  // Drift case A: pure LF, different content.
  const driftedLF = lfBody.replace("/api/profile", "/api/profile/v2");
  assert.notEqual(
    normalizeLineEndings(lfBody),
    normalizeLineEndings(driftedLF),
    "normalization must not mask LF-only content drift",
  );
  // Drift case B: CRLF on disk with different content. The Windows clone
  // failure mode AND a genuine staleness — the trip-wire must still fire.
  const driftedCRLF = driftedLF.replace(/\n/g, "\r\n");
  assert.notEqual(
    normalizeLineEndings(lfBody),
    normalizeLineEndings(driftedCRLF),
    "normalization must not mask content drift just because the on-disk file is CRLF",
  );
});

test("normalizeLineEndings: lone CR (classic Mac line endings) collapses to LF", () => {
  // Defense-in-depth pass after CRLF collapse: a lone \r (rare but cheap
  // to handle) must also map to \n so the comparison is symmetric with
  // the Go-side helper, which does the same two-pass replacement.
  const crBody = "line1\rline2\rline3\r";
  const lfBody = "line1\nline2\nline3\n";
  assert.equal(normalizeLineEndings(crBody), lfBody);

  // Mixed CRLF + lone CR (paranoid case: a file edited on Windows then
  // touched by a classic-Mac tool). Both passes apply; result is LF-only.
  const mixedBody = "header\r\nbody1\rbody2\r\nfooter\r";
  assert.equal(
    normalizeLineEndings(mixedBody),
    "header\nbody1\nbody2\nfooter\n",
  );
});

test("requestPathSource composes withPath into withQuery for path+query operations", () => {
  // `withPath` substitutes the path parameters and returns a plain string,
  // so the emitted `withQuery` accepts one: a required path id plus an
  // optional query language must type-check without a literal path.
  const source = requestPathSource({
    path: "/api/books/{id}/translations",
    pathParameters: [{ name: "id", variableName: "id" }],
    queryParameters: [{ name: "language", variableName: "language" }],
  });
  assert.equal(
    source,
    'withQuery(withPath("/api/books/{id}/translations", { "id": id }), { "language": query.language })',
  );
});
