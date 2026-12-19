import { expect, type Page } from "@playwright/test";
import { setup } from "../fixtures/seed";
import type { EchoStack } from "../fixtures/stack";

// Open a seeded signal from the requested dashboard.
export async function openSignal(
  page: Page,
  title: string,
  dashboard = "/",
): Promise<void> {
  await page.goto(dashboard);
  await page.getByRole("link", { name: title, exact: true }).click();
  await expect(
    page.getByRole("heading", { name: title, exact: true }),
  ).toBeVisible();
}

// Publish through the manager form so captures exercise real sharing and generated URLs.
export async function publishSignal(page: Page, title: string): Promise<void> {
  await openSignal(page, title);
  await page.getByRole("link", { name: "Sharing", exact: true }).click();
  await page
    .getByRole("combobox", { name: "Visibility", exact: true })
    .selectOption("public");
  await page.getByLabel("Public label", { exact: true }).fill(title);
  await page.getByRole("button", { name: "Save visibility" }).click();
  await expect(
    page.getByRole("link", { name: "Group page", exact: true }),
  ).toBeVisible();
}

// Populate the curated shared fixture and verify the screenshot dashboard.
export async function seedScreenshots(
  page: Page,
  stack: EchoStack,
): Promise<void> {
  await setup(page, stack);
  await stack.seed("screenshots");
  await verifyScreenshotDashboard(page);
}

// Validate the exact six-signal dashboard only in the disposable screenshot fixture.
async function verifyScreenshotDashboard(page: Page): Promise<void> {
  await page.goto("/", { waitUntil: "load" });
  await expect(
    page.locator("#signal-status tbody tr[data-status]"),
  ).toHaveCount(6);
  for (const [name, count] of Object.entries({
    total: 6,
    active: 3,
    missing: 1,
    waiting: 1,
    paused: 1,
  })) {
    await expect(page.locator(`[data-count="${name}"]`)).toHaveText(
      String(count),
    );
  }
  const running = page.locator("#signal-status tbody tr").filter({
    has: page.getByRole("link", { name: "Search index", exact: true }),
  });
  await expect(running.locator(".execution-running")).toContainText(
    "1 running",
  );
}
