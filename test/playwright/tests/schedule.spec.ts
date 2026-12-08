import { test, expect } from "../fixtures/echo";

test("keep schedule fields consistent and preview cron runs vertically", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.getByRole("link", { name: "Database backup", exact: true }).click();
  await page.getByRole("link", { name: "Edit signal", exact: true }).click();

  const grace = page.locator('[name="grace-period"]');
  const interval = page.locator('[name="every"]');
  const cron = page.locator('[name="cron"]');
  const preview = page.locator("[data-cron-preview] output");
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
  await page.getByRole("button", { name: "Preview next three runs" }).click();
  await expect(preview).toHaveText(/UTC\s+.*UTC\s+.*UTC/);
  expect((await preview.textContent())?.split("\n")).toHaveLength(3);
  await expect(preview).toHaveCSS("white-space", "pre-line");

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
