// Lets release builds reach a server on the device's loopback interface over
// plain HTTP, as normalizeServerBaseUrl in src/auth/api.ts allows. Android
// refuses cleartext to every host by default, and the debug manifest that
// prebuild generates permits it to every host, so only release builds need
// this. Every other host still needs HTTPS.
//
// The files go in the release source set. A network security config in the
// main source set would replace the debug builds' blanket permission, which
// they need to load JavaScript from Metro on the development machine.
const fs = require("node:fs/promises");
const path = require("node:path");
const { withDangerousMod } = require("expo/config-plugins");

const LOOPBACK_CLEARTEXT_HOSTS = ["localhost", "127.0.0.1"];

const RELEASE_MANIFEST = `<manifest xmlns:android="http://schemas.android.com/apk/res/android">
    <application android:networkSecurityConfig="@xml/network_security_config" />
</manifest>
`;

function networkSecurityConfig(hosts) {
  const domains = hosts
    .map((host) => `        <domain includeSubdomains="false">${host}</domain>`)
    .join("\n");
  return `<?xml version="1.0" encoding="utf-8"?>
<network-security-config>
    <domain-config cleartextTrafficPermitted="true">
${domains}
    </domain-config>
</network-security-config>
`;
}

async function writeReleaseNetworkSecurityConfig(androidProjectRoot) {
  const releaseRoot = path.join(androidProjectRoot, "app", "src", "release");
  const xmlDir = path.join(releaseRoot, "res", "xml");
  await fs.mkdir(xmlDir, { recursive: true });
  await fs.writeFile(
    path.join(releaseRoot, "AndroidManifest.xml"),
    RELEASE_MANIFEST,
  );
  await fs.writeFile(
    path.join(xmlDir, "network_security_config.xml"),
    networkSecurityConfig(LOOPBACK_CLEARTEXT_HOSTS),
  );
}

function withLoopbackCleartext(config) {
  return withDangerousMod(config, [
    "android",
    async (modConfig) => {
      await writeReleaseNetworkSecurityConfig(
        modConfig.modRequest.platformProjectRoot,
      );
      return modConfig;
    },
  ]);
}

module.exports = withLoopbackCleartext;
module.exports.LOOPBACK_CLEARTEXT_HOSTS = LOOPBACK_CLEARTEXT_HOSTS;
module.exports.writeReleaseNetworkSecurityConfig =
  writeReleaseNetworkSecurityConfig;
