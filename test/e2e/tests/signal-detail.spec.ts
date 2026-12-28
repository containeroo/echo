import type { Page } from "@playwright/test";
import { test, expect } from "../fixtures/echo";

// Open the default overview without loading the activity table.
async function openBackupDetail(page: Page): Promise<void> {
  await page
    .getByRole("link", { name: "Database backup", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { name: "Database backup", exact: true }),
  ).toBeVisible();
  await expect(
    page
      .getByRole("navigation", { name: "Signal details" })
      .getByRole("link", { name: "Overview" }),
  ).toHaveAttribute("aria-current", "page");
  // The visible server-rendered controls need the deferred frontend bundle.
  await page.waitForLoadState("domcontentloaded");
}

// Select the Activity tab and wait until incremental filtering is installed.
async function openActivity(page: Page): Promise<void> {
  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Activity", exact: true })
    .click();
  await expect(page).toHaveURL(/tab=activity/);
  await expect(page.locator("[data-history-filters]")).toHaveClass(
    /\bhistory-enhanced\b/,
  );
}

// Exercise the compact overview, copy controls and scoped server-side history filters.
test("signal overview and activity", async ({
  page,
  context,
  stack,
  dashboard: _dashboard,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"], {
    origin: stack.origin,
  });
  await openBackupDetail(page);
  const overview = page.locator(".signal-overview");
  await expect(overview.getByRole("heading")).toHaveText([
    "Status",
    "Last ping",
    "Next expected ping",
  ]);
  const labels = page.getByRole("button", {
    name: /labels? for Database backup$/,
  });
  await labels.press("Enter");
  const panel = page.getByRole("group", { name: "Labels for Database backup" });
  await expect(panel).toContainText("environment");
  await expect(panel).toContainText("production");
  await page.keyboard.press("Escape");
  await expect(panel).toBeHidden();
  const ping = overview.locator("time").first();
  await ping.focus();
  await expect(page.locator(".receiver-tooltip:visible")).toContainText("UTC");
  await page.keyboard.press("Escape");
  const metadata = page.locator(".signal-metadata");
  await expect(metadata.getByText("Grace period")).toBeVisible();
  await expect(metadata.getByRole("link", { name: "Slack" })).toHaveCSS(
    "font-weight",
    "400",
  );
  const actions = page.locator(".signal-heading-actions");
  await expect(
    page.getByRole("region", { name: "Execution history" }),
  ).toHaveCount(0);
  await expect(page.locator("[data-history]")).toHaveCount(0);
  await expect(
    actions.getByRole("link", { name: "View configuration" }),
  ).toHaveAttribute("href", /\/view\?tab=overview$/);

  const copy = page.getByRole("button", { name: "Copy ping URL", exact: true });
  const preferred = `${stack.ingestionOrigin}/ping/database-backup`;
  const feedback = copy.locator(".copy-feedback");
  const icon = copy.locator("svg");
  await expect(copy).toHaveText(preferred);
  await expect(icon).toBeVisible();
  await copy.focus();
  await copy.press("Enter");
  await expect(feedback).toHaveText("Copied");
  await expect(icon).toBeHidden();
  await expect(feedback).toBeEmpty();
  await expect(icon).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
    preferred,
  );
  await page.getByText("Permanent ping URL", { exact: true }).click();
  const permanent = page.getByRole("button", {
    name: "Copy permanent ping URL",
  });
  await expect(permanent).toBeVisible();
  await expect(permanent).toContainText(/\/ping\/[0-9a-f-]{36}/);
  await permanent.click();
  await expect(permanent.locator(".copy-feedback")).toHaveText("Copied");
  expect(await page.evaluate(() => navigator.clipboard.readText())).toMatch(
    /\/ping\/[0-9a-f-]{36}$/,
  );

  await expect(
    page.locator(".availability-bars .availability-day"),
  ).toHaveCount(30);
  await openActivity(page);
  const activity = page.locator("#operational-events");
  await expect(activity.getByRole("columnheader")).toHaveCount(2);
  await expect(
    activity.getByRole("columnheader", { name: "Signal", exact: true }),
  ).toHaveCount(0);
  await expect(page.locator(".availability-bars")).toHaveCount(0);
  await page.getByRole("combobox", { name: "Event type" }).selectOption("ping");
  await expect(page).toHaveURL(/kind=ping/);
  await expect(page).toHaveURL(/tab=activity/);
  await expect(activity.locator('tbody tr[data-event="ping"]')).toHaveCount(1);

  const search = page.getByRole("searchbox", { name: "Search history" });
  await search.fill("no-such-activity-12345");
  await expect(activity.getByText("No matching activity")).toBeVisible();
  await expect(search).toBeFocused();
  await page.getByRole("button", { name: "Clear history search" }).click();
  await expect(activity.locator('tbody tr[data-event="ping"]')).toHaveCount(1);
  await expect(search).toHaveValue("");
  await expect(
    page.getByRole("link", { name: "Refresh history" }),
  ).toHaveAttribute("href", /kind=ping/);

  await page.reload();
  await expect(page.getByRole("combobox", { name: "Event type" })).toHaveValue(
    "ping",
  );
  await expect(activity.locator('tbody tr[data-event="ping"]')).toHaveCount(1);
  await page.getByRole("link", { name: "Clear filters", exact: true }).click();
  await expect(page).toHaveURL(/tab=activity$/);
  await expect(page.getByRole("combobox", { name: "Event type" })).toHaveValue(
    "significant",
  );

  // The group history still identifies the signal on each row.
  await page.getByRole("link", { name: "History", exact: true }).click();
  await expect(
    page
      .locator("#operational-events")
      .getByRole("columnheader", { name: "Signal", exact: true }),
  ).toBeVisible();
});

// Append exclusive cursor pages without losing prior events or changing the selected filter.
test("load more activity and reset pagination on filter changes", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  for (let index = 0; index < 40; index++) {
    const response = await page.request.post(
      `${stack.ingestionOrigin}/ping/database-backup`,
    );
    expect(response.status()).toBe(200);
  }
  await openBackupDetail(page);
  await openActivity(page);
  const rows = page.locator("#operational-events tbody tr[data-history-key]");
  const more = page.getByRole("link", { name: "Load more", exact: true });
  await page.getByRole("combobox", { name: "Event type" }).selectOption("ping");
  await expect(page).toHaveURL(/kind=ping/);
  await expect(page).toHaveURL(/tab=activity/);
  await expect(rows).toHaveCount(20);
  const firstKeys = await rows.evaluateAll((items) =>
    items.map((item) => item.getAttribute("data-history-key")),
  );
  await more.click();
  await expect(rows).toHaveCount(40);
  expect(
    (
      await rows.evaluateAll((items) =>
        items.map((item) => item.getAttribute("data-history-key")),
      )
    ).slice(0, 20),
  ).toEqual(firstKeys);
  await more.click();
  await expect(rows).toHaveCount(41);
  await expect(more).toHaveCount(0);
  const keys = await rows.evaluateAll((items) =>
    items.map((item) => item.getAttribute("data-history-key")),
  );
  expect(new Set(keys).size).toBe(41);
  await page
    .getByRole("searchbox", { name: "Search history" })
    .fill("no-matching-event");
  await expect(rows).toHaveCount(0);
  await page.getByRole("button", { name: "Clear history search" }).click();
  await expect(rows).toHaveCount(20);
  await expect(more).toBeVisible();
  await page.goto("/history?kind=ping");
  await expect(
    page
      .locator("#operational-events")
      .getByRole("columnheader", { name: "Group", exact: true }),
  ).toBeVisible();
  await expect(rows).toHaveCount(20);
  await more.click();
  await expect(rows).toHaveCount(40);
  await rows.first().locator('td[data-label="Group"] a').click();
  await expect(
    page
      .locator("#signal-status")
      .getByRole("columnheader", { name: "Group", exact: true }),
  ).toHaveCount(0);
});

// Verify the integration modal, keyboard navigation and clipboard content.
test("ping integration examples", async ({
  page,
  context,
  stack,
  dashboard: _dashboard,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"], {
    origin: stack.origin,
  });
  await openBackupDetail(page);
  const opener = page.getByRole("button", { name: "Integration examples" });
  const dialog = page.getByRole("dialog", {
    name: "Ping integration examples",
  });
  await expect(dialog).toBeHidden();
  await opener.click();
  await expect(dialog).toBeVisible();
  const tabs = dialog.getByRole("tab");
  await expect(tabs).toHaveCount(5);
  await expect(tabs.first()).toHaveAttribute("aria-selected", "true");
  await tabs.first().focus();
  await tabs.first().press("ArrowRight");
  await expect(dialog.getByRole("tab", { name: "echoctl" })).toBeFocused();
  const panel = dialog.getByRole("tabpanel");
  await expect(panel).toContainText("echoctl ping");
  const copy = panel.getByRole("button", { name: "Copy echoctl example" });
  await copy.click();
  await expect(copy.locator(".copy-feedback")).toHaveText("Copied");
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
    await panel.locator("pre code").textContent(),
  );
  await dialog.getByRole("tab", { name: "Python" }).click();
  await expect(panel).toContainText("urllib.request");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(opener).toBeFocused();
});

test("availability links retain the selected activity window", async ({
  page,
  dashboard: _dashboard,
}) => {
  await openBackupDetail(page);
  const bar = page.locator("[data-availability-day]").last();
  await bar.focus();
  const tip = page.locator(".availability-tip:visible");
  await expect(tip).toContainText("Missed deadlines");
  await expect(tip.locator('[data-count="pings"]')).not.toHaveText("…");
  const target = new URL((await bar.getAttribute("href"))!, page.url());
  await bar.press("Enter");
  await expect(page).toHaveURL(target.href);
  await expect(page.locator("[data-history-filters]")).toHaveClass(
    /history-enhanced/,
  );
  await expect(page.getByLabel("Event type")).toHaveValue("all");
  await page.getByLabel("Event type").selectOption("ping");
  await expect(page).toHaveURL(/kind=ping/);
  for (const key of ["start", "end"]) {
    expect(new URL(page.url()).searchParams.get(key)).toEqual(
      target.searchParams.get(key),
    );
  }
  await page.locator(".history-range").click();
  await page.getByRole("button", { name: "All time", exact: true }).click();
  await expect(page).not.toHaveURL(/start=/);
  await expect(page.getByLabel("Event type")).toHaveValue("ping");
});
