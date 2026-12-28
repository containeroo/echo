import { test, expect } from "../fixtures/echo";

test("pause a signal until the next ping and resume manually", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  await page
    .getByRole("link", { name: "Database backup", exact: true })
    .click();
  const ping = await page
    .getByRole("button", { name: "Copy ping URL", exact: true })
    .getAttribute("data-copy");
  if (!ping) throw new Error("Missing signal ping URL");
  expect(new URL(ping).origin).toBe(stack.ingestionOrigin);
  const pause = page.getByRole("button", { name: "Pause monitoring" });
  const resume = page.getByRole("button", { name: "Resume monitoring" });
  const dialog = page.getByRole("dialog", { name: "Pause monitoring" });
  await pause.click();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await pause.click();
  await dialog.getByRole("button", { name: "Pause" }).click();
  await expect(resume).toBeVisible();
  await page.waitForLoadState("domcontentloaded");
  await resume.focus();
  await expect(page.getByRole("tooltip")).toContainText("remaining");
  await resume.click();
  await pause.click();
  await page.getByLabel("Pause duration").selectOption("manual");
  await page.getByRole("button", { name: "Pause", exact: true }).click();
  await expect(page.locator(".overview-status")).toHaveText("Paused");
  expect((await page.request.post(`${ping}/fail`)).status()).toBe(200);
  await page.reload();
  await expect(page.locator(".overview-status")).toHaveText("Paused");
  await page.getByRole("button", { name: "Resume monitoring" }).click();
  await expect(page.locator(".overview-status")).toHaveText("Active");
  await pause.click();
  await page.getByLabel("Pause duration").selectOption("ping");
  await page.getByRole("button", { name: "Pause", exact: true }).click();
  await expect(page.locator(".overview-status")).toHaveText("Paused");
  expect((await page.request.post(ping)).status()).toBe(200);
  // Execution tests cover automatic refresh; verify persisted resume state directly.
  await page.reload();
  await expect(page.locator(".overview-status")).toHaveText("Active");
  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Activity", exact: true })
    .click();
  await expect(
    page.getByText("Monitoring paused", { exact: true }).first(),
  ).toBeVisible();
  await expect(
    page.getByText("Monitoring resumed", { exact: true }).first(),
  ).toBeVisible();
});
