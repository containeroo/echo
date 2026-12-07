import { mkdir, rename, rm } from "node:fs/promises";
import { dirname } from "node:path";
import { fileURLToPath } from "node:url";
import type { Page } from "@playwright/test";
import { test, expect } from "../fixtures/echo";

// Capture the current view, replacing an existing image only after success.
async function capture(page: Page, name: string): Promise<void> {
  const output = fileURLToPath(
    new URL(`../../../docs/assets/${name}.png`, import.meta.url),
  );
  const temporary = `${output}.tmp.png`;
  await page.evaluate(async () => {
    await document.fonts.ready;
    await Promise.all([...document.images].map((image) => image.decode()));
  });
  await page.mouse.move(0, 0);
  await mkdir(dirname(output), { recursive: true });
  try {
    await page.screenshot({
      path: temporary,
      fullPage: true,
      animations: "disabled",
    });
    await rename(temporary, output);
  } finally {
    await rm(temporary, { force: true });
  }
}

// Capture real user workflows using one disposable, seeded application.
test("documentation screenshots", async ({ page, dashboard: _dashboard }) => {
  await capture(page, "dashboard");

  await page
    .getByRole("link", { name: "Database backup", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { name: "Database backup", exact: true }),
  ).toBeVisible();
  await capture(page, "signal-overview");

  await page.getByRole("link", { name: "Edit signal", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Edit signal", exact: true }),
  ).toBeVisible();
  await capture(page, "signal-configuration");

  const response = await page.request.get("/api/v1/groups");
  expect(response.ok()).toBeTruthy();
  const groups = (await response.json()) as { id: string; name: string }[];
  const group = groups.find((entry) => entry.name === "Infrastructure");
  if (!group) throw new Error("Missing Infrastructure group");

  await page.goto(`/groups/${group.id}/receivers`);
  await page.getByRole("link", { name: "Edit receiver Slack" }).click();
  const editor = page.locator("#receiver-editor form[data-kind=webhook]");
  await expect(editor).toBeVisible();
  await capture(page, "receiver-configuration");

  // Render a representative Slack Bot notification without contacting Slack.
  await page.goto(`/groups/${group.id}/receivers`);
  await page.getByRole("button", { name: "New receiver" }).click();
  await editor.locator("[data-preset]").selectOption("slack-bot");
  page.once("dialog", (dialog) => dialog.accept());
  await editor.getByRole("button", { name: "Apply preset" }).click();
  await editor
    .locator('[data-variable="channel"] [name="var_value"]')
    .fill("C0123456789");
  await editor.getByText("Preview", { exact: true }).click();
  await editor.locator("[data-preview-event]").selectOption("restored");
  await editor.getByRole("button", { name: "Render preview" }).click();
  await expect(editor.locator("[data-preview-result]")).toHaveText(
    "Preview rendered. Nothing was sent.",
  );
  await capture(page, "notification-preview");

  await page.goto("/history?kind=notification");
  const delivered = page
    .locator("#operational-events tr")
    .filter({
      has: page.locator(".delivery-delivered"),
    })
    .first();
  // The notification worker processes the seeded failure asynchronously.
  await expect
    .poll(
      async () => {
        await page.reload();
        return delivered.count();
      },
      { timeout: 30_000 },
    )
    .toBeGreaterThan(0);
  const details = delivered.locator(".history-attempts");
  await details.locator("summary").click();
  await expect(details).toHaveAttribute("open", "");
  await capture(page, "history");

  await page.goto("/maintenance");
  await expect(
    page.getByRole("heading", { name: "Housekeeping schedule" }),
  ).toBeVisible();
  await capture(page, "maintenance");
});
