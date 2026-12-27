import { expect, test } from "../fixtures/echo";

test("collapsed navigation retains accessible links across pages", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const navigation = page.getByRole("navigation", {
    name: "Workspace navigation",
  });
  const history = navigation.getByRole("link", { name: "History" });
  const header = page.locator(".site-header");
  const expanded = await header.evaluate((node) => node.clientWidth);
  await page.getByRole("button", { name: "Collapse navigation" }).click();
  expect(await header.evaluate((node) => node.clientWidth)).toBeLessThan(
    expanded,
  );
  await expect(history).toBeVisible();
  await history.click();
  await expect(history).toHaveAttribute("aria-current", "page");
  await page.getByRole("button", { name: "Expand navigation" }).click();
  await expect(history.locator("span")).toBeVisible();
});

test("mobile navigation dismisses the active menu before the sidebar", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const toggle = page.locator(".sidebar-toggle");
  const nav = page.getByRole("navigation", { name: "Workspace navigation" });
  await expect(nav).toBeHidden();
  await toggle.click();
  await expect(nav).toBeVisible();
  const account = page.locator(".account-menu summary");
  await account.click();
  await expect(page.getByRole("link", { name: "Preferences" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(account).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(nav).toBeHidden();
  await expect(toggle).toBeFocused();
  await expect(page.getByRole("main")).toBeVisible();
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(nav.getByText("Signals")).toBeVisible();
});
