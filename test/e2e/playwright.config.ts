import { defineConfig, devices } from "@playwright/test";

// Bound each browser test independently of stack provisioning.
const TEST_TIMEOUT_MS = 120_000;

export default defineConfig({
  testDir: ".",
  outputDir: "../../test-results",
  timeout: TEST_TIMEOUT_MS,
  globalSetup: "./fixtures/global-setup.ts",
  // Keep CI memory usage bounded while allowing faster local runs.
  workers: process.env.CI ? 2 : 4,
  fullyParallel: true,
  forbidOnly: Boolean(process.env.CI),
  reporter: "list",
  use: {
    ...devices["Desktop Chrome"],
    viewport: { width: 1440, height: 850 },
    deviceScaleFactor: 1,
    colorScheme: "light",
    locale: "en-US",
    timezoneId: "UTC",
    reducedMotion: "reduce",
    trace: "off",
  },
  projects: [
    {
      name: "screenshots",
      fullyParallel: false,
      workers: 1,
      testMatch: "**/screenshots/*.spec.ts",
      use: { trace: "off" },
    },
    { name: "e2e", testMatch: "**/tests/*.spec.ts" },
    {
      name: "demo",
      testMatch: "**/demo/*.spec.ts",
      workers: 1,
      fullyParallel: false,
      timeout: 600_000,
      retries: 0,
    },
  ],
});
