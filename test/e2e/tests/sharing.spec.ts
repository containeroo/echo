import { test, expect } from "../fixtures/echo";

test("keep sharing settings in place when the public label is blank", async ({
  page,
  context,
  stack,
  dashboard: _dashboard,
}) => {
  await page
    .getByRole("link", { name: "Database backup", exact: true })
    .click();
  await page.getByRole("link", { name: "Sharing", exact: true }).click();

  const visibility = page.getByRole("combobox", { name: "Visibility" });
  const label = page.getByLabel("Public label", { exact: true });
  const save = page.getByRole("button", { name: "Save visibility" });
  const remove = page.getByRole("button", { name: "Remove sharing" });
  await expect(label).toBeHidden();
  await expect(save).toBeDisabled();
  await expect(remove).toHaveCount(0);
  await visibility.selectOption("public");
  await expect(page.locator("[data-badge-draft]")).toBeVisible();
  await expect(page.locator(".sharing-link")).toHaveCount(0);
  await save.click();

  await expect(label).toBeFocused();
  await expect(label).toHaveAttribute("aria-invalid", "true");
  await expect(label).toHaveAccessibleDescription(
    "Enter a public label to share this signal.",
  );
  await expect(visibility).toHaveValue("public");

  await label.fill("Daily backup");
  await expect(page.locator("[data-badge-label]")).toHaveText([
    "Daily backup",
    "Daily backup",
  ]);
  await expect(label).not.toHaveAttribute("aria-invalid");
  await expect(page.locator("#public-label-error")).toBeHidden();
  await save.click();
  await expect(page.getByRole("link", { name: "Signal page" })).toBeVisible();
  await expect(page.locator("[data-badge-draft]")).toBeHidden();

  await context.grantPermissions(["clipboard-read", "clipboard-write"], {
    origin: stack.origin,
  });
  const links = page.locator(".sharing-link .detail-url-copy");
  await expect(links).toHaveCount(4);
  for (const link of await links.all()) {
    const url = await link.locator("code").innerText();
    expect(new URL(url).origin).not.toBe(stack.origin);
    await link.click();
    await expect(link.locator(".copy-feedback")).toHaveText("Copied");
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(url);
  }

  // Revocation must work even when the current draft cannot be published.
  const url = await page
    .getByRole("link", { name: "Signal page" })
    .getAttribute("href");
  if (!url) throw new Error("Missing signal page URL");
  await label.fill("");
  await remove.click();
  await expect(visibility).toHaveValue("private");
  await expect(remove).toHaveCount(0);
  await expect(links).toHaveCount(0);
  expect((await page.request.get(url)).status()).toBe(404);
});
