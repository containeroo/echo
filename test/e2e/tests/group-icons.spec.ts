import { test, expect } from "../fixtures/echo";

test("group artwork follows the selected group across reloads", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/groups/infrastructure/settings");
  const edit = page.getByRole("button", { name: "Edit group", exact: true });
  await edit.click();
  const form = page.locator('form[data-kind="group"]');
  const picker = form.getByRole("button", { name: /Choose group icon/ });
  const save = async () => {
    await Promise.all([
      page.waitForEvent("load"),
      form.getByRole("button", { name: "Save" }).click(),
    ]);
  };
  const current = page.locator(".group-menu summary");
  await picker.click();
  await expect(form.locator("[data-icon-choice]")).toHaveCount(12);
  await expect(form.locator('[data-icon-choice="slack"]')).toHaveCount(0);
  await form.getByRole("button", { name: /server/i }).click();
  await form.getByLabel("Icon color").fill("#657abc");
  await save();
  await expect(current.locator('[data-group-symbol="server"]')).toHaveAttribute(
    "stroke",
    "#657abc",
  );

  await edit.click();
  const reset = form.getByRole("button", { name: "Use theme color" });
  await expect(reset).toBeEnabled();
  await reset.focus();
  await expect(page.locator('[role="tooltip"]:visible')).toHaveText(
    "Use theme color",
  );
  await reset.press("Enter");
  await expect(reset).toBeDisabled();
  await expect(form.locator("[name=icon_color]")).toHaveValue("");
  await expect(form.getByLabel("Icon color")).toBeFocused();

  await picker.click();
  await form.getByLabel("Upload custom icon").setInputFiles({
    name: "group.svg",
    mimeType: "image/svg+xml",
    buffer: Buffer.from(
      '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="8"/></svg>',
    ),
  });
  await expect(form.locator("[name=icon]")).toHaveValue("custom");
  await save();
  await expect(current.locator("img")).toHaveAttribute(
    "src",
    /\/group-icons\//,
  );

  await edit.click();
  await picker.click();
  await form.getByRole("button", { name: /folder/i }).click();
  await form.getByLabel("Icon color").fill("#123456");
  await expect(reset).toBeEnabled();
  await save();
  await expect(current.locator('svg[stroke="#123456"]')).toHaveCount(1);
});
