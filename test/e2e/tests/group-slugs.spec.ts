import { test, expect } from "../fixtures/echo";

// Browser slugs never change the underlying API group or signal identity.
test("group and signal slugs use canonical browser URLs and preserve ping URLs", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  const groups = await page.request.get("/api/v1/groups");
  expect(groups.ok()).toBeTruthy();
  const entries = (await groups.json()) as {
    id: string;
    slug: string;
    name: string;
  }[];
  const group = entries.find((entry) => entry.name === "Infrastructure");
  if (!group) throw new Error("Missing Infrastructure group");
  expect(group.slug).toBe("infrastructure");
  await page.goto(`/groups/${group.slug}/signals`);
  await expect(page).toHaveURL("/groups/infrastructure/signals");
  const edit = page.getByRole("link", { name: "Edit signal Database backup" });
  const href = "/groups/infrastructure/signals/database-backup/edit";
  await expect(edit).toHaveAttribute("href", href);
  await edit.click();
  const pingURL = await page.locator("#permanent-ping").inputValue();
  const signalID = new URL(pingURL, stack.origin).pathname.split("/").at(-1);
  if (!signalID) throw new Error("Missing permanent signal ID");
  await page.getByLabel("Name", { exact: true }).fill("Renamed backup");
  await expect(page.locator('[name="ping_alias"]')).toHaveValue(
    "database-backup",
  );
  await page.getByRole("button", { name: "Save changes" }).click();
  await expect(
    page.getByRole("link", { name: "Edit signal Renamed backup" }),
  ).toHaveAttribute("href", href);
  await page.goto("/groups/infrastructure/settings");
  await page.getByRole("button", { name: "Edit group", exact: true }).click();
  await page.getByLabel("Name", { exact: true }).fill("Renamed infrastructure");
  // Saving reloads the same URL, so a URL assertion alone cannot detect completion.
  await Promise.all([
    page.waitForEvent("load"),
    page.getByRole("button", { name: "Save", exact: true }).first().click(),
  ]);
  await expect(page).toHaveURL("/groups/infrastructure/settings");
  await expect(
    page.getByRole("heading", { name: "Renamed infrastructure", exact: true }),
  ).toBeVisible();
  await expect(page.getByLabel("URL slug")).toHaveCount(0);
  const obsolete = await page.request.get(`/groups/${group.id}/signals`, {
    maxRedirects: 0,
  });
  expect(obsolete.status()).toBe(403);
  await page.goto(href);
  await expect(page.locator("#permanent-ping")).toHaveValue(pingURL);
  await page.goto(
    "/groups/infrastructure/signals/database-backup?tab=activity&kind=all",
  );
  const byID = await page.request.get(
    `/api/v1/groups/${group.id}/signals/${signalID}`,
    { maxRedirects: 0 },
  );
  const bySlug = await page.request.get(
    `/api/v1/groups/${group.slug}/signals/${signalID}`,
    { maxRedirects: 0 },
  );
  expect(byID.status()).toBe(200);
  expect(bySlug.status()).toBe(200);
  expect(bySlug.headers()["location"]).toBeUndefined();
  expect(await bySlug.json()).toEqual(await byID.json());
  const signalSlug = await page.request.get(
    `/api/v1/groups/${group.slug}/signals/database-backup`,
    { maxRedirects: 0 },
  );
  expect(signalSlug.status()).toBe(404);
  expect(
    (
      await page.request.post(pingURL, { headers: { Origin: stack.origin } })
    ).status(),
  ).toBe(200);
});

test("new signal suggests an editable ping alias without a slug field", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/groups/infrastructure/signals/new");
  const name = page.locator('[name="title"]');
  const alias = page.getByLabel("Ping alias", { exact: true });
  await expect(
    page.getByRole("switch", { name: "Use ping alias" }),
  ).toBeChecked();
  await expect(page.getByLabel("URL slug")).toHaveCount(0);
  await name.fill("SnapRAID / Backup!");
  await expect(alias).toHaveValue("snapraid-backup");
  await name.fill("  NAS_Backup / Daily!  ");
  await expect(alias).toHaveValue("nas-backup-daily");
  await name.fill("Database backup");
  await expect(alias).toHaveValue("database-backup");
  await alias.fill("my-backup");
  await name.fill("Other name");
  await expect(alias).toHaveValue("my-backup");
  await expect(page.locator('[name="ping_alias_auto"]')).toHaveValue("off");
});

test("enabling a ping alias on an existing signal suggests its name", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/groups/infrastructure/signals/database-backup/edit");
  const toggle = page.getByRole("switch", { name: "Use ping alias" });
  await toggle.uncheck();
  await Promise.all([
    page.waitForEvent("load"),
    page.getByRole("button", { name: "Save changes" }).click(),
  ]);
  await expect(page).toHaveURL("/groups/infrastructure/signals");
  await page.goto("/groups/infrastructure/signals/database-backup/edit");
  const alias = page.getByLabel("Ping alias", { exact: true });
  await expect(toggle).not.toBeChecked();
  await expect(alias).toBeHidden();
  await toggle.check();
  await expect(alias).toHaveValue("database-backup");
  await alias.fill("my-backup");
  await page.getByLabel("Name", { exact: true }).fill("Renamed backup");
  await expect(alias).toHaveValue("my-backup");
});

test("receiver edit URLs use the receiver slug and retain modal behavior", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/groups/infrastructure/receivers");
  const edit = page.getByRole("link", {
    name: "Edit receiver Slack",
    exact: true,
  });
  await expect(edit).toHaveAttribute(
    "href",
    "/groups/infrastructure/receivers/slack/edit",
  );
  await edit.click();
  await expect(page.locator("#receiver-editor")).toBeVisible();
  await page.getByRole("button", { name: "Close receiver editor" }).click();
  await expect(page).toHaveURL("/groups/infrastructure/receivers");
  await page.getByRole("button", { name: "New receiver" }).click();
  await expect(page).toHaveURL("/groups/infrastructure/receivers/new");
  await expect(page.locator("#receiver-editor")).toBeVisible();
  await page.getByRole("button", { name: "Close receiver editor" }).click();
  await expect(page).toHaveURL("/groups/infrastructure/receivers");
});
