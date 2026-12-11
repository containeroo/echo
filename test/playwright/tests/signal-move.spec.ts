import { test, expect } from "../fixtures/echo";

// Keep edits in place on cancellation and preserve the saved ping URL on transfer.
test("move a signal from its editor", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  await page.getByRole("link", { name: "Edit signal Database backup" }).click();
  // Wait for deferred editor initialization before changing its pristine values.
  await page.waitForLoadState("domcontentloaded");
  const name = page.locator('.signal-editor-form input[name="title"]');
  const permanent = page.locator("#permanent-ping");
  const pingURL = await permanent.inputValue();
  const move = page.getByRole("button", { name: "Move", exact: true });
  await expect(move).toBeEnabled();
  await name.fill("Unsaved backup title");
  await move.click();
  const modal = page.getByRole("dialog", { name: "Move signal" });
  const destination = modal.getByRole("combobox", {
    name: "Destination group",
  });
  const submit = modal.getByRole("button", { name: "Move signal" });
  const discard = modal.getByRole("checkbox", {
    name: "Discard unsaved changes and move the signal.",
  });
  await expect(modal).toBeVisible();
  await expect(discard).toBeVisible();
  await expect(discard).not.toBeChecked();
  await expect(submit).toBeDisabled();
  await expect(destination.locator("option")).toHaveCount(2);
  await destination.selectOption({ label: "Applications" });
  const discord = modal.getByRole("checkbox", { name: "Discord" });
  await expect(discord).toBeVisible();
  await discord.check();
  await expect(submit).toBeDisabled();
  await modal.getByRole("button", { name: "Cancel", exact: true }).click();
  await expect(modal).toBeHidden();
  // Closing a native dialog queues its reset handler asynchronously.
  await expect(
    page.locator('#move-signal select[name="destination"]'),
  ).toHaveValue("");
  await expect(
    page.locator("#move-signal [data-move-receiver-choices]"),
  ).toBeEmpty();
  await expect(name).toHaveValue("Unsaved backup title");

  await move.click();
  await destination.selectOption({ label: "Applications" });
  await expect(discord).not.toBeChecked();
  await discord.check();
  await expect(discard).toBeVisible();
  await expect(discard).not.toBeChecked();
  await expect(submit).toBeDisabled();
  await discard.check();
  await expect(submit).toBeEnabled();
  await submit.click();
  await expect(page).toHaveURL(/\/groups\/[^/]+\/signals$/);
  const backup = page.locator("#signal-status tbody tr").filter({
    has: page.getByRole("link", { name: "Database backup", exact: true }),
  });
  await expect(
    backup.getByRole("button", { name: "Discord · Enabled", exact: true }),
  ).toBeVisible();
  await expect(
    backup.getByRole("button", { name: /^Slack · (Enabled|Muted)$/ }),
  ).toHaveCount(0);
  await backup
    .getByRole("link", { name: "Edit signal Database backup" })
    .click();
  await expect(permanent).toHaveValue(pingURL);
  await expect(
    page.getByRole("checkbox", { name: "Discord", exact: true }),
  ).toBeChecked();
  const ping = await page.request.post(pingURL, {
    headers: { Origin: stack.origin },
  });
  expect(ping.status()).toBe(200);
});

// A source group alone is not a valid transfer destination.
test("disable move without another group", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  const groups = await page.request.get(`${stack.origin}/api/v1/admin/groups`);
  expect(groups.status()).toBe(200);
  const entries = (await groups.json()) as { id: string; name: string }[];
  const destination = entries.find((entry) => entry.name === "Applications");
  if (!destination) throw new Error("Missing destination fixture");
  const deleted = await page.request.delete(
    `${stack.origin}/api/v1/admin/groups/${destination.id}`,
    { headers: { Origin: stack.origin } },
  );
  expect(deleted.status()).toBe(204);
  await page.getByRole("link", { name: "Edit signal Database backup" }).click();
  await expect(
    page.getByRole("button", { name: "Move", exact: true }),
  ).toBeDisabled();
  await expect(page.locator(".unavailable-action")).toHaveAttribute(
    "title",
    "No other eligible groups available.",
  );
  await expect(page.locator("#move-signal")).toHaveCount(0);
  await page.getByRole("button", { name: "Delete", exact: true }).click();
  const confirmation = page.getByRole("dialog", { name: "Delete signal" });
  await expect(confirmation).toBeVisible();
  await confirmation
    .getByRole("button", { name: "Cancel", exact: true })
    .click();
  await expect(confirmation).toBeHidden();
});
