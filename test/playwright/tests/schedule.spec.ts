import { test, expect } from "../fixtures/echo";

test("keep schedule fields consistent and automatically preview cron runs and deadlines", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page
    .getByRole("link", { name: "Database backup", exact: true })
    .click();
  await page.getByRole("link", { name: "Edit signal", exact: true }).click();

  const grace = page.locator('[name="grace-period"]');
  const interval = page.locator('[name="every"]');
  const cron = page.locator('[name="cron"]');
  const preview = page.locator("[data-preview-runs]");
  const runs = preview.locator("li");
  await page
    .locator(".schedule-switch label")
    .filter({ hasText: "Interval" })
    .click();
  await grace.fill("5m");
  await expect(interval).toBeVisible();
  await expect(page.locator("[data-cron-preview]")).toBeHidden();

  const intervalBox = await interval.boundingBox();
  const graceBox = await grace.boundingBox();
  if (!intervalBox || !graceBox) throw new Error("Missing interval layout");
  expect(graceBox.x).toBeCloseTo(intervalBox.x);
  expect(graceBox.width).toBeCloseTo(intervalBox.width);
  expect(graceBox.y).toBeGreaterThan(intervalBox.y);

  await page
    .locator(".schedule-switch label")
    .filter({ hasText: "Cron" })
    .click();
  await expect(interval).toBeDisabled();
  await expect(grace).toHaveValue("5m");
  await cron.fill("0 2 * * *");
  await page.getByLabel("Timezone").fill("UTC");
  await expect(runs).toHaveCount(3);
  await expect(page.locator("[data-preview-summary]")).toHaveText(
    "Every day at 02:00 · UTC",
  );
  await expect(runs.first().locator("[data-run-expected]")).toHaveText(
    "02:00 UTC",
  );
  await expect(runs.first().locator("[data-run-deadline]")).toHaveText(
    "02:05 UTC",
  );
  await grace.fill("10m");
  await expect(runs.first().locator("[data-run-deadline]")).toHaveText(
    "02:10 UTC",
  );
  await grace.fill("5m");
  await page.getByLabel("Timezone").fill("Not/AZone");
  await expect(page.locator("#timezone-error")).toHaveText("Unknown timezone.");
  await expect(preview).toBeHidden();
  await page.getByLabel("Timezone").fill("UTC");
  await cron.fill("invalid");
  await expect(cron).toHaveAttribute("aria-invalid", "true");
  await expect(page.locator("#cron-error")).toBeVisible();
  await cron.fill("0 2 * * *");
  await expect(runs).toHaveCount(3);
  await expect(cron).not.toHaveAttribute("aria-invalid", "true");
  await page.getByRole("button", { name: "Refresh upcoming runs" }).click();
  await expect(runs).toHaveCount(3);

  const cronGraceBox = await grace.boundingBox();
  if (!cronGraceBox) throw new Error("Missing cron layout");
  expect(cronGraceBox.x).toBeCloseTo(graceBox.x);
  expect(cronGraceBox.width).toBeCloseTo(graceBox.width);

  await page
    .locator(".schedule-switch label")
    .filter({ hasText: "Interval" })
    .click();
  await expect(grace).toHaveValue("5m");
  await expect(page.locator("[data-cron-preview]")).toBeHidden();
  await expect(preview).toBeEmpty();
});
