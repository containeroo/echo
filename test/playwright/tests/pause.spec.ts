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
  const path = new URL(ping).pathname;
  await page.getByLabel("Pause duration").selectOption("manual");
  await page.getByRole("button", { name: "Pause", exact: true }).click();
  await expect(page.locator(".signal-detail-title .status")).toHaveText(
    "Paused",
  );
  expect(
    (await page.request.post(`${stack.origin}${path}/fail`)).status(),
  ).toBe(200);
  await page.reload();
  await expect(page.locator(".signal-detail-title .status")).toHaveText(
    "Paused",
  );
  await page.getByRole("button", { name: "Resume monitoring" }).click();
  await expect(page.locator(".signal-detail-title .status")).toHaveText(
    "Active",
  );
  await page.getByLabel("Pause duration").selectOption("ping");
  await page.getByRole("button", { name: "Pause", exact: true }).click();
  await expect(page.locator(".signal-detail-title .status")).toHaveText(
    "Paused",
  );
  expect((await page.request.post(`${stack.origin}${path}`)).status()).toBe(
    200,
  );
  // Execution tests cover automatic refresh; verify persisted resume state directly.
  await page.reload();
  await expect(page.locator(".signal-detail-title .status")).toHaveText(
    "Active",
  );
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
