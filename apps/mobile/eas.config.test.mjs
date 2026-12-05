import { createRequire } from "node:module";
import { expect, test } from "vitest";

const require = createRequire(import.meta.url);
const eas = require("./eas.json");
const { dependencies = {} } = require("./package.json");

test("EAS defines the development, preview and production profiles", () => {
  expect(Object.keys(eas.build).sort()).toEqual([
    "development",
    "preview",
    "production",
  ]);
});

test("build numbers come from app.json because builds need no Expo account", () => {
  // ADR 0011: apps build on GitHub runners with expo prebuild and fastlane.
  // The remote version source lives on EAS servers.
  expect(eas.cli.appVersionSource).toBe("local");
});

test("development is a debug build for emulators, simulators and USB devices", () => {
  // Without expo-dev-client, a debug build loads JavaScript from Metro at a
  // host fixed at build time. The Android emulator reaches it at 10.0.2.2, a
  // USB device through `adb reverse tcp:8081 tcp:8081`, and the iOS simulator
  // on localhost. An iOS device build made elsewhere would look for Metro on
  // the build machine, so the iOS development build targets the simulator.
  expect(eas.build.development).toEqual({
    distribution: "internal",
    android: { gradleCommand: ":app:assembleDebug" },
    ios: { buildConfiguration: "Debug", simulator: true },
  });
});

test("a profile that needs expo-dev-client has it installed", () => {
  for (const [name, profile] of Object.entries(eas.build)) {
    if (profile.developmentClient) {
      expect(dependencies, name).toHaveProperty("expo-dev-client");
    }
  }
});

test("preview installs directly on devices and production targets the stores", () => {
  expect(eas.build.preview).toEqual({
    distribution: "internal",
    android: { buildType: "apk" },
  });
  expect(eas.build.production.distribution ?? "store").toBe("store");
  expect(eas.build.production.android?.buildType ?? "app-bundle").toBe(
    "app-bundle",
  );
});
