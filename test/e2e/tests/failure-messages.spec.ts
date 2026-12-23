import { test, expect } from "../fixtures/echo";

test("opt into failure diagnostics and display them as plain text", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  const backup = page.getByRole("link", {
    name: "Database backup",
    exact: true,
  });
  await backup.click();
  await page.getByRole("link", { name: "Edit signal" }).click();
  await page.getByRole("switch", { name: "Store failure messages" }).check();
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(page).toHaveURL(/\/signals\/database-backup\?tab=overview$/);
  const ping = await page
    .getByRole("button", { name: "Copy ping URL", exact: true })
    .getAttribute("data-copy");
  if (!ping) throw new Error("Missing signal ping URL");
  expect(new URL(ping).origin).toBe(stack.ingestionOrigin);
  const message = "Disk full <b>diagnostic</b>";
  expect(
    (
      await page.request.post(`${ping}/7`, {
        data: message,
        headers: { "Content-Type": "text/plain" },
      })
    ).status(),
  ).toBe(200);
  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Executions", exact: true })
    .click();
  const history = page.getByRole("region", { name: "Execution history" });
  const detail = history
    .getByRole("button", { name: "Failure message" })
    .first();
  const table = history.locator(".execution-table");
  await page.waitForLoadState("load");
  await detail.scrollIntoViewIfNeeded();
  const bounds = await table.boundingBox();
  await detail.click();
  const dialog = page.getByRole("dialog", { name: "Failure message" });
  await expect(dialog).toBeVisible();
  await expect(dialog.locator("pre")).toHaveText(message);
  await expect(dialog.locator("pre b")).toHaveCount(0);
  await expect(dialog.getByText(/Exit code: 7/)).toBeVisible();
  await expect(
    dialog.getByRole("button", { name: "Copy message" }),
  ).toHaveAttribute("data-copy", message);
  expect(await table.boundingBox()).toEqual(bounds);
  await dialog.getByRole("button", { name: "Close", exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(detail).toBeFocused();
  await detail.click();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  expect(await table.boundingBox()).toEqual(bounds);
  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Activity", exact: true })
    .click();
  const activity = page.locator("details.failure-message").first();
  await activity.locator("summary").click();
  await expect(activity.locator("pre")).toHaveText(message);
});
