import { test, expect } from "../fixtures/echo";

// Browser slugs never change the underlying API group or signal identity.
test("group slugs preserve legacy bookmarks and ping URLs", async ({ page, stack, dashboard: _dashboard }) => {
  const groups = await page.request.get("/api/v1/groups");
  expect(groups.ok()).toBeTruthy();
  const entries = (await groups.json()) as { id: string; name: string }[];
  const group = entries.find((entry) => entry.name === "Infrastructure");
  if (!group) throw new Error("Missing Infrastructure group");
  await page.goto(`/groups/${group.id}/signals`);
  await expect(page).toHaveURL("/groups/infrastructure/signals");
  const edit = page.getByRole("link", { name: "Edit signal Database backup" });
  const href = await edit.getAttribute("href");
  expect(href).toContain("/groups/infrastructure/signals/configure?edit=");
  if (!href) throw new Error("Missing edit URL");
  await edit.click();
  const pingURL = await page.locator("#permanent-ping").inputValue();
  await page.goto("/groups/infrastructure/settings");
  await page.getByLabel("Name", { exact: true }).fill("Renamed infrastructure");
  await page.getByRole("button", { name: "Save", exact: true }).first().click();
  await expect(page).toHaveURL("/groups/infrastructure/settings");
  await page.getByLabel("URL slug").fill("hq");
  await page.getByRole("button", { name: "Save slug" }).click();
  await expect(page).toHaveURL("/groups/hq/settings");
  await page.goto(href.replace("/groups/infrastructure/", `/groups/${group.id}/`));
  await expect(page).toHaveURL(href.replace("/groups/infrastructure/", "/groups/hq/"));
  await expect(page.locator("#permanent-ping")).toHaveValue(pingURL);
  expect((await page.request.get(`/api/v1/groups/${group.id}`)).status()).toBe(200);
  expect((await page.request.get(`/api/v1/groups/hq`)).status()).not.toBe(200);
  expect((await page.request.post(pingURL, { headers: { Origin: stack.origin } })).status()).toBe(200);
});
