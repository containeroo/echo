import { test, expect } from "../fixtures/echo";

test("system snapshot is manually refreshed and adapts to the viewport", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/admin/system");
  await expect(
    page.getByText("No snapshot yet.", { exact: true }),
  ).toBeVisible();
  await expect(page.locator(".system-metrics")).toHaveCount(0);

  await page
    .locator(".management-page-heading")
    .getByRole("button", { name: "Refresh", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { name: "Instances (1)" }),
  ).toBeVisible();
  await expect(page.locator(".system-metric")).toHaveCount(9);
  await expect(page.locator(".system-role")).toHaveText([
    "server",
    "ingestion",
    "scheduler",
    "dispatcher",
    "maintenance",
    "status",
  ]);

  const collected = await page.locator(".system-collected").innerText();
  await page.reload();
  await expect(page.locator(".system-collected")).toHaveText(collected);

  const instance = page.locator("details.system-instance");
  const summary = instance.locator("summary");
  const grid = page.locator(".system-metrics");
  const card = page.locator(".system-card");

  for (const [width, columns] of [
    [1440, 3],
    [768, 2],
    [390, 1],
  ] as const) {
    await page.setViewportSize({ width, height: 850 });
    expect(
      await grid.evaluate(
        (element) =>
          getComputedStyle(element).gridTemplateColumns.split(" ").length,
      ),
    ).toBe(columns);

    await summary.click();
    await expect(instance).toHaveAttribute("open", "");
    await expect(instance.locator(".system-samples")).toBeVisible();
    await expect(
      instance.getByText("Resident memory", { exact: true }),
    ).toBeVisible();
    await expect(
      instance.locator('dt[title="process_resident_memory_bytes"] + dd'),
    ).toHaveText(/^\s*[\d.]+ (B|KiB|MiB|GiB|TiB|PiB|EiB)\s*$/);
    await expect(
      instance.locator('dt[title="process_start_time_seconds"] + dd'),
    ).toHaveText(/\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2} UTC/);
    expect(
      await card.evaluate(
        (element) => element.scrollWidth <= element.clientWidth + 1,
      ),
    ).toBe(true);

    await summary.click();
    await expect(instance).not.toHaveAttribute("open", "");
  }
});
