import { randomUUID } from "node:crypto";
import { test, expect } from "../fixtures/echo";

// Install the clock before the dashboard fixture navigates to the application.
test.beforeEach(async ({ page }) => {
  await page.clock.install();
});

test("track concurrent runs and display execution statistics", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  const backup = page.getByRole("link", {
    name: "Database backup",
    exact: true,
  });
  await backup.click();
  await page.getByRole("link", { name: "Edit signal", exact: true }).click();
  await page.getByText("Execution monitoring", { exact: true }).click();
  await page.locator('input[name="max_runtime"]').fill("2h");
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(page).toHaveURL(/\/signals\/database-backup\?tab=overview$/);
  const ping = await page
    .getByRole("button", { name: "Copy ping URL", exact: true })
    .getAttribute("data-copy");
  if (!ping) throw new Error("Missing signal ping URL");
  expect(new URL(ping).origin).toBe(stack.ingestionOrigin);
  const rid = randomUUID();
  const other = randomUUID();
  expect((await page.request.post(`${ping}/start?rid=${rid}`)).status()).toBe(
    200,
  );
  expect((await page.request.post(`${ping}/start?rid=${other}`)).status()).toBe(
    200,
  );
  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Executions", exact: true })
    .click();
  await expect(page).toHaveURL(/tab=executions/);
  await expect(page.locator(".signal-overview")).toHaveCount(0);
  await expect(page.locator("[data-history]")).toHaveCount(0);
  const history = page.getByRole("region", { name: "Execution history" });
  await expect(history.getByText("Running", { exact: true })).toHaveCount(2);
  expect((await page.request.post(`${ping}/9?rid=${other}`)).status()).toBe(
    200,
  );
  expect((await page.request.post(`${ping}/0?rid=${rid}`)).status()).toBe(200);
  // Advance the actual browser refresh timer without waiting ten real seconds.
  await page.waitForLoadState("load");
  await page.clock.fastForward(10_000);
  await expect(
    page.getByText("Non-zero exit code (9)", { exact: true }).first(),
  ).toBeVisible();
  await expect(history.getByText("Failed", { exact: true })).toBeVisible();
  await expect(
    history.getByText("Success", { exact: true }).first(),
  ).toBeVisible();
  await history.getByRole("link", { name: "24h", exact: true }).click();
  await expect(page).toHaveURL(/runs=24h/);
  await expect(
    history.getByRole("img", { name: /Runtime chart/ }),
  ).toBeVisible();
  await expect(
    history.getByRole("link", { name: "24h", exact: true }),
  ).toHaveAttribute("aria-current", "true");
  const chart = history.getByRole("region", { name: "Execution duration" });
  const spacing = chart.getByRole("combobox");
  const inspector = chart.getByRole("slider");
  await expect(spacing).toHaveValue("run");
  await expect(inspector).toHaveAttribute("aria-valuenow", "2");
  await inspector.press("ArrowLeft");
  await expect(inspector).toHaveAttribute(
    "aria-valuetext",
    /Run 1 of 2.*Failed/,
  );
  await spacing.selectOption("time");
  await expect(chart.getByText("24h ago")).toBeVisible();

  const details = history.locator("[data-execution-details]");
  await expect(details).not.toHaveAttribute("open", "");
  await details.locator("summary").click();
  await expect(details).toHaveAttribute("open", "");
  const later = randomUUID();
  expect((await page.request.post(`${ping}/start?rid=${later}`)).status()).toBe(
    200,
  );
  await page.waitForLoadState("load");
  await page.clock.fastForward(10_000);
  await expect(history.getByText("Running", { exact: true })).toHaveCount(1);
  await expect(details).toHaveAttribute("open", "");
  await expect(spacing).toHaveValue("time");
  await page.reload();
  await expect(
    history.getByRole("link", { name: "24h", exact: true }),
  ).toHaveAttribute("aria-current", "true");
});

// A waiting signal should show an actionable empty state, not empty statistics.
test("show an execution empty state", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  await page.getByRole("link", { name: "Weekly report", exact: true }).click();
  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Executions", exact: true })
    .click();
  const history = page.getByRole("region", { name: "Execution history" });
  await expect(
    history.getByRole("heading", { name: "No executions recorded" }),
  ).toBeVisible();
  await expect(history.locator(".execution-statistics")).toHaveCount(0);
  await expect(
    history.getByRole("button", { name: "Copy start URL" }),
  ).toHaveAttribute(
    "data-copy",
    `${stack.ingestionOrigin}/ping/weekly-report/start`,
  );
  await expect(history.getByRole("img", { name: /Runtime chart/ })).toHaveCount(
    0,
  );
});
