import { spawnSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, resolve } from "node:path";
import semver from "semver";

const mobile = new URL("../apps/mobile/", import.meta.url);
const requireFromMobile = createRequire(new URL("package.json", mobile));
const sdkPackageTypes = {
  react: "dependencies",
  "react-dom": "dependencies",
  "react-native": "dependencies",
  typescript: "devDependencies",
};

try {
  process.exitCode = await checkInstalledExpo();
} catch (error) {
  console.error(`Could not verify Expo SDK compatibility: ${error.message}`);
  process.exitCode = 2;
}

async function checkInstalledExpo() {
  const manifestPath = requireFromMobile.resolve("expo/package.json");
  const manifest = JSON.parse(readFileSync(manifestPath, "utf8"));
  const cli = resolve(dirname(manifestPath), manifest.bin.expo);
  const result = spawnSync(
    process.execPath,
    [cli, "install", "--check", "--json"],
    {
      cwd: mobile,
      encoding: "utf8",
      stdio: ["ignore", "pipe", "pipe", "pipe"],
      timeout: 45_000,
      env: {
        ...process.env,
        CI: "1",
        EXPO_LOCAL: "0",
        EXPO_OFFLINE: "0",
        EXPO_NO_CACHE: "1",
        EXPO_STAGING: "0",
        FORCE_COLOR: "0",
        LOG_EVENTS: "3",
      },
    },
  );
  if (result.stderr) process.stderr.write(result.stderr);
  if (result.error) throw result.error;

  // Expo can return a successful JSON verdict after falling back to local data.
  const fallback =
    /using local dependency map|dependency validation is unreliable in offline-mode|dependency validation might be unreliable when using canary SDK versions/i;
  if (fallback.test(`${result.stdout}\n${result.stderr}`)) {
    throw new Error("Expo reported incomplete version data");
  }
  const sdkVersion = verifySdkVersionCoverage(result.output[3]);
  const report = JSON.parse(result.stdout);
  if (!Array.isArray(report.dependencies)) {
    throw new Error("Expo did not return a valid dependency verdict");
  }
  const compatible = report.dependencies.length === 0;
  if (
    report.upToDate !== compatible ||
    result.status !== (compatible ? 0 : 1)
  ) {
    throw new Error("Expo did not return a valid dependency verdict");
  }
  for (const mismatch of await findPublishedSdkMismatches(sdkVersion)) {
    if (
      !report.dependencies.some(
        (item) => item.packageName === mismatch.packageName,
      )
    ) {
      report.dependencies.push(mismatch);
    }
  }
  report.upToDate = report.dependencies.length === 0;
  console.log(JSON.stringify(report, null, 2));
  return report.upToDate ? 0 : 1;
}

function verifySdkVersionCoverage(eventStream) {
  if (!eventStream?.trim()) throw new Error("Expo did not report SDK coverage");
  let events;
  try {
    events = eventStream
      .trim()
      .split("\n")
      .map((line) => JSON.parse(line));
  } catch {
    throw new Error("Expo reported malformed SDK coverage");
  }
  if (!events.every((event) => typeof event?._e === "string")) {
    throw new Error("Expo reported malformed SDK coverage");
  }
  if (events.some((event) => event._e === "doctor:sdk_version_not_found")) {
    throw new Error("Expo's version matrix omitted the project's SDK");
  }

  // A partial SDK response can leave Expo with no requirement for a package.
  // Verify coverage of the mobile runtime and the TypeScript SDK constraint.
  const coverage = events.find(
    (event) => event._e === "doctor:validate_known_versions",
  );
  const coveredPackages = Array.isArray(coverage?.packages)
    ? coverage.packages
    : [];
  const missingPackages = Object.keys(sdkPackageTypes).filter(
    (name) => !coveredPackages.includes(name),
  );
  if (missingPackages.length > 0) {
    throw new Error(
      `Expo did not report version coverage for ${missingPackages.join(", ")}`,
    );
  }
  const sdkVersion = events.find(
    (event) => event._e === "doctor:validate_checking_deps",
  )?.sdkVersion;
  if (!/^\d+\.\d+\.\d+$/.test(sdkVersion ?? "")) {
    throw new Error("Expo did not identify the project's SDK");
  }
  return sdkVersion;
}

async function findPublishedSdkMismatches(sdkVersion) {
  // The CLI coverage event reports keys even when the corresponding version
  // ranges are missing. Verify the requirements and installed versions together.
  const response = await fetch("https://api.expo.dev/v2/versions/latest", {
    signal: AbortSignal.timeout(10_000),
  });
  if (!response.ok) {
    throw new Error(`Expo's SDK matrix returned HTTP ${response.status}`);
  }
  const matrix = await response.json();
  const sdk = matrix?.data?.sdkVersions?.[sdkVersion];
  const ranges = {
    react: sdk?.facebookReactVersion,
    "react-dom": sdk?.facebookReactVersion,
    "react-native": sdk?.facebookReactNativeVersion,
    typescript: sdk?.relatedPackages?.typescript,
  };
  const mismatches = [];
  for (const [packageName, range] of Object.entries(ranges)) {
    if (
      typeof range !== "string" ||
      range.trim() === "" ||
      !semver.validRange(range)
    ) {
      throw new Error(
        `Expo's SDK ${sdkVersion} matrix has no valid ${packageName} range`,
      );
    }
    const actualVersion = requireFromMobile(
      `${packageName}/package.json`,
    ).version;
    if (!semver.valid(actualVersion)) {
      throw new Error(
        `The installed mobile ${packageName} package has no valid version`,
      );
    }
    if (!semver.satisfies(actualVersion, range, { includePrerelease: true })) {
      mismatches.push({
        packageName,
        packageType: sdkPackageTypes[packageName],
        expectedVersionOrRange: range,
        actualVersion,
      });
    }
  }
  return mismatches;
}
