import { defineConfig, devices } from "@playwright/test";

// Bound each browser test independently of stack provisioning.
const TEST_TIMEOUT_MS = 120_000;

export default defineConfig({
  testDir: "./test/playwright",
  timeout: TEST_TIMEOUT_MS,
  workers: 1,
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
      testMatch: "**/screenshots/*.spec.ts",
      use: { trace: "off" },
    },
    { name: "e2e", testMatch: "**/tests/*.spec.ts" },
  ],
});
