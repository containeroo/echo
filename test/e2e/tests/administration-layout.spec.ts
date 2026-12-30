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
    name: "Personal API tokens",
    exact: true,
  });
  await expect(personal).toHaveAttribute("href", "/account/api-tokens");
  await expect(personal).toBeInViewport();
  await page.keyboard.press("Escape");
  await expect(personal).toBeHidden();
  await expect(account).toBeFocused();
});

test("authentication settings align on desktop and stack on mobile", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto("/admin/users");
  const section = page.getByRole("region", { name: "Authentication" });
  const positions = () =>
    section.locator("h2, dt, dd").evaluateAll((items) =>
      items.map((item) => {
        const { x, y, right, bottom } = item.getBoundingClientRect();
        return { x, y, right, bottom };
      }),
    );
  const [heading, method, value, login, state] = await positions();
  if (!heading || !method || !value || !login || !state)
    throw new Error("Missing authentication settings");
  expect(method.x).toBeGreaterThan(heading.right);
  expect(login.x).toBe(method.x);
  expect(login.y).toBeGreaterThan(method.y);
  expect(state.x).toBe(value.x);

  await page.setViewportSize({ width: 390, height: 844 });
  let bottom = -Infinity;
  for (const item of await positions()) {
    expect(item.y).toBeGreaterThanOrEqual(bottom);
    expect(item.right).toBeLessThanOrEqual(390);
    bottom = item.bottom;
  }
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

test("stack maintenance sections and expand storage details", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const heading = page.locator("main .management-page-heading");
  await page.goto("/admin/users");
  const users = await heading.boundingBox();
  await page.goto("/maintenance");
  const maintenance = await heading.boundingBox();
  if (!users || !maintenance) throw new Error("Missing page heading");
  expect(maintenance.x).toBe(users.x);
  expect(maintenance.width).toBe(users.width);

  const headings = page.locator("main section h2");
  await expect(headings).toHaveText([
    "History cleanup",
    "Storage",
    "History limits",
    "System maintenance",
  ]);
  await expect(
    page
      .locator("header")
      .filter({ hasText: "History cleanup" })
      .locator(".maintenance-state"),
  ).toBeVisible();
  const storage = page.locator("#storage");
  const table = storage.getByRole("table");
  await expect(table).toBeHidden();
  await storage.locator("summary").press("Enter");
  await expect(table.getByText("Signal events", { exact: true })).toBeVisible();

  for (const width of [1440, 768, 390]) {
    await page.setViewportSize({ width, height: 900 });
    const positions = await headings.evaluateAll((nodes) =>
      nodes.map((node) => node.getBoundingClientRect().toJSON()),
    );
    for (const [index, position] of positions.entries()) {
      expect(position.left).toEqual(positions[0].left);
      if (index > 0)
        expect(position.top).toBeGreaterThan(positions[index - 1].bottom);
    }
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBeLessThanOrEqual(width);
  }
  await page.getByText("Cleanup behavior", { exact: true }).click();
  await expect(page.getByText(/Echo checks changed signals/)).toBeVisible();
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

test("token page titles match their scope and actions show tooltips", async ({
  page,
  dashboard: _dashboard,
}) => {
  for (const [path, title] of [
    ["/account/api-tokens", "Personal API tokens"],
    ["/groups/infrastructure/settings/api-tokens", "Group API tokens"],
    ["/admin/api-tokens", "Instance API tokens"],
  ] as const) {
    await page.goto(path);
    await expect(page).toHaveTitle(`${title} · Echo`);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(title);
  }

  const tooltip = page.locator('[role="tooltip"]:visible');
  await page.getByRole("link", { name: "API documentation" }).hover();
  await expect(tooltip).toHaveText("API documentation");
  await page.getByRole("button", { name: "Integration examples" }).focus();
  await expect(tooltip).toHaveText("Integration examples");
});

test("group API tokens have their own navigation link", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/groups/infrastructure/settings");
  const navigation = page.getByRole("navigation", {
    name: "Workspace navigation",
  });
  const tokens = navigation.getByRole("link", {
    name: "API tokens",
    exact: true,
  });
  const settings = navigation.getByRole("link", {
    name: "Settings",
    exact: true,
  });
  await expect(settings).toHaveAttribute("aria-current", "page");
  await expect(
    page.locator("main").getByRole("link", { name: "Group API tokens" }),
  ).toHaveCount(0);

  await tokens.click();
  await expect(page).toHaveURL(
    /\/groups\/infrastructure\/settings\/api-tokens$/,
  );
  await expect(
    page.getByRole("heading", { name: "Group API tokens", exact: true }),
  ).toBeVisible();
  await expect(tokens).toHaveAttribute("aria-current", "page");
  await expect(settings).not.toHaveAttribute("aria-current", "page");

  await page.goto("/");
  await expect(tokens).toHaveCount(0);
});
