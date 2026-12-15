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
  const detail = history.locator("details.failure-message").first();
  await detail.locator("summary").click();
  await expect(detail.locator("pre")).toHaveText(message);
  await expect(detail.locator("pre b")).toHaveCount(0);
  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Activity", exact: true })
    .click();
  const activity = page.locator("details.failure-message").first();
  await activity.locator("summary").click();
  await expect(activity.locator("pre")).toHaveText(message);
});
