#!/usr/bin/env node
import assert from "node:assert/strict";

import {
  createRecoverySession,
  downloadBookEPUBAsset,
  listInvitations,
  stageUploadSessionContent,
} from "../packages/api-client/dist/index.js";

const responseBody = {
  data: {
    user: {
      id: 1,
      displayName: "Admin",
      status: "active",
      createdAt: "2026-01-01T00:00:00Z",
      updatedAt: "2026-01-01T00:00:00Z",
    },
    session: {
      id: 1,
      userId: 1,
      expiresAt: "2026-01-01T00:15:00Z",
      createdAt: "2026-01-01T00:00:00Z",
      updatedAt: "2026-01-01T00:00:00Z",
    },
    instanceAdmin: true,
    sessionToken: "session",
  },
};

async function capturedHeaders(inputHeaders) {
  let captured;
  await createRecoverySession("new-token", {
    headers: inputHeaders,
    fetch: async (_url, init) => {
      captured = init?.headers;
      return new Response(JSON.stringify(responseBody), { status: 201 });
    },
  });
  return captured;
}

function assertSingleRecoveryHeader(headers) {
  assert.ok(headers && typeof headers === "object" && !Array.isArray(headers));
  const entries = Object.entries(headers);
  const recoveryEntries = entries.filter(
    ([name]) => name.toLowerCase() === "x-recovery-token",
  );
  assert.deepEqual(recoveryEntries, [["X-Recovery-Token", "new-token"]]);
}

assertSingleRecoveryHeader(
  await capturedHeaders({ "x-recovery-token": "old-token" }),
);
assertSingleRecoveryHeader(
  await capturedHeaders([["x-recovery-token", "old-token"]]),
);
assertSingleRecoveryHeader(
  await capturedHeaders(new Headers({ "x-recovery-token": "old-token" })),
);

const crossRealmHeaders = Object.create(null);
Object.defineProperty(crossRealmHeaders, "forEach", {
  enumerable: false,
  value: (callback) => {
    callback("old-token", "x-recovery-token", crossRealmHeaders);
    callback("trace-1", "x-trace-id", crossRealmHeaders);
  },
});
assert.equal(crossRealmHeaders instanceof Headers, false);
assert.deepEqual({ ...crossRealmHeaders }, {});
assertSingleRecoveryHeader(await capturedHeaders(crossRealmHeaders));

let capturedURL;
await listInvitations(
  { limit: 25, offset: 50 },
  {
    fetch: async (url, _init) => {
      capturedURL = url;
      return new Response(
        JSON.stringify({ data: [], meta: { total: 0, limit: 25, offset: 50 } }),
        {
          status: 200,
        },
      );
    },
  },
);
assert.equal(capturedURL, "/api/auth/invitations?limit=25&offset=50");

const epub = new Uint8Array([1, 2, 3]);
const uploadId = "a09aa09a-81a1-4ba2-82a2-0123456789ab";
const download = await downloadBookEPUBAsset(
  { assetId: uploadId },
  {
    headers: { Authorization: "Bearer session", Range: "bytes=0-2" },
    fetch: async (url, init) => {
      assert.equal(url, `/api/book-epub-asset-download?assetId=${uploadId}`);
      const headers = new Headers(init.headers);
      assert.equal(headers.get("Authorization"), "Bearer session");
      assert.equal(headers.get("Range"), "bytes=0-2");
      return new Response(epub, {
        status: 206,
        headers: { "Content-Range": "bytes 0-2/5" },
      });
    },
  },
);
assert.equal(download.status, 206);
assert.equal(download.headers.get("Content-Range"), "bytes 0-2/5");
assert.equal(download.bodyUsed, false);
assert.deepEqual(new Uint8Array(await download.arrayBuffer()), epub);

for (const original of [
  new Response(null, { status: 304, headers: { ETag: '"asset"' } }),
  new Response("invalid range", {
    status: 416,
    headers: { "Content-Type": "text/plain", "Content-Range": "bytes */5" },
  }),
]) {
  const response = await downloadBookEPUBAsset(
    { assetId: uploadId },
    { fetch: async () => original },
  );
  assert.equal(response, original);
  assert.equal(response.bodyUsed, false);
  if (response.status === 304) {
    assert.equal(response.headers.get("ETag"), '"asset"');
  } else {
    assert.equal(response.status, 416);
    assert.equal(response.headers.get("Content-Range"), "bytes */5");
    assert.equal(await response.text(), "invalid range");
  }
}

const staged = { data: { id: uploadId, status: "uploaded" } };
const stagedResponse = await stageUploadSessionContent(
  epub,
  { libraryId: 2, uploadId },
  {
    headers: {
      authorization: "Bearer session",
      "content-type": "application/json",
    },
    fetch: async (url, init) => {
      assert.equal(
        url,
        `/api/upload-session-content?libraryId=2&uploadId=${uploadId}`,
      );
      assert.equal(init?.method, "PUT");
      assert.equal(init?.body, epub);
      const headers = new Headers(init?.headers);
      assert.equal(headers.get("authorization"), "Bearer session");
      assert.equal(headers.get("content-type"), "application/octet-stream");
      return Response.json(staged);
    },
  },
);
assert.deepEqual(stagedResponse, staged);
