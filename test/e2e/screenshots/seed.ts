import { randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { expect, type Page } from "@playwright/test";
import { seed, setup, type SeedOptions } from "../fixtures/seed";
import { reportMeasuredRun } from "../fixtures/execution";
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

// Enable the execution features through the real signal editor.
async function configureSignal(
  page: Page,
  title: string,
  runtime: string,
  degradation = false,
  dashboard = "/",
): Promise<void> {
  await openSignal(page, title, dashboard);
  await page.getByRole("link", { name: "Edit signal", exact: true }).click();
  await page.getByText("Execution monitoring", { exact: true }).click();
  await page.locator('input[name="max_runtime"]').fill(runtime);
  if (degradation) {
    await page.getByText("Runtime degradation", { exact: true }).click();
    await page.locator('input[name="degradation_percent"]').fill("50");
    await page.locator('input[name="degradation_minimum"]').fill("10s");
    await page.locator('input[name="degradation_consecutive"]').fill("3");
  }
  await page.getByRole("switch", { name: "Store failure messages" }).check();
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(page.locator("#signal-editor")).toHaveCount(0);
  await expect(
    page.getByRole("heading", { name: title, exact: true }),
  ).toBeVisible();
}

// Insert illustrative historical completions into the current disposable PostgreSQL container.
async function seedHistory(stack: EchoStack): Promise<void> {
  const sql = await readFile(
    new URL("./seed-history.sql", import.meta.url),
    "utf8",
  );
  await stack.execPostgres(sql);
}

// Populate richer screenshot examples without changing the ordinary E2E fixtures.
export async function seedScreenshots(
  page: Page,
  stack: EchoStack,
  password?: string,
  receiverURL?: string,
): Promise<void> {
  await setup(page, stack, password);
  await seedExamples(page, stack, receiverURL);
  await verifyScreenshotDashboard(page);
}

// Seed the same execution examples in an authenticated local or disposable instance.
export async function seedExamples(
  page: Page,
  stack: EchoStack,
  receiverURL?: string,
  options: SeedOptions = {},
): Promise<void> {
  const dashboards = await seed(page, stack, receiverURL, options);
  const dashboard = (title: string): string =>
    options.groupPrefix ? (dashboards[title] ?? "/") : "/";
  await configureSignal(
    page,
    "Database backup",
    "2h",
    true,
    dashboard("Database backup"),
  );
  await configureSignal(
    page,
    "Nightly snapshots",
    "1h",
    false,
    dashboard("Nightly snapshots"),
  );
  await configureSignal(
    page,
    "Search index",
    "20m",
    false,
    dashboard("Search index"),
  );
  await seedHistory(stack);
  const backupPing = `${stack.ingestionOrigin}/ping/database-backup`;
  for (const seconds of [480, 540, 600]) {
    await reportMeasuredRun(page, stack, backupPing, seconds);
  }

  const failure = await page.request.post(
    `${stack.ingestionOrigin}/ping/nightly-snapshots/7`,
    {
      headers: { "Content-Type": "text/plain" },
      data: "Snapshot aborted: insufficient space on destination filesystem.",
    },
  );
  expect(failure.status()).toBe(200);
  const start = await page.request.post(
    `${stack.ingestionOrigin}/ping/search-index/start?rid=${randomUUID()}`,
  );
  expect(start.status()).toBe(200);

  await openSignal(
    page,
    "Certificate renewal",
    dashboard("Certificate renewal"),
  );
  await page.getByLabel("Pause duration").selectOption("ping");
  await page.getByRole("button", { name: "Pause", exact: true }).click();
  await expect(page.locator(".signal-detail-title .status")).toHaveText(
    "Paused",
  );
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
