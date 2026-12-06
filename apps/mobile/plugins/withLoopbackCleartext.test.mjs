import { mkdtemp, readFile, rm } from "node:fs/promises";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, expect, test } from "vitest";

import { normalizeServerBaseUrl } from "../src/auth/api";

const require = createRequire(import.meta.url);
const {
  LOOPBACK_CLEARTEXT_HOSTS,
  writeReleaseNetworkSecurityConfig,
} = require("./withLoopbackCleartext.js");
const appJson = require("../app.json");

const roots = [];
afterEach(async () => {
  await Promise.all(
    roots.splice(0).map((root) => rm(root, { recursive: true, force: true })),
  );
});

test("app.json applies the plugin at prebuild", () => {
  expect(appJson.expo.plugins).toContain("./plugins/withLoopbackCleartext");
});

test("release builds permit cleartext only to loopback hosts", async () => {
  const root = await mkdtemp(join(tmpdir(), "loopback-cleartext-"));
  roots.push(root);

  await writeReleaseNetworkSecurityConfig(root);

  const release = join(root, "app", "src", "release");
  const manifest = await readFile(join(release, "AndroidManifest.xml"), "utf8");
  expect(manifest).toContain(
    'android:networkSecurityConfig="@xml/network_security_config"',
  );
  const config = await readFile(
    join(release, "res", "xml", "network_security_config.xml"),
    "utf8",
  );
  expect(config.match(/cleartextTrafficPermitted="[^"]*"/g)).toEqual([
    'cleartextTrafficPermitted="true"',
  ]);
  const domains = [
    ...config.matchAll(/<domain includeSubdomains="false">([^<]+)<\/domain>/g),
  ].map((match) => match[1]);
  expect(domains).toEqual(["localhost", "127.0.0.1"]);
  expect(config).not.toContain("base-config");
});

test("every cleartext host is one the app accepts over http", () => {
  for (const host of LOOPBACK_CLEARTEXT_HOSTS) {
    expect(normalizeServerBaseUrl(`http://${host}:8080`)).toBe(
      `http://${host}:8080`,
    );
  }
  expect(() => normalizeServerBaseUrl("http://10.0.2.2:8080")).toThrow(/https/);
});
