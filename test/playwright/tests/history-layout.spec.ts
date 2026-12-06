import type { Locator } from "@playwright/test";
import { test, expect } from "../fixtures/echo";

// Record horizontal positions and widths without depending on row heights.
async function columnLayout(table: Locator): Promise<number[][]> {
  return table.evaluate((element) =>
    [element, ...element.querySelectorAll("thead th")].map((column) => {
      const { x, width } = column.getBoundingClientRect();
      return [x, width];
    }),
  );
}

// Delivery details should expand vertically without shifting columns in any scope.
test("history columns stay in place when delivery details expand", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/history?kind=notification");
  const table = page.locator("#operational-events");
  const delivered = table
    .locator("tr")
    .filter({
      has: page.locator(".delivery-delivered"),
    })
    .first();

  // The seed triggers real deliveries asynchronously through the notification worker.
  await expect
    .poll(
      async () => {
        await page.reload();
        return delivered.count();
      },
      { timeout: 30_000 },
    )
    .toBeGreaterThan(0);

  const signal = await delivered
    .locator('td[data-label="Signal"] a')
    .getAttribute("href");
  const group = await delivered
    .locator('td[data-label="Group"] a')
    .getAttribute("href");
  if (!signal || !group) throw new Error("History scope links missing");

  for (const path of [
    "/history",
    group.replace(/\/signals$/, "/history"),
    signal,
  ]) {
    await page.goto(`${path}?kind=notification`);
    const details = delivered.locator(".history-attempts");
    const summary = details.locator("summary");
    await expect(summary).toBeVisible();

    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: 850 });
      // On narrow screens the activity column can require horizontal scrolling.
      await summary.scrollIntoViewIfNeeded();
      const before = await columnLayout(table);
      await summary.click();
      await expect(details).toHaveAttribute("open", "");
      expect(await columnLayout(table)).toEqual(before);
      await summary.click();
      await expect(details).not.toHaveAttribute("open", "");
      expect(await columnLayout(table)).toEqual(before);
    }
  }
});
