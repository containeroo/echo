import { test, expect } from "../fixtures/echo";
import { setup } from "../fixtures/seed";

// Keep navigation accessible and password visibility independent of form submission.
test("preferences and functional icons", async ({ page, stack }) => {
  await setup(page, stack);
  const nav = page.getByRole("navigation", { name: "Workspace navigation" });
  const signals = nav.getByRole("link", { name: "Signals", exact: true });
  await expect(signals).toHaveAttribute("aria-current", "page");
  await expect(signals.locator('svg[aria-hidden="true"]')).toBeVisible();

  await page.locator(".account-menu summary").click();
  await page.getByRole("link", { name: "Preferences", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Preferences" }),
  ).toBeVisible();
  await expect(
    page.locator("main > .resource-section > .resource-heading"),
  ).toHaveCount(3);
  await expect(page.locator(".identity-symbol")).toHaveCount(0);
  const current = page.getByLabel("Current password", { exact: true });
  const next = page.getByLabel("New password", { exact: true });
  await current.fill("example-only-password");
  await next.fill("another-example-password");
  const toggle = page.getByRole("button", { name: "Show current password" });
  await expect(toggle).toHaveAttribute("type", "button");
  await toggle.focus();
  await toggle.press("Enter");
  await expect(current).toHaveAttribute("type", "text");
  await expect(next).toHaveAttribute("type", "password");
  await expect(current).toHaveValue("example-only-password");
  await page.getByRole("button", { name: "Hide current password" }).click();
  await expect(current).toHaveAttribute("type", "password");
  await expect(
    page.getByRole("heading", { name: "Change password" }),
  ).toBeVisible();

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(
    page.getByRole("button", { name: "Show new password" }),
  ).toBeVisible();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  ).toBe(true);
});
