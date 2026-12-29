import { test, expect } from "../fixtures/echo";

test("filter signals by status and search", async ({
  page,
  dashboard: _dashboard,
}) => {
  const rows = page.locator("#signal-status tbody tr[data-status]");
  await page.locator('[data-filter="missing"]').click();
  await expect(rows.filter({ visible: true })).toHaveCount(1);
  await expect(rows.filter({ visible: true })).toContainText(
    "Nightly snapshots",
  );
  await page.locator('[data-filter="all"]').click();
  await page.locator("#signal-search").fill("Database backup");
  await expect(rows.filter({ visible: true })).toHaveCount(1);
  await expect(rows.filter({ visible: true })).toContainText("Database backup");
  await page.locator("#signal-search").clear();
  await expect(rows.filter({ visible: true })).toHaveCount(6);
});

test("clear only the label filter with the keyboard", async ({
  page,
  dashboard: _dashboard,
}) => {
  const filter = page.getByRole("combobox", { name: "Filter by label" });
  const clear = page.getByRole("button", { name: "Clear label filter" });
  const search = page.locator("#signal-search");
  const missing = page.locator('[data-filter="missing"]');
  await expect(clear).toBeHidden();
  await missing.click();
  await search.fill("Nightly");
  await filter.selectOption({ label: "environment=production" });
  await filter.focus();
  await page.keyboard.press("Tab");
  await expect(clear).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(clear).toBeHidden();
  await expect(filter).toBeFocused();
  await expect(filter).toHaveValue("");
  await expect(search).toHaveValue("Nightly");
  await expect(missing).toHaveAttribute("aria-pressed", "true");
  await expect(
    page.getByRole("link", { name: "Nightly snapshots", exact: true }),
  ).toBeVisible();
});

test("filter and edit signal metadata", async ({
  page,
  dashboard: _dashboard,
}) => {
  const rows = page.locator("#signal-status tbody tr[data-status]");
  const backup = rows.filter({
    has: page.getByRole("link", { name: "Database backup", exact: true }),
  });
  const labels = backup.getByRole("button", {
    name: /labels? for Database backup$/,
  });
  const initialCount = Number(await labels.textContent());
  await labels.click();
  await backup
    .getByRole("button", { name: "environment=production", exact: true })
    .click();
  await expect(backup.locator(".label-popover")).toBeHidden();
  await expect(
    page.getByRole("button", { name: "Clear label filter" }),
  ).toBeVisible();
  await expect(rows.filter({ visible: true })).toHaveCount(2);
  await page.locator('[data-filter="missing"]').click();
  await expect(rows.filter({ visible: true })).toHaveCount(1);
  await expect(rows.filter({ visible: true })).toContainText(
    "Nightly snapshots",
  );
  await page.locator('[data-filter="all"]').click();
  await page.locator("#signal-search").fill("Daily backup to object storage");
  await expect(rows.filter({ visible: true })).toHaveCount(1);
  await page
    .getByRole("link", { name: "Database backup", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { name: "Database backup", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByText("Daily backup to object storage", { exact: true }),
  ).toBeVisible();
  await page.getByRole("link", { name: "Edit signal", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Edit signal", exact: true }),
  ).toBeVisible();
  const description = page
    .getByRole("dialog", { name: "Edit signal" })
    .getByRole("textbox", { name: "Description" });
  await expect(description).toHaveValue("Daily backup to object storage");
  await description.fill("Updated backup description");
  await page.getByRole("button", { name: "Add label" }).click();
  await page.locator('[name="label_key"]').last().fill("team");
  await page.locator('[name="label_value"]').last().fill("platform");
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(page).toHaveURL(/\/signals\/database-backup\?tab=overview$/);
  await expect(
    page.getByText("Updated backup description", { exact: true }),
  ).toBeVisible();
  await page.getByRole("link", { name: "Infrastructure / Signals" }).click();
  await expect(labels).toHaveText(String(initialCount + 1));
  await labels.click();
  await expect(
    backup.getByRole("button", { name: "team=platform", exact: true }),
  ).toBeVisible();
  await expect(
    backup.getByRole("button", { name: "environment=production", exact: true }),
  ).toBeVisible();
  await expect(
    backup.getByRole("link", { name: "Database backup", exact: true }),
  ).toHaveAttribute("title", "Updated backup description");
  await page.keyboard.press("Escape");
  await page.locator("#signal-search").fill("Updated backup description");
  await expect(rows.filter({ visible: true })).toHaveCount(1);
  await expect(backup).toBeVisible();
});

// Check group ownership, compact actions, and pagination across the complete result set.
test("paginate signals and filter across pages", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  const table = page.locator("#signal-status");
  const rows = table.locator("tbody tr[data-status]");
  const group = rows.first().locator('td[data-label="Group"] a');
  const groupName = (await group.innerText()).trim();
  const groups = await page.request.get(`${stack.origin}/api/v1/groups`);
  expect(groups.ok()).toBeTruthy();
  const entries = (await groups.json()) as { id: string; name: string }[];
  // Browser links contain slugs, but REST API paths require immutable IDs.
  const selectedGroup = entries.find((entry) => entry.name === groupName);
  if (!selectedGroup) throw new Error(`Missing API group: ${groupName}`);
  await expect(
    table.getByRole("columnheader", { name: "Group", exact: true }),
  ).toBeVisible();
  await expect(
    table.getByRole("columnheader", { name: "Ping URL", exact: true }),
  ).toHaveCount(0);
  await expect(
    rows.first().getByRole("button", { name: /Copy ping URL/ }),
  ).toBeVisible();
  await group.click();
  await expect(
    table.getByRole("columnheader", { name: "Group", exact: true }),
  ).toHaveCount(0);
  for (let index = 0; index < 25; index++) {
    const response = await page.request.post(
      `${stack.origin}/api/v1/groups/${selectedGroup.id}/signals`,
      {
        headers: { Origin: stack.origin },
        data: {
          title: `Pagination example ${index}`,
          every: "1h",
          grace_period: "2s",
        },
      },
    );
    expect(response.status()).toBe(201);
  }
  await page.goto("/");
  await expect(rows).toHaveCount(25);
  await expect(rows.filter({ visible: true })).toHaveCount(25);
  await page.getByRole("button", { name: "Next page", exact: true }).click();
  await expect(rows).toHaveCount(6);
  await expect(page.locator("[data-pagination-page]")).toHaveText("2 / 2");
  await page.locator("#signal-search").fill("Pagination example");
  await expect(rows.filter({ visible: true })).toHaveCount(25);
  await expect(page.locator('[data-pagination="signals"]')).toBeVisible();
  await expect(page.getByRole("button", { name: "Next page" })).toBeDisabled();
  await expect(page.locator('[data-count="total"]')).toHaveText("31");
  await page.locator("#signal-search").clear();
  await expect(page.locator("[data-pagination-page]")).toHaveText("1 / 2");
});

// Keep receiver icons compact, accessible and searchable while editing assignments normally.
test("show receiver names on demand and edit compact assignments", async ({
  page,
  dashboard: _dashboard,
}) => {
  const rows = page.locator("#signal-status tbody tr[data-status]");
  const backup = rows.filter({
    has: page.getByRole("link", { name: "Database backup", exact: true }),
  });
  const receivers = backup.locator('td[data-label="Receivers"]');
  const slack = receivers.getByRole("button", {
    name: "Slack · Enabled",
    exact: true,
  });
  const tooltip = page.locator(".receiver-tooltip");
  await expect(receivers).not.toContainText("Slack");
  await slack.hover();
  await expect(tooltip).toHaveText("Slack · Enabled");
  await expect(tooltip).toBeVisible();
  await slack.focus();
  await page.keyboard.press("Escape");
  await expect(tooltip).toBeHidden();
  await page.locator("#signal-search").focus();
  await slack.focus();
  await expect(tooltip).toBeVisible();
  await page.locator("#signal-search").fill("Slack");
  await expect(rows.filter({ visible: true })).toHaveCount(2);

  await backup
    .getByRole("link", { name: "Edit signal Database backup" })
    .click();
  const choices = page.getByRole("group", { name: "Available receivers" });
  const slackChoice = choices.getByRole("checkbox", {
    name: "Slack",
    exact: true,
  });
  const alertmanager = choices.getByRole("checkbox", {
    name: "Alertmanager",
    exact: true,
  });
  const count = page.locator("[data-receiver-count]");
  await expect(slackChoice).toBeChecked();
  await expect(slackChoice).toHaveCSS("border-radius", "50%");
  await expect(alertmanager).not.toBeChecked();
  await alertmanager.focus();
  await page.keyboard.press("Space");
  await expect(alertmanager).toBeChecked();
  await page.keyboard.press("Space");
  await expect(alertmanager).not.toBeChecked();
  await expect(count).toHaveText("1 of 2 receivers selected");
  await choices.getByText("Alertmanager", { exact: true }).click();
  await expect(alertmanager).toBeChecked();
  await expect(count).toHaveText("2 of 2 receivers selected");
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(
    backup.locator('td[data-label="Receivers"]').getByRole("button"),
  ).toHaveCount(2);
});

// Both ping settings use the shared switch style and reveal their associated fields.
test("toggle ping settings in the signal editor", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.getByRole("link", { name: "Edit signal Database backup" }).click();
  const alias = page.getByRole("switch", { name: "Use ping alias" });
  const aliasName = page.locator('[name="ping_alias"]');
  await expect(alias).toBeChecked();
  await expect(aliasName).toBeVisible();
  await alias.uncheck();
  await expect(aliasName).toBeHidden();
  await alias.check();
  await expect(aliasName).toBeVisible();

  await page
    .locator("summary")
    .filter({ hasText: "Ping authentication" })
    .click();
  const authentication = page.getByRole("switch", {
    name: "Require authentication",
  });
  const tokenOptions = page.locator("[data-token-options]");
  await expect(authentication).not.toBeChecked();
  await expect(tokenOptions).toBeHidden();
  await authentication.check();
  await expect(tokenOptions).toBeVisible();
  await authentication.focus();
  await page.keyboard.press("Space");
  await expect(authentication).not.toBeChecked();
  await expect(tokenOptions).toBeHidden();
});

// Muting affects one assignment and persists through reloads and editor saves.
test("mute and resume receiver notifications from the dashboard", async ({
  page,
  dashboard: _dashboard,
}) => {
  const rows = page.locator("#signal-status tbody tr[data-status]");
  const backup = rows.filter({
    has: page.getByRole("link", { name: "Database backup", exact: true }),
  });
  const snapshots = rows.filter({
    has: page.getByRole("link", { name: "Nightly snapshots", exact: true }),
  });
  const slack = backup.getByRole("button", {
    name: "Slack · Enabled",
    exact: true,
  });
  await slack.click();
  const panel = page.getByRole("dialog", { name: "Receiver notifications" });
  const toggle = panel.getByRole("switch");
  await expect(toggle).toHaveAttribute("aria-checked", "true");
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-checked", "false");
  await expect(
    backup.getByRole("button", { name: "Slack · Muted" }),
  ).toBeVisible();
  await expect(
    snapshots.getByRole("button", { name: "Slack · Enabled" }),
  ).toBeVisible();
  await page.reload();
  await expect(
    backup.getByRole("button", { name: "Slack · Muted" }),
  ).toBeVisible();
  await backup
    .getByRole("link", { name: "Edit signal Database backup" })
    .click();
  await expect(
    page.getByRole("checkbox", { name: "Mute Slack" }),
  ).toBeChecked();
  await page.getByRole("checkbox", { name: "Mute Slack" }).uncheck();
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(
    backup.getByRole("button", { name: "Slack · Enabled" }),
  ).toBeVisible();
});

test("restore sorted filters, column choices and a saved view", async ({
  page,
  dashboard: _dashboard,
}) => {
  const search = page.locator("#signal-search");
  await page.keyboard.press("/");
  await expect(search).toBeFocused();
  await search.fill("Nightly");
  const column = page
    .locator("#signal-status thead th")
    .filter({ hasText: "Last ping" });
  await column.getByRole("button").click();
  await expect(page).toHaveURL(/sort=last_ping/);
  await expect(column).toHaveAttribute("aria-sort", "ascending");
  const view = page.getByRole("button", { name: "Table view" });
  await view.click();
  const dialog = page.locator("#table-view");
  await dialog.getByLabel("Table density").selectOption("compact");
  await dialog.getByLabel("Grace").uncheck();
  await dialog.locator("#view-name").fill("Snapshots");
  await dialog.getByRole("button", { name: "Save view" }).click();
  await dialog.getByRole("button", { name: "Done" }).click();
  await search.press("Escape");
  await expect(search).toHaveValue("");
  await view.click();
  await dialog.getByRole("link", { name: "Snapshots" }).click();
  await expect(search).toHaveValue("Nightly");
  await expect(column).toHaveAttribute("aria-sort", "ascending");
  await expect(page.locator("body")).toHaveClass(/compact-tables/);
  await expect(
    page.locator("#signal-status tr[data-status]:visible td[data-label=Grace]"),
  ).toBeHidden();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("combobox", { name: "Sort by" }).selectOption("-signal");
  await expect(page).toHaveURL(/sort=signal.*desc=1/);
});

test("quick search finds a signal by name", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.keyboard.press("Control+k");
  const dialog = page.getByRole("dialog", { name: "Quick search" });
  await dialog.getByRole("searchbox").fill("Database backup");
  await expect(
    dialog.getByRole("link", { name: /Database backup/ }),
  ).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/signals\/database-backup$/);
});

test("review a group selection, pause and resume it", async ({
  page,
  dashboard: _dashboard,
}) => {
  await expect(page.locator("[data-select-mode]")).toHaveCount(0);
  await page.goto("/groups/infrastructure/signals");
  const select = page.locator("[data-select-mode]");
  const row = page
    .locator("tr[data-status]")
    .filter({ hasText: "Database backup" });
  const review = page.locator("#bulk-review");
  await select.click();
  await row.getByRole("checkbox", { name: "Select Database backup" }).check();
  await page.locator('[data-action="pause"]').click();
  await expect(review.locator("li")).toHaveText("Database backup");
  await review.getByLabel("Pause duration").selectOption("manual");
  await review.getByRole("button", { name: "Pause" }).click();
  await expect(row).toHaveAttribute("data-status", "paused");
  await select.click();
  await row.getByRole("checkbox", { name: "Select Database backup" }).check();
  await page.locator('[data-action="resume"]').click();
  await review.getByRole("button", { name: "Resume" }).click();
  await expect(row).toHaveAttribute("data-status", "active");
});

test("restore a saved sort using the previous heading", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/?sort=Last+ping&desc=1");
  const header = page.locator('#signal-status th[data-sort="last_ping"]');
  await expect(header).toHaveAttribute("aria-sort", "descending");
  await header.getByRole("button").click();
  await expect(page).toHaveURL("/?sort=last_ping");
});
