import { test, expect } from "../fixtures/echo";

test("navigate signal rows without intercepting controls or text selection", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  const row = page.locator("#signal-status tbody tr").filter({
    has: page.getByRole("link", { name: "Database backup", exact: true }),
  });
  const overview = "/groups/infrastructure/signals/database-backup";
  const dashboardURL = page.url();
  const schedule = row.locator('td[data-label="Schedule"]');

  await expect(row).toHaveCSS("cursor", "pointer");
  const labels = row.getByRole("button", {
    name: /labels? for Database backup$/,
  });
  const production = row.getByRole("button", {
    name: "environment=production",
  });
  await labels.press("Enter");
  await expect(production).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(production).toBeHidden();
  await labels.click();
  await production.click();
  const filtered = new URL(dashboardURL);
  filtered.searchParams.set(
    "label",
    JSON.stringify(["environment", "production"]),
  );
  await expect(page).toHaveURL(filtered.href);
  await labels.click();
  await expect(production).toHaveAttribute("aria-pressed", "true");
  await production.click();
  await expect(page.locator("#signal-label-filter")).toHaveValue("");

  await row.getByRole("button", { name: "Slack · Enabled" }).click();
  await expect(
    page.getByRole("dialog", { name: "Receiver notifications" }),
  ).toBeVisible();
  await expect(page).toHaveURL(dashboardURL);
  await page.keyboard.press("Escape");
  await expect(
    page.getByRole("dialog", { name: "Receiver notifications" }),
  ).toBeHidden();

  await page.context().grantPermissions(["clipboard-read", "clipboard-write"], {
    origin: stack.origin,
  });
  const copy = row.getByRole("button", {
    name: "Copy ping URL for Database backup",
  });
  await copy.click();
  await expect(copy).toHaveAttribute("data-copied", "true");
  await expect(page).toHaveURL(dashboardURL);

  await schedule.evaluate((cell) => {
    const range = document.createRange();
    range.selectNodeContents(cell);
    const selection = window.getSelection();
    selection?.removeAllRanges();
    selection?.addRange(range);
    cell.dispatchEvent(new MouseEvent("click", { bubbles: true, button: 0 }));
  });
  await expect(page).toHaveURL(dashboardURL);
  await page.evaluate(() => window.getSelection()?.removeAllRanges());
  await schedule.click({ modifiers: ["Control"] });
  await expect(page).toHaveURL(dashboardURL);

  // A modifier click can select text again; isolate the plain-click check.
  await page.evaluate(() => window.getSelection()?.removeAllRanges());
  await schedule.click();
  await expect(page).toHaveURL(overview);
  await page.goto(dashboardURL);
  await row.getByRole("link", { name: "Infrastructure", exact: true }).click();
  await expect(page).toHaveURL("/groups/infrastructure/signals");
  await row.getByRole("link", { name: "Database backup", exact: true }).focus();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(overview);
  await page.goto(dashboardURL);
  await row.getByRole("link", { name: "Edit signal Database backup" }).click();
  await expect(page).toHaveURL(`${overview}/edit?from=all`);
  // The server-rendered editor is visible before JavaScript opens its modal.
  await expect(
    page
      .getByRole("dialog", { name: "Edit signal" })
      .and(page.locator("dialog:modal")),
  ).toBeVisible();
  await page.mouse.click(1, 1);
  await expect(page).toHaveURL(dashboardURL);
});

// Management rows follow their primary links, not their secondary actions.
test("navigate group and editable receiver rows", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.locator(".group-menu summary").click();
  await expect(page.locator('.group-menu a[href="/admin/groups"]')).toHaveCount(
    0,
  );
  await page.locator(".group-menu summary").click();
  await page
    .getByRole("navigation", { name: "Administration" })
    .getByRole("link", { name: "Groups", exact: true })
    .click();
  await expect(page).toHaveURL("/admin/groups");
  const group = page.getByRole("row").filter({
    has: page.getByRole("link", { name: "Infrastructure", exact: true }),
  });
  const settings = group.getByRole("link", {
    name: "Settings for Infrastructure",
  });
  await page.waitForLoadState("domcontentloaded");
  await settings.focus();
  await expect(page.getByText("Group settings", { exact: true })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByText("Group settings", { exact: true })).toBeHidden();
  await group.getByRole("button", { name: "Delete Infrastructure" }).click();
  await expect(
    page.getByRole("dialog", { name: "Delete Infrastructure?" }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await group
    .locator("td")
    .first()
    .click({ position: { x: 3, y: 3 } });
  await expect(page).toHaveURL("/groups/infrastructure/signals");

  await page.goto("/groups/infrastructure/receivers");
  const receiver = page.getByRole("row").filter({
    has: page.getByRole("link", { name: "Slack", exact: true }),
  });
  await receiver.getByRole("button", { name: "Send test to Slack" }).click();
  await expect(
    page.getByRole("dialog", { name: "Test receiver" }),
  ).toBeVisible();
  await page.keyboard.press("Escape");
  await receiver.getByText("Webhook", { exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Slack", exact: true }),
  ).toBeVisible();
  await expect(page.locator("#receiver-editor")).toBeHidden();
  const detail = page.url();
  const tabs = page.getByRole("navigation", { name: "Receiver details" });
  await tabs.getByRole("link", { name: "Signals" }).click();
  await expect(
    page.getByRole("region", { name: "Linked signals" }),
  ).toBeVisible();
  await tabs.getByRole("link", { name: "Activity" }).click();
  await expect(
    page.getByRole("region", { name: "Delivery activity" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "View configuration" }).click();
  await expect(page.locator("#receiver-editor")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.locator("#receiver-editor")).toBeHidden();
  await page.getByRole("link", { name: "Edit receiver", exact: true }).click();
  await expect(page.locator("#receiver-editor")).toBeVisible();
  await page.getByRole("button", { name: "Close receiver editor" }).click();
  await expect(page).toHaveURL(detail);
});

// Live refresh replaces the table body without registering another click handler.
test("navigate a signal row after live refresh", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.clock.install();
  await page.reload();
  const row = page
    .locator("#signal-status tbody tr[data-clickable-row]")
    .filter({
      has: page.getByRole("link", { name: "Database backup", exact: true }),
    });
  await row.evaluate((element) =>
    element.setAttribute("data-before-refresh", ""),
  );
  await page.clock.fastForward(10_000);
  await expect(page.locator("[data-before-refresh]")).toHaveCount(0);
  await row
    .getByRole("button", { name: /labels? for Database backup$/ })
    .click();
  await page.clock.fastForward(10_000);
  await expect(row.locator(".label-popover")).toBeVisible();
  await page.keyboard.press("Escape");
  await row.locator('td[data-label="Schedule"]').click();
  await expect(page).toHaveURL(
    "/groups/infrastructure/signals/database-backup",
  );
});

// Primary row links remain neutral while preserving hover and keyboard feedback.
test("style primary row links consistently", async ({
  page,
  dashboard: _dashboard,
}) => {
  for (const path of [
    "/groups/infrastructure/signals",
    "/admin/groups",
    "/groups/infrastructure/receivers",
  ]) {
    await page.goto(path);
    const row = page.locator("tr[data-clickable-row]").first();
    const link = row.locator("a[data-row-link]");
    const foreground = await page
      .locator("body")
      .evaluate((body) => getComputedStyle(body).color);

    await row
      .locator("td")
      .first()
      .hover({ position: { x: 3, y: 3 } });
    await expect(link).toHaveCSS("color", foreground);
    await expect(link).toHaveCSS("font-weight", "550");
    await expect(link).toHaveCSS("text-decoration-line", "none");

    await link.hover();
    await expect(link).toHaveCSS("color", foreground);
    await expect(link).toHaveCSS("text-decoration-line", "underline");

    await page.getByRole("heading", { level: 1 }).hover();
    await page.keyboard.press("Tab");
    await link.focus();
    await expect(link).toBeFocused();
    await expect(link).toHaveCSS("color", foreground);
    await expect(link).toHaveCSS("text-decoration-line", "none");
    await expect(link).toHaveCSS("outline-style", "solid");
    await expect(link).toHaveCSS("outline-width", "2px");
  }
});
