import { test as base, expect } from "@playwright/test";
import { withEchoStack, type AuthMode, type EchoStack } from "./stack";
import { setup, seed } from "./seed";

// Allow the disposable stack startup and teardown to finish.
const STACK_FIXTURE_TIMEOUT_MS = 600_000;

// Each test gets a fresh application and browser session; screenshots and E2E tests share the setup.
export const test = base.extend<{
  stack: EchoStack;
  dashboard: void;
  authMode: AuthMode;
  registration: boolean;
}>({
  authMode: ["local", { option: true }],
  registration: [true, { option: true }],
  stack: [
    async ({ authMode, registration }, use, testInfo) => {
      await withEchoStack(
        use,
        authMode,
        registration,
        () => testInfo.status !== testInfo.expectedStatus,
      );
    },
    { timeout: STACK_FIXTURE_TIMEOUT_MS },
  ],
  baseURL: async ({ stack }, use) => {
    await use(stack.origin);
  },
  dashboard: async ({ page, stack }, use) => {
    await setup(page, stack);
    await seed(page, stack);
    await page.goto("/", { waitUntil: "load" });
    await expect(
      page.locator("#signal-status tbody tr[data-status]"),
    ).toHaveCount(6);
    for (const [name, count] of Object.entries({
      total: 6,
      active: 4,
      missing: 1,
      waiting: 1,
    })) {
      await expect(page.locator(`[data-count="${name}"]`)).toHaveText(
        String(count),
      );
    }
    await use();
  },
});

export { expect };
