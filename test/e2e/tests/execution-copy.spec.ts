import { randomUUID } from "node:crypto";
import { test, expect } from "../fixtures/echo";

// Copying a run ID must not resize any column while feedback is visible.
test("copy a run ID without moving execution columns", async ({
  page,
  context,
  stack,
  dashboard: _dashboard,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"], {
    origin: stack.origin,
  });
  await page
    .getByRole("link", { name: "Database backup", exact: true })
    .click();
  const ping = await page
    .getByRole("button", { name: "Copy ping URL", exact: true })
    .getAttribute("data-copy");
  if (!ping) throw new Error("Missing signal ping URL");
  const rid = randomUUID();
  expect((await page.request.post(`${ping}/start?rid=${rid}`)).status()).toBe(
    200,
  );
  expect((await page.request.post(`${ping}/0?rid=${rid}`)).status()).toBe(200);
  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Executions", exact: true })
    .click();
  await page.waitForLoadState("load");
  const table = page.locator(".execution-table");
  const copy = table.locator(`[data-copy="${rid}"]`);
  const feedback = copy.locator(".copy-feedback");
  await expect(feedback).toHaveText(`${rid.slice(0, 8)}…`);
  const columns = table.getByRole("columnheader");
  const widths = () =>
    columns.evaluateAll((cells) =>
      cells.map((cell) => cell.getBoundingClientRect().width),
    );
  const before = await widths();
  await copy.click();
  await expect(feedback).toHaveText("Copied");
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(rid);
  expect(await widths()).toEqual(before);
  await expect(feedback).toHaveText(`${rid.slice(0, 8)}…`);
  expect(await widths()).toEqual(before);
});
