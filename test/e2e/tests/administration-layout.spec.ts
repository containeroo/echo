import { test, expect } from "../fixtures/echo";

test("administration pages align titles and first sections", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  let reference: number[] | undefined;

  for (const path of [
    "groups",
    "receivers",
    "secrets",
    "users",
    "api-tokens",
    "system",
  ]) {
    await page.goto(`/admin/${path}`);
    const heading = page.locator("main .management-page-heading h1");
    const panel = page.locator("main > .resource-section").first();
    await expect(heading).toBeVisible();
    await expect(panel).toBeVisible();
    const titleBox = await heading.boundingBox();
    const panelBox = await panel.boundingBox();
    if (!titleBox || !panelBox) throw new Error(`Missing layout for ${path}`);
    const positions = [
      titleBox.x,
      titleBox.y,
      panelBox.x,
      panelBox.y,
      panelBox.width,
    ];
    reference ??= positions;
    for (const [index, position] of positions.entries()) {
      const expected = reference[index];
      if (expected === undefined) {
        throw new Error(`Missing reference position at index ${index}`);
      }
      expect(Math.abs(position - expected), path).toBeLessThanOrEqual(1);
    }
  }
});

test("administration pages fit a narrow viewport", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });

  for (const path of [
    "groups",
    "receivers",
    "secrets",
    "users",
    "api-tokens",
    "system",
  ]) {
    await page.goto(`/admin/${path}`);
    await expect(
      page.locator("main .management-page-heading h1"),
    ).toBeVisible();
    const overflow = await page.evaluate(
      () =>
        document.documentElement.scrollWidth -
        document.documentElement.clientWidth,
    );
    expect(overflow, path).toBeLessThanOrEqual(1);
  }
});

test("administration links stay separate from the account popup", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.setViewportSize({ width: 1440, height: 600 });
  await page.goto("/groups/infrastructure/signals");
  const administration = page.getByRole("navigation", {
    name: "Administration",
  });
  const account = page.locator(".account-menu summary");
  const tokens = administration.getByRole("link", {
    name: "Instance API tokens",
  });
  await expect(tokens).toHaveAttribute("href", "/admin/api-tokens");
  await expect(account).toBeInViewport();
  await administration
    .getByRole("link", { name: "Groups", exact: true })
    .click();
  await expect(administration.locator('[aria-current="page"]')).toHaveText(
    "Groups",
  );
  await page.getByRole("button", { name: "Collapse navigation" }).click();
  await expect(tokens).toHaveAttribute("title", "Instance API tokens");
  await account.press("Enter");
  const personal = page.locator(".account-menu").getByRole("link", {
    name: "API tokens",
    exact: true,
  });
  await expect(personal).toHaveAttribute("href", "/account/api-tokens");
  await expect(personal).toBeInViewport();
  await page.keyboard.press("Escape");
  await expect(personal).toBeHidden();
  await expect(account).toBeFocused();
});

test("open the local user form from the users list", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/admin/users");
  await expect(page.locator('[data-pagination="users"]')).toHaveCount(1);
  await expect(
    page.getByRole("heading", { name: "Authentication" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "New user" }).click();
  const username = page.locator("#administrator-username");
  const password = page.locator("#administrator-password");
  await expect(username).toBeVisible();
  await expect(password).toBeVisible();
  const left = await username.boundingBox();
  const right = await password.boundingBox();
  if (!left || !right) throw new Error("Missing local user inputs");
  expect(right.y).toBeGreaterThan(left.y + left.height);
  expect(Math.abs(left.x - right.x)).toBeLessThanOrEqual(1);
  await page.keyboard.press("Escape");
  await expect(username).toBeHidden();
  expect(Math.abs(left.height - right.height)).toBeLessThanOrEqual(1);
});

test("keep maintenance results beside storage on wide screens", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/maintenance");
  await expect(page.locator("main .resource-heading")).toHaveCount(4);
  const storage = page.getByRole("heading", { name: "Storage", exact: true });
  const pass = page.getByRole("heading", { name: "Last maintenance pass" });
  await expect(storage).toBeVisible();
  await expect(pass).toBeVisible();
  for (const width of [1440, 768, 390]) {
    await page.setViewportSize({ width, height: 900 });
    const left = await storage.boundingBox();
    const right = await pass.boundingBox();
    if (!left || !right) throw new Error("Missing maintenance sections");
    if (width === 1440) {
      expect(Math.abs(left.y - right.y)).toBeLessThanOrEqual(1);
      expect(right.x).toBeGreaterThan(left.x + left.width);
    } else {
      expect(right.y).toBeGreaterThan(left.y + left.height);
    }
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(width);
  }
  await page.getByText("History limits per signal", { exact: true }).click();
  await expect(page.getByText("Closed pauses", { exact: true })).toBeVisible();
});

test("use the same typography for resource names across tables", async ({
  page,
  dashboard: _dashboard,
}) => {
  for (const path of [
    "/groups/infrastructure/signals",
    "/groups/infrastructure/receivers",
    "/admin/groups",
    "/admin/users",
  ]) {
    await page.goto(path);
    const name = page.locator("tbody .resource-name").first();
    await expect(name).toBeVisible();
    const family = await page
      .locator("body")
      .evaluate((body) => getComputedStyle(body).fontFamily);
    await expect(name).toHaveCSS("font-family", family);
    await expect(name).toHaveCSS("font-size", "14px");
    await expect(name).toHaveCSS("font-weight", "550");
    await expect(name).toHaveCSS("line-height", "21px");
  }
});
