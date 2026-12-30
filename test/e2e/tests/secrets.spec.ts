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
      data: {
        name: "token",
        source: "encrypted",
        value: "private-fixture-value",
      },
    });
    expect(created.status()).toBe(201);
    const unused = await page.request.post(`/api/v1${apiPath}/secrets`, {
      headers,
      data: {
        name: "unused",
        source: "encrypted",
        value: "unused-fixture-value",
      },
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
    const secretFont = await row
      .getByText("token", { exact: true })
      .evaluate((name) => getComputedStyle(name).font);
    const copy = row.getByRole("button", { name: "Copy reference for token" });
    await row.hover();
    await expect(copy).toHaveCSS("opacity", "1");
    await copy.click();
    await expect(copy.getByRole("status")).toHaveText("Copied");
    expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
      "${token}",
    );
    await row
      .getByRole("button", { name: "View receivers using token" })
      .click();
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

    await page.goto(`${browserPath}/receivers`);
    const receiverName = page.getByRole("link", {
      name: receiver,
      exact: true,
    });
    await expect(receiverName).toBeVisible();
    expect(
      await receiverName.evaluate((name) => getComputedStyle(name).font),
    ).toBe(secretFont);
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
    form: {
      operation: "create-inline",
      name: "draft-token",
      source: "encrypted",
      value: "stored-fixture-value",
    },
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

// Both dialogs consume the same server policy; backend writes remain independently protected.
test("validate environment bindings using the shared policy", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  let policyRequests = 0;
  await page.route("**/api/secrets/environment-policy", async (route) => {
    policyRequests++;
    const response = await route.fetch();
    const policy = await response.json();
    // Add a restriction that the frontend could not know at build time.
    policy.reserved_names.push("BROWSER_POLICY_TEST");
    await route.fulfill({ response, json: policy });
  });

  for (const scope of ["/admin", "/groups/infrastructure"]) {
    const created = await page.request.post(`${scope}/secrets`, {
      headers: { Origin: stack.origin, Accept: "application/json" },
      form: {
        operation: "create-inline",
        name: "environment-binding",
        source: "env",
        value: "WEBHOOK_TOKEN",
      },
    });
    expect(created.status()).toBe(204);

    const requestsBefore = policyRequests;
    await page.goto(`${scope}/secrets`);
    await page.getByRole("button", { name: "New secret", exact: true }).click();
    const create = page.locator("#create-secret");
    const source = create.locator('[name="source"]');
    const value = create.locator('[name="value"]');
    const feedback = create.locator("[data-environment-error]");
    await source.selectOption("env");
    await value.fill("echo__database_url");
    await expect(feedback).toHaveText(
      "Environment variables starting with ECHO__ are reserved for application configuration. Use ECHO__SECRET_ or a variable outside the reserved namespace.",
    );
    await expect(value).toHaveAttribute("aria-invalid", "true");
    await value.fill("BROWSER_POLICY_TEST");
    await expect(feedback).toHaveText("This environment variable is reserved.");
    await value.fill("ECHO__SECRET_");
    await expect(feedback).toContainText("after the allowed prefix");
    for (const name of [
      "ECHO__SECRET_TOKEN",
      "ECHO__SECRET__TOKEN",
      "ECHO__SECRET___TOKEN",
      "ECHO__SECRET__",
    ]) {
      await value.fill(name);
      await expect(feedback).toBeHidden();
      await expect(value).not.toHaveAttribute("aria-invalid", "true");
    }
    await value.fill("HOME");
    await expect(feedback).toContainText("reserved");
    await source.selectOption("encrypted");
    await value.fill("HOME");
    await expect(feedback).toBeHidden();
    expect(
      await value.evaluate((node) =>
        (node as HTMLInputElement).checkValidity(),
      ),
    ).toBeTruthy();
    await create.getByRole("button", { name: "Cancel" }).click();
    await page
      .getByRole("dialog", { name: "Unsaved changes" })
      .getByRole("button", { name: "Discard changes" })
      .click();
    await expect(create).toBeHidden();

    await page
      .locator('[data-open-dialog="edit-secret-environment-binding"]')
      .click();
    const edit = page.locator("#edit-secret-environment-binding");
    await edit.getByRole("button", { name: "Show current binding" }).click();
    const binding = edit.locator('[name="value"]');
    await expect(binding).toHaveValue("WEBHOOK_TOKEN");
    await binding.fill("BROWSER_POLICY_TEST");
    await expect(edit.locator("[data-environment-error]")).toContainText(
      "reserved",
    );
    expect(
      await binding.evaluate((node) =>
        (node as HTMLInputElement).checkValidity(),
      ),
    ).toBeFalsy();
    await binding.fill("smtpPassword");
    await expect(edit.locator("[data-environment-error]")).toBeHidden();
    expect(policyRequests - requestsBefore).toBe(1);
    await edit.getByRole("button", { name: "Cancel" }).click();
    await page
      .getByRole("dialog", { name: "Unsaved changes" })
      .getByRole("button", { name: "Discard changes" })
      .click();
    await expect(edit).toBeHidden();

    const forbidden = await page.request.post(`${scope}/secrets`, {
      headers: { Origin: stack.origin, Accept: "application/json" },
      form: {
        operation: "create-inline",
        name: "forbidden-binding",
        source: "env",
        value: "ECHO__DATABASE_URL",
      },
    });
    expect(forbidden.status()).toBe(400);
  }
});

// Backdrop dismissal is non-destructive and resets a discarded secret draft.
test("dismiss secret creation from the backdrop", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.goto("/groups/infrastructure/secrets");
  const opener = page.getByRole("button", { name: "New secret", exact: true });
  const editor = page.locator("#create-secret");
  const warning = page.getByRole("dialog", { name: "Unsaved changes" });
  const name = editor.getByLabel("Name", { exact: true });
  const value = editor.getByLabel("Value", { exact: true });

  await opener.click();
  await expect(editor).toBeVisible();
  await editor.getByRole("heading").click();
  await expect(editor).toBeVisible();
  await page.mouse.click(1, 1);
  await expect(editor).toBeHidden();
  await expect(warning).toHaveCount(0);

  await opener.click();
  await name.fill("backdrop-token");
  await value.fill("unsaved-fixture-value");
  await page.mouse.click(1, 1);
  await expect(warning).toBeVisible();
  await warning.getByRole("button", { name: "Keep editing" }).click();
  await expect(value).toHaveValue("unsaved-fixture-value");
  await page.mouse.click(1, 1);
  await expect(warning).toBeVisible();
  await warning.getByRole("button", { name: "Discard changes" }).click();
  await expect(editor).toBeHidden();

  await opener.click();
  await expect(name).toHaveValue("");
  await expect(value).toHaveValue("");
  await page.mouse.click(1, 1);
  await expect(editor).toBeHidden();
});
