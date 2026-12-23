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
    await page.goto(`${path}?tab=activity&kind=notification`);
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

test("history supports rolling and custom UTC filters", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/history?kind=ping");
  await expect(page.locator("[data-history-filters]")).toHaveClass(
    /history-enhanced/,
  );
  const trigger = page.locator(".history-range");
  const picker = page.getByRole("dialog", { name: "Time range" });
  await expect(trigger).toHaveText("All time");
  await trigger.click();
  await picker.getByRole("button", { name: "Last 7 days" }).click();
  await expect(page).toHaveURL(/period=7d/);
  await page.getByRole("link", { name: "Refresh history" }).click();
  await expect(trigger).toHaveText("Last 7 days");

  await trigger.click();
  await expect(picker.getByLabel("From")).not.toHaveValue("");
  await picker.getByLabel("From").fill("2026-12-10T11:30:15");
  await picker.getByLabel("To", { exact: true }).fill("2026-12-09T11:30:15");
  await picker.getByRole("button", { name: "Apply" }).click();
  await expect(
    picker.getByText("Choose an end time after the start time."),
  ).toBeVisible();
  await picker.locator('[name="to"]').fill("2026-12-12T12:45:59");
  await picker.getByRole("button", { name: "Apply" }).click();
  await expect(page).toHaveURL(/start=/);
  const params = new URL(page.url()).searchParams;
  expect(params.has("period")).toBe(false);
  expect(params.get("start")).toBe("2026-12-10T11:30:15.000Z");
  await expect(trigger).toHaveAttribute("title", /12:45:59 UTC/);

  await trigger.click();
  await picker.getByRole("button", { name: "All time" }).click();
  await expect(page).not.toHaveURL(/start=/);
  await expect(page.getByLabel("Event type")).toHaveValue("ping");
  await trigger.click();
  await picker.getByRole("button", { name: "Today" }).click();
  await expect(page).toHaveURL(/period=today/);
  await page.getByRole("link", { name: "Clear filters" }).click();
  await expect(trigger).toHaveText("All time");
  await expect(page.getByLabel("Event type")).toHaveValue("significant");
});
