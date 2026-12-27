import { randomUUID } from "node:crypto";
import { test, expect } from "../fixtures/echo";
import { reportMeasuredRun } from "../fixtures/execution";
import { seedScreenshots } from "../screenshots/seed";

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
  await expect(page.locator(".signal-overview")).toBeVisible();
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
  const table = history.locator(".execution-table");
  await expect(table.getByText("Failed", { exact: true })).toBeVisible();
  await expect(
    table.getByText("Success", { exact: true }).first(),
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
  const legend = chart.getByRole("group", { name: "Chart legend" });
  await expect(chart.locator(".duration-summary")).toContainText(
    "2 of 2 measured",
  );
  await expect(
    legend.getByText("Period median", { exact: true }),
  ).toBeVisible();
  await expect(legend.getByText("P95", { exact: true })).toBeVisible();
  await expect(legend.getByText("Success", { exact: true })).toBeVisible();
  await expect(legend.getByText("Failed", { exact: true })).toBeVisible();
  await expect(
    legend.getByText("Runtime anomaly", { exact: true }),
  ).toBeVisible();
  await expect(
    legend.getByText("Runtime baseline", { exact: true }),
  ).toHaveCount(0);
  await expect(
    chart.locator("[data-duration-point] .duration-marker-success"),
  ).toHaveCount(1);
  await expect(
    chart.locator("[data-duration-point] .duration-marker-failed"),
  ).toHaveCount(1);
  const plotBounds = await chart.locator(".duration-plot").boundingBox();
  const legendBounds = await legend.boundingBox();
  expect(legendBounds!.y).toBeGreaterThanOrEqual(
    plotBounds!.y + plotBounds!.height,
  );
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

// Use the editor and real completion reports; only the initial measurements are seeded.
test("detect degraded runtime without marking a successful signal missing", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  await page
    .getByRole("link", { name: "Database backup", exact: true })
    .click();
  await page.getByRole("link", { name: "Edit signal", exact: true }).click();
  const editor = page.getByRole("dialog", { name: "Edit signal" });
  const monitoring = editor.getByText("Execution monitoring", { exact: true });
  const degradation = editor.getByText("Runtime degradation", { exact: true });
  const runtime = editor.locator('input[name="max_runtime"]');
  const percent = editor.locator('input[name="degradation_percent"]');
  const minimum = editor.locator('input[name="degradation_minimum"]');
  const consecutive = editor.locator('input[name="degradation_consecutive"]');
  await expect(runtime).toBeHidden();
  await expect(percent).toBeHidden();
  await monitoring.click();
  await expect(runtime).toBeVisible();
  await expect(percent).toBeHidden();
  await degradation.click();
  await expect(percent).toBeVisible();
  await monitoring.click();
  await expect(runtime).toBeHidden();
  await expect(percent).toBeVisible();
  await percent.fill("50");
  await minimum.fill("10s");
  await consecutive.fill("2");
  // Collapsing the section must not omit its settings from the submitted form.
  await degradation.click();
  await expect(percent).toBeHidden();
  await editor.getByRole("button", { name: "Save changes" }).click();
  await expect(page.locator("#signal-editor")).toHaveCount(0);
  await page.getByRole("link", { name: "Edit signal", exact: true }).click();
  await degradation.click();
  await expect(percent).toHaveValue("50");
  await expect(minimum).toHaveValue("10s");
  await expect(consecutive).toHaveValue("2");
  await editor.getByRole("button", { name: "Close signal editor" }).click();
  await expect(page.locator("#signal-editor")).toHaveCount(0);
  const ping = await page
    .getByRole("button", { name: "Copy ping URL", exact: true })
    .getAttribute("data-copy");
  if (!ping) throw new Error("Missing signal ping URL");
  await stack.execPostgres(`
INSERT INTO signal_runs (signal_id, run_id, started_at, finished_at, outcome, exit_code)
SELECT id, gen_random_uuid(), now() - make_interval(mins => n) - interval '30 seconds',
    now() - make_interval(mins => n), 'success', 0
FROM signals CROSS JOIN generate_series(1,10) AS n
WHERE ping_alias = 'database-backup';
`);
  await reportMeasuredRun(page, stack, ping, 75);
  await reportMeasuredRun(page, stack, ping, 90);
  await page.reload();
  await expect(page.locator(".overview-status")).toHaveText(
    "Active",
  );
  await expect(
    page
      .locator(".signal-overview .overview-card")
      .filter({ has: page.getByRole("heading", { name: "Status", exact: true }) })
      .getByText("Degraded runtime", { exact: true }),
  ).toBeVisible();
  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Executions", exact: true })
    .click();
  const history = page.getByRole("region", { name: "Execution history" });
  await expect(
    history.locator(".execution-table .execution-warning"),
  ).toHaveCount(2);
  await expect(history.locator(".execution-success").first()).toBeVisible();
  const chart = history.getByRole("region", { name: "Execution duration" });
  await expect(
    chart.getByText("Runtime baseline", { exact: true }),
  ).toBeVisible();
  await expect(
    chart.locator("[data-duration-point] .duration-marker-anomaly"),
  ).toHaveCount(2);
  const baseline = chart.locator("[data-duration-baseline]");
  await expect(baseline).toHaveAttribute("d", /M.*L/);
  await chart.getByRole("combobox").selectOption("time");
  await expect(baseline).toHaveAttribute("d", /M.*L/);
  await reportMeasuredRun(page, stack, ping, 30);
  await page.reload();
  await expect(page.getByText("Degraded runtime", { exact: true })).toHaveCount(
    0,
  );
  await expect(page.locator(".overview-status")).toHaveText(
    "Active",
  );
});

// Reset through the real browser action, keeping the previously measured chart intact.
test("reset a degraded runtime baseline without deleting history", async ({
  page,
  stack,
}) => {
  await seedScreenshots(page, stack);
  await page
    .getByRole("link", { name: "Database backup", exact: true })
    .click();
  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Executions", exact: true })
    .click();
  await page.getByRole("link", { name: "7d", exact: true }).click();
  const chart = page.getByRole("region", { name: "Execution duration" });
  const reset = chart.getByRole("button", { name: "Reset baseline" });
  await expect(
    page.getByText("Degraded runtime", { exact: true }),
  ).toBeVisible();
  const anomalies = page.locator(".execution-table .execution-warning");
  await expect(anomalies).toHaveCount(3);
  await reset.click();
  const dialog = page.getByRole("dialog", { name: "Reset runtime baseline?" });
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  await expect(
    page.getByText("Degraded runtime", { exact: true }),
  ).toBeVisible();
  await reset.click();
  await dialog.getByRole("button", { name: "Reset baseline" }).click();
  await expect(page).toHaveURL(/\?runs=7d&tab=executions$/);
  await expect(page.getByText("Degraded runtime", { exact: true })).toHaveCount(
    0,
  );
  await expect(page.locator(".overview-status")).toHaveText(
    "Active",
  );
  await expect(anomalies).toHaveCount(3);
  await expect(
    chart.getByText("Runtime baseline", { exact: true }),
  ).toBeVisible();
  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Activity", exact: true })
    .click();
  await expect(
    page.getByText("Runtime baseline reset", { exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText("Runtime recovered", { exact: true }),
  ).toHaveCount(0);
});
