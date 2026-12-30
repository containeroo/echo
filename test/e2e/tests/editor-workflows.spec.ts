import { test, expect } from "../fixtures/echo";

// A new signal suggests one minute without applying it or altering existing schedules.
test("show cron timezone on demand and suggest grace without setting it", async ({
  page,
  dashboard: _dashboard,
}) => {
  const snapshots = page.getByRole("link", {
    name: "Nightly snapshots",
    exact: true,
  });
  const row = page.getByRole("row").filter({ has: snapshots });
  const schedule = row.locator("[data-schedule]");
  await expect(schedule).toHaveText("0 2 * * *");
  await expect(row.locator('[data-label="Grace"]')).toHaveText("1h");

  const tooltip = page.getByRole("tooltip");
  await schedule.hover();
  await expect(tooltip).toContainText("Every day at 02:00");
  await expect(tooltip).toContainText("Timezone: UTC");
  await page.keyboard.press("Escape");
  await expect(tooltip).toBeHidden();

  await schedule.focus();
  await expect(schedule).toHaveAccessibleDescription(/Every day at 02:00/);
  await snapshots.click();
  const metadata = page.locator(".signal-metadata");
  await expect(metadata.locator(".cron-expression")).toHaveText("0 2 * * *");
  await expect(metadata.locator('dt:text-is("Timezone") + dd')).toHaveText(
    "UTC",
  );
  await page
    .getByRole("link", { name: "View configuration", exact: true })
    .click();
  await expect(page.locator('[name="cron"]')).toHaveValue("0 2 * * *");
  const timezone = page.locator('[name="timezone"]');
  await expect(timezone).toHaveValue("UTC");
  await expect(timezone).toBeDisabled();
  await page.goto("/groups/infrastructure/signals/new");
  const estimate = page.locator("[data-history-estimate]");
  await page.locator('[name="every"]').fill("1m");
  await expect(estimate).toContainText("33.3 hours");
  const grace = page.locator('[name="grace-period"]');
  await expect(grace).toHaveAttribute("placeholder", "1m0s");
  await expect(grace).toHaveValue("");
  await page
    .locator(".schedule-switch label")
    .filter({ hasText: "Cron" })
    .click();
  await expect(grace).toHaveValue("");
  await page.locator('[name="cron"]').fill("0 2 * * *");
  await expect(page.locator("[data-run-deadline]").first()).toHaveText(
    "02:00 UTC",
  );
  await expect(estimate).toContainText("5.5 years");
  await grace.fill("1m0s");
  await expect(page.locator("[data-run-deadline]").first()).toHaveText(
    "02:01 UTC",
  );
  await grace.clear();
  await expect(page.locator("[data-run-deadline]").first()).toHaveText(
    "02:00 UTC",
  );
  await page.getByRole("button", { name: "Cancel", exact: true }).click();
  await page
    .getByRole("dialog", { name: "Unsaved changes" })
    .getByRole("button", { name: "Discard changes" })
    .click();
  await expect(page).toHaveURL(/\/groups\/infrastructure\/signals$/);
  await page.goto("/groups/infrastructure/signals/database-backup/edit");
  await expect(grace).toHaveValue("30m0s");
});

// Saving is explicit; rejection must not navigate or lose the draft.
test("protect receiver changes on close, Escape and backdrop", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/groups/infrastructure/receivers/slack/edit");
  const editor = page.locator("#receiver-editor");
  const name = editor.locator('input[name="name"]');
  const close = editor.getByRole("button", { name: "Close receiver editor" });
  const warning = page.getByRole("dialog", { name: "Unsaved changes" });
  const initial = await name.inputValue();
  await name.fill("Edited Slack");
  // A press starting inside the dialog must not become a backdrop dismissal.
  const bounds = await name.boundingBox();
  if (!bounds) throw new Error("Receiver name field is not visible");
  await page.mouse.move(
    bounds.x + bounds.width / 2,
    bounds.y + bounds.height / 2,
  );
  await page.mouse.down();
  await page.mouse.move(1, 1);
  await page.mouse.up();
  await expect(warning).toHaveCount(0);
  await expect(editor).toBeVisible();
  await page.mouse.click(1, 1);
  await expect(warning).toBeVisible();
  await warning.getByRole("button", { name: "Keep editing" }).click();
  await expect(name).toHaveValue("Edited Slack");
  await page.keyboard.press("Escape");
  await expect(warning).toBeVisible();
  await warning.getByRole("button", { name: "Keep editing" }).click();
  await name.fill("");
  await close.click();
  await warning.getByRole("button", { name: "Save and leave" }).click();
  await expect(editor).toBeVisible();
  await expect(name).toBeFocused();
  await name.fill("Edited Slack");
  await page.route(
    "**/groups/infrastructure/receivers",
    async (route) => {
      if (route.request().method() === "POST") {
        await route.fulfill({
          status: 400,
          contentType: "application/json",
          body: JSON.stringify({ error: "Example validation failure" }),
        });
        return;
      }
      await route.continue();
    },
    { times: 1 },
  );
  await close.click();
  await warning.getByRole("button", { name: "Save and leave" }).click();
  await expect(editor.getByRole("alert")).toContainText(
    "Example validation failure",
  );
  await expect(name).toHaveValue("Edited Slack");
  await close.click();
  await warning.getByRole("button", { name: "Save and leave" }).click();
  await expect(page).toHaveURL(/\/groups\/infrastructure\/receivers$/);
  await expect(page.getByText("Edited Slack", { exact: true })).toBeVisible();
  await page.goto("/groups/infrastructure/receivers/slack/edit");
  await name.fill(initial);
  await name.fill("Edited Slack");
  await page.mouse.click(1, 1);
  await expect(page).toHaveURL(/\/groups\/infrastructure\/receivers$/);
  await expect(warning).toHaveCount(0);
});

// A created secret remains in its original scope, while the receiver stays unsaved.
test("create and insert a secret in a receiver and refresh from another tab", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  await page.goto("/groups/infrastructure/receivers/slack/edit");
  const editor = page.locator("#receiver-editor form[data-kind=webhook]");
  await editor.locator('[name="name"]').fill("Draft Slack");
  const settings = editor.locator("[data-connection-section]");
  if (!(await settings.evaluate((node) => (node as HTMLDetailsElement).open))) {
    await settings.locator("summary").click();
  }
  await editor.getByRole("button", { name: "Add header" }).click();
  const row = editor.locator("[data-header-rows] .header-row").last();
  await row.locator('[name="header_name"]').fill("Authorization");
  const value = row.locator(".secret-input-surface");
  await value.fill("Bearer ${");
  await row.getByRole("button", { name: "Create secret", exact: true }).click();
  const creation = page.getByRole("dialog", {
    name: "Create secret",
    exact: true,
  });
  await creation.getByLabel("Name", { exact: true }).fill("inline-token");
  const source = creation.locator('[name="source"]');
  const binding = creation.locator('[name="value"]');
  await source.selectOption("env");
  await binding.fill("ECHO__DATABASE_URL");
  await expect(creation.locator("[data-environment-error]")).toContainText(
    "Environment variables starting with ECHO__ are reserved for application configuration.",
  );
  expect(
    await binding.evaluate((node) =>
      (node as HTMLInputElement).checkValidity(),
    ),
  ).toBeFalsy();
  await source.selectOption("encrypted");
  await expect(creation.locator("[data-environment-error]")).toBeHidden();
  await creation
    .getByLabel("Value", { exact: true })
    .fill("fixture-only-credential");
  await creation.getByRole("button", { name: "Create and insert" }).click();
  await expect(creation).toBeHidden();
  await expect(row.locator('[name="header_value"]')).toHaveValue(
    "Bearer ${inline-token}",
  );
  await expect(row.locator(".secret-chip")).toHaveText("inline-token");
  await expect(editor.locator('[name="name"]')).toHaveValue("Draft Slack");
  expect(await page.content()).not.toContain("fixture-only-credential");

  const groupCatalog = await page.request.get(
    "/groups/infrastructure/secrets",
    { headers: { Accept: "application/json" } },
  );
  expect(groupCatalog.ok()).toBeTruthy();
  expect(await groupCatalog.json()).toContainEqual({
    name: "inline-token",
    source: "encrypted",
    used_by: 0,
  });
  const globalCatalog = await page.request.get("/admin/secrets", {
    headers: { Accept: "application/json" },
  });
  expect(globalCatalog.ok()).toBeTruthy();
  expect(await globalCatalog.json()).not.toContainEqual(
    expect.objectContaining({ name: "inline-token" }),
  );

  await row.locator(".secret-input-trigger").click();
  await expect(row.getByRole("option", { name: /inline-token/ })).toBeVisible();
  const [secrets] = await Promise.all([
    page.context().waitForEvent("page"),
    row.getByRole("link", { name: "Manage secrets" }).click(),
  ]);
  await secrets.waitForLoadState();
  const created = await secrets.request.post("/groups/infrastructure/secrets", {
    headers: { Origin: stack.origin, Accept: "application/json" },
    form: {
      operation: "create-inline",
      name: "another-token",
      source: "encrypted",
      value: "second-fixture-value",
    },
  });
  expect(created.status()).toBe(204);
  await secrets.close();
  await page.bringToFront();
  // Explicit focus event also makes this deterministic in headless Chromium.
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(editor.locator('[name="name"]')).toHaveValue("Draft Slack");
  const trigger = row.locator(".secret-input-trigger");
  if ((await trigger.getAttribute("aria-expanded")) !== "true")
    await trigger.click();
  await expect(
    row.getByRole("option", { name: /another-token/ }),
  ).toBeVisible();
  await row.getByRole("button", { name: "Create secret", exact: true }).click();
  await creation.getByLabel("Name", { exact: true }).fill("inline-token");
  await creation
    .getByLabel("Value", { exact: true })
    .fill("duplicate-fixture-value");
  await creation.getByRole("button", { name: "Create and insert" }).click();
  await expect(creation.getByRole("alert")).toContainText("already exists");
  await page.mouse.click(1, 1);
  await page
    .getByRole("dialog", { name: "Unsaved changes" })
    .getByRole("button", { name: "Discard changes" })
    .click();
  await expect(creation).toBeHidden();
  await expect(row.locator('[name="header_value"]')).toHaveValue(
    "Bearer ${inline-token}",
  );
});

// Signal dialogs share receiver dismissal and preserve the monitoring context.
test("open and dismiss signal configuration dialogs", async ({
  page,
  dashboard: _dashboard,
}) => {
  const overview = "/groups/infrastructure/signals/database-backup";
  await page.goto("/groups/infrastructure/signals/new");
  // Wait for the native modal, not just the visible server-rendered fallback.
  const creation = page
    .getByRole("dialog", { name: "New signal" })
    .and(page.locator("dialog:modal"));
  await expect(creation).toBeVisible();
  await creation.getByLabel("Name", { exact: true }).fill("Discarded signal");
  await page.mouse.click(1, 1);
  const warning = page.getByRole("dialog", { name: "Unsaved changes" });
  await expect(warning).toBeVisible();
  await warning.getByRole("button", { name: "Keep editing" }).click();
  await expect(creation.getByLabel("Name", { exact: true })).toHaveValue(
    "Discarded signal",
  );
  await page.keyboard.press("Escape");
  await warning.getByRole("button", { name: "Discard changes" }).click();
  await expect(page).toHaveURL("/groups/infrastructure/signals");
  await expect(page.getByText("Discarded signal", { exact: true })).toHaveCount(
    0,
  );

  await page.goto(overview + "?tab=executions&runs=7d");
  await page.getByRole("link", { name: "Edit signal", exact: true }).click();
  const editor = page
    .getByRole("dialog", { name: "Edit signal" })
    .and(page.locator("dialog:modal"));
  await expect(editor).toBeVisible();
  await expect(page.locator(".execution-table, .execution-empty")).toHaveCount(
    1,
  );
  await page.mouse.click(1, 1);
  await expect(page).toHaveURL(overview + "?runs=7d&tab=executions");
  await expect(warning).toHaveCount(0);

  await page.getByRole("link", { name: "Edit signal", exact: true }).click();
  await editor.locator('[name="description"]').fill("Updated from executions");
  await page.mouse.click(1, 1);
  await expect(warning).toBeVisible();
  await warning.getByRole("button", { name: "Save and leave" }).click();
  await expect(page).toHaveURL(overview + "?runs=7d&tab=executions");
  await expect(
    page.getByText("Updated from executions", { exact: true }),
  ).toBeVisible();

  await page.goto(overview);
  await page.getByRole("link", { name: "View configuration" }).click();
  const inspection = page
    .getByRole("dialog", { name: "Signal configuration" })
    .and(page.locator("dialog:modal"));
  await expect(inspection).toBeVisible();
  await expect(inspection.getByLabel("Name", { exact: true })).toBeDisabled();
  await expect(
    inspection.getByRole("button", { name: "Save changes" }),
  ).toHaveCount(0);
  await page.mouse.click(1, 1);
  await expect(page).toHaveURL(overview + "?tab=overview");
});

// Native constraints report all empty controls in a single save attempt.
test("mark every missing signal field and focus the first", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/groups/infrastructure/signals/new");
  const form = page
    .locator("#signal-editor form")
    .filter({ has: page.locator('[name="title"]') });
  const name = form.locator('[name="title"]');
  const interval = form.locator('[name="every"]');
  await interval.fill("");
  await form.getByRole("button", { name: "Save signal", exact: true }).click();
  await expect(name).toBeFocused();
  await expect(name).toHaveAttribute("aria-invalid", "true");
  await expect(interval).toHaveAttribute("aria-invalid", "true");
  const alias = form.getByRole("textbox", { name: "Ping alias" });
  await expect(alias).toHaveAttribute("aria-invalid", "true");
  await expect(form.locator(".field-error:visible")).toHaveCount(3);
  await name.fill("Daily check");
  await expect(name).not.toHaveAttribute("aria-invalid");
  await expect(interval).toHaveAttribute("aria-invalid", "true");
});
