import { test, expect } from "../fixtures/echo";

test("metric violations recover independently of ping health", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page
    .getByRole("link", { name: "Database backup", exact: true })
    .click();
  await page.getByRole("link", { name: "Edit signal" }).click();
  const editor = page.locator("[data-metric-editor]");
  await editor.locator("summary").click();
  await editor.getByRole("button", { name: "Add metric" }).click();
  await editor.getByLabel("Metric name").fill("files_failed");
  await editor.getByRole("button", { name: "Add condition" }).click();
  await editor.getByLabel("Healthy when").selectOption("eq");
  await editor.getByLabel("Value", { exact: true }).fill("0");
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(page).toHaveURL(/\/signals\/database-backup\?tab=overview$/);
  const ping = await page
    .getByRole("button", { name: "Copy ping URL", exact: true })
    .getAttribute("data-copy");
  if (!ping) throw new Error("Missing signal ping URL");
  const report = async (value: number) => {
    const response = await page.request.post(`${ping}/report`, {
      data: { metrics: { files_failed: value } },
    });
    expect(response.status()).toBe(200);
  };
  await report(2);
  await page.getByRole("link", { name: "Metrics", exact: true }).click();
  const chart = page.locator(".metric-chart");
  await expect(chart).toContainText("Alert active");
  await report(0);
  await page.reload();
  await expect(chart).toContainText("2 observations");
  await expect(chart).not.toContainText("Alert active");
  await expect(chart.getByRole("img")).toBeVisible();
});
