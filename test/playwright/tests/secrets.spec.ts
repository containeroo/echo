import { test, expect } from "../fixtures/echo";

// References can be copied without revealing values; usage stays within the secret's scope.
test("copy secret references and inspect scoped receiver usage", async ({
  page,
  dashboard: _dashboard,
}) => {
  const groups = await page.request.get("/api/v1/groups");
  expect(groups.ok()).toBeTruthy();
  const entries = (await groups.json()) as { id: string; name: string }[];
  const group = entries.find((entry) => entry.name === "Infrastructure");
  if (!group) throw new Error("Missing Infrastructure group");
  const origin = new URL(page.url()).origin;
  const headers = { Origin: origin };
  const scopes = [
    {
      apiPath: "/admin",
      browserPath: "/admin",
      receiver: "Global consumer",
      receiverSlug: "global-consumer",
    },
    {
      apiPath: `/groups/${group.id}`,
      browserPath: "/groups/infrastructure",
      receiver: "Group consumer",
      receiverSlug: "group-consumer",
    },
  ];
  for (const { apiPath, receiver } of scopes) {
    const created = await page.request.post(`/api/v1${apiPath}/secrets`, {
      headers,
      data: { name: "token", source: "encrypted", value: "private-fixture-value" },
    });
    expect(created.status()).toBe(201);
    const unused = await page.request.post(`/api/v1${apiPath}/secrets`, {
      headers,
      data: { name: "unused", source: "encrypted", value: "unused-fixture-value" },
    });
    expect(unused.status()).toBe(201);
    const saved = await page.request.post(`/api/v1${apiPath}/receivers`, {
      headers,
      data: {
        name: receiver,
        kind: "webhook",
        settings: {
          url: "http://127.0.0.1:8081/healthz",
          method: "GET",
          headers: { Authorization: "Bearer ${token}" },
        },
      },
    });
    expect(saved.status()).toBe(201);
  }

  await page.context().grantPermissions(["clipboard-read", "clipboard-write"], {
    origin,
  });
  for (const { browserPath, receiver, receiverSlug } of scopes) {
    await page.goto(`${browserPath}/secrets`);
    await expect(
      page.getByRole("columnheader", { name: "Reference" }),
    ).toBeVisible();
    const row = page.getByRole("row").filter({
      has: page.getByText("token", { exact: true }),
    });
    const copy = row.getByRole("button", { name: "Copy reference for token" });
    await row.hover();
    await expect(copy).toHaveCSS("opacity", "1");
    await copy.click();
    await expect(copy.getByRole("status")).toHaveText("Copied");
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
      "${token}",
    );
    await row.getByRole("button", { name: "View receivers using token" }).click();
    const dialog = page.getByRole("dialog", { name: "Receivers using token" });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole("link")).toHaveCount(1);
    await expect(dialog.getByRole("link", { name: receiver })).toHaveAttribute(
      "href",
      `${browserPath}/receivers/${receiverSlug}/edit`,
    );
    await dialog.getByRole("button", { name: "Close" }).click();
    await expect(dialog).not.toBeVisible();
    await expect(page.getByText("0 receivers", { exact: true })).toBeVisible();
    await expect(
      page.getByRole("button", { name: "View receivers using unused" }),
    ).toHaveCount(0);
    expect(await page.content()).not.toContain("private-fixture-value");
  }
});

// Explicit reveal and reset actions must not silently erase a replacement credential.
test("protect an edited secret from reset actions", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  const created = await page.request.post("/groups/infrastructure/secrets", {
    headers: { Origin: stack.origin, Accept: "application/json" },
    form: { operation: "create-inline", name: "draft-token", source: "encrypted", value: "stored-fixture-value" },
  });
  expect(created.status()).toBe(204);
  await page.goto("/groups/infrastructure/secrets");
  await page.locator('[data-open-dialog="edit-secret-draft-token"]').click();
  const editor = page.locator("#edit-secret-draft-token");
  const warning = page.getByRole("dialog", { name: "Unsaved changes" });
  const value = editor.locator('[name="value"]');
  await editor.getByRole("button", { name: "Replace", exact: true }).click();
  await value.fill("unsaved-fixture-value");
  await editor.getByRole("button", { name: "Show current value" }).click();
  await expect(warning).toBeVisible();
  await warning.getByRole("button", { name: "Keep editing" }).click();
  await expect(value).toHaveValue("unsaved-fixture-value");
  await editor.getByRole("button", { name: "Show current value" }).click();
  await warning.getByRole("button", { name: "Discard changes" }).click();
  await expect(value).toHaveValue("stored-fixture-value");
  await value.fill("another-unsaved-value");
  await editor.getByRole("button", { name: "Hide and clear" }).click();
  await warning.getByRole("button", { name: "Discard changes" }).click();
  await expect(value).toBeHidden();
  await expect(value).toHaveValue("");
});
