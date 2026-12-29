import { test, expect } from "../fixtures/echo";

// A test notification uses saved settings and must not alter the group's history.
test("send a receiver test", async ({ page, dashboard: _dashboard }) => {
  const groups = await page.request.get("/api/v1/groups");
  expect(groups.ok()).toBeTruthy();
  const entries = (await groups.json()) as {
    id: string;
    slug: string;
    name: string;
  }[];
  const group = entries.find((entry) => entry.name === "Infrastructure");
  expect(group).toBeDefined();
  if (!group) throw new Error("Missing Infrastructure group");
  const path = `/api/v1/groups/${group.id}/history`;
  const before = await page.request.get(path);
  expect(before.ok()).toBeTruthy();
  const history: unknown = await before.json();
  await page.goto(`/groups/${group.slug}/receivers`);
  const row = page.getByRole("row").filter({ hasText: "Slack" });
  const send = row.getByRole("button", { name: "Send test to Slack" });
  await expect(send).toHaveText("");
  await send.focus();
  const tooltip = page.locator(".receiver-tooltip:visible");
  await expect(tooltip).toHaveText("Test");
  await send.click();
  await page
    .getByRole("dialog", { name: "Test receiver" })
    .getByRole("combobox", { name: "Event" })
    .selectOption("restored");
  await page.getByRole("button", { name: "Send test", exact: true }).click();
  await expect(
    page.locator("[data-toast-kind=success]").getByRole("status"),
  ).toContainText("Test notification sent");
  await expect(page.locator("[data-toast-kind=success]")).toContainText(
    "Slack accepted the test notification.",
  );
  const after = await page.request.get(path);
  expect(after.ok()).toBeTruthy();
  expect(await after.json()).toEqual(history);
});

// Rejected receiver tests report the configured diagnostic without changing the table.
test("show and dismiss a receiver test failure", async ({
  page,
  dashboard: _dashboard,
}) => {
  const groups = await page.request.get("/api/v1/groups");
  const entries = (await groups.json()) as {
    id: string;
    slug: string;
    name: string;
  }[];
  const group = entries.find((entry) => entry.name === "Infrastructure");
  if (!group) throw new Error("Missing Infrastructure group");
  await page.goto(`/groups/${group.slug}/receivers`);
  await page.route("**/receivers/*/test", (route) =>
    route.fulfill({
      status: 502,
      json: {
        error: "Response validation failed (HTTP 200): channel_not_found.",
      },
    }),
  );
  const button = page.getByRole("button", { name: "Send test to Slack" });
  await button.click();
  await page.getByRole("button", { name: "Send test", exact: true }).click();
  const toast = page.locator("[data-toast-kind=error]");
  await expect(toast.getByRole("alert")).toContainText("channel_not_found");
  await expect(button).toBeEnabled();
  await toast.getByRole("button", { name: "Dismiss notification" }).click();
  await expect(toast).toHaveCount(0);
});

// Testing saved settings from the editor leaves unsaved fields and the editor intact.
test("send a receiver test from the editor", async ({
  page,
  dashboard: _dashboard,
}) => {
  const groups = await page.request.get("/api/v1/groups");
  const entries = (await groups.json()) as {
    id: string;
    slug: string;
    name: string;
  }[];
  const group = entries.find((entry) => entry.name === "Infrastructure");
  if (!group) throw new Error("Missing Infrastructure group");
  await page.goto(`/groups/${group.slug}/receivers`);
  await page.getByRole("link", { name: "Edit receiver Slack" }).click();
  const editor = page.locator("#receiver-editor");
  const name = editor.locator('input[name="name"]');
  await name.fill("Unsaved name");
  const button = editor.getByRole("button", { name: "Send test to Slack" });
  await button.click();
  const dialog = page.getByRole("dialog", { name: "Test receiver" });
  await expect(dialog).toContainText("Save any changes first to test them.");
  await dialog
    .getByRole("combobox", { name: "Event" })
    .selectOption("restored");
  await page.route("**/receivers/*/test", async (route) => {
    expect(route.request().postData()).toBe("event=restored");
    await route.fulfill({ status: 204 });
  });
  await dialog.getByRole("button", { name: "Send test", exact: true }).click();
  await expect(editor.locator("[data-toast-kind=success]")).toContainText(
    "Slack accepted the test notification.",
  );
  await expect(editor).toBeVisible();
  await expect(name).toHaveValue("Unsaved name");
  await expect(button).toBeEnabled();
  await editor.getByRole("button", { name: "Dismiss notification" }).click();

  await page.unroute("**/receivers/*/test");
  await page.route("**/receivers/*/test", (route) =>
    route.fulfill({
      status: 502,
      json: {
        error: "Response validation failed (HTTP 200): channel_not_found.",
      },
    }),
  );
  await button.click();
  await dialog.getByRole("button", { name: "Send test", exact: true }).click();
  const toast = editor.locator("[data-toast-kind=error]");
  await expect(toast.getByRole("alert")).toContainText("channel_not_found");
  await toast.getByRole("button", { name: "Dismiss notification" }).click();
  await expect(toast).toHaveCount(0);
  await expect(name).toHaveValue("Unsaved name");
});

// Applying a preset copies editable defaults; preview does not contact the destination.
test("configure Slack Bot and preview a restored notification", async ({
  page,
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
  await page.goto(`/groups/${group.slug}/receivers`);
  await page.getByRole("button", { name: "New receiver" }).click();
  const editor = page.locator("#receiver-editor form[data-kind=webhook]");
  await editor.locator("[data-preset]").selectOption("slack-bot");
  page.once("dialog", (dialog) => dialog.accept());
  await editor.getByRole("button", { name: "Apply preset" }).click();
  await expect(editor.locator('[name="response_mode"]')).toHaveValue("json");
  await expect(editor.locator('[name="response_equals"]')).toHaveValue("true");
  const channel = editor.locator(
    '[data-variable="channel"] [name="var_value"]',
  );
  const channelEditor = editor.locator(
    '[data-variable="channel"] .secret-input-surface',
  );
  await expect(channelEditor).toBeVisible();
  await expect(channel).toHaveAttribute("required", "");
  await channelEditor.fill("C0123456789");
  await expect(
    editor.locator('[data-variable="channel"] [name="var_name"]'),
  ).toHaveAttribute("type", "hidden");
  await expect(
    editor.locator('[data-variable="status_color_missing"] input[type=color]'),
  ).toHaveValue("#a30200");
  await editor
    .locator('[data-variable="status_color_missing"] [name="var_value"]')
    .fill("#112233");
  await expect(
    editor.locator('[data-variable="status_color_missing"] input[type=color]'),
  ).toHaveValue("#112233");
  // Browsing another preset must not change the applied schema or values.
  await editor.locator("[data-preset]").selectOption("default");
  await expect(channel).toHaveValue("C0123456789");
  await expect(editor.locator('[name="preset"]')).toHaveValue("slack-bot");
  await editor.locator("[data-custom-variables] > summary").click();
  await editor.getByRole("button", { name: "Add variable" }).click();
  await editor.locator('[data-var-rows] [name="var_name"]').fill("environment");
  await editor
    .locator("[data-var-rows] .secret-input-surface")
    .fill("production");
  await editor.getByText("Preview", { exact: true }).click();
  const simulate = editor.getByRole("checkbox", {
    name: "Show test formatting",
  });
  await expect(simulate).toBeVisible();
  await expect(simulate).not.toBeChecked();
  const title = editor.locator("[data-preview-title]");
  await expect(title).toHaveValue("Nightly backup: Missing");
  await simulate.check();
  await expect(title).toHaveValue("[TEST] Nightly backup: Missing");
  await simulate.uncheck();
  await expect(title).toHaveValue("Nightly backup: Missing");
  await editor.locator("[data-preview-event]").selectOption("restored");
  await expect(editor.locator("[data-preview-title]")).toHaveValue(
    "Nightly backup: Restored",
  );
  await expect(editor.locator("[data-preview-body]")).toHaveValue(
    /C0123456789/,
  );
  await expect(editor.locator("[data-preview-body]")).toHaveValue(
    /Downtime lasted/,
  );
  await expect(editor.locator("[data-preview-body]")).toHaveValue(
    /environment=production/,
  );
  await channelEditor.fill("C9876543210");
  await expect(editor.locator("[data-preview-body]")).toHaveValue(
    /C9876543210/,
  );
  await editor.locator("[data-template-section] > summary").click();
  await editor.locator('[name="title"]').fill("Updated {{ .SignalTitle }}");
  await expect(title).toHaveValue("Updated Nightly backup");
});

test("edit receiver with a removed preset", async ({
  page,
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
  const origin = new URL(page.url()).origin;
  const created = await page.request.post(
    `/api/v1/groups/${group.id}/receivers`,
    {
      headers: { Origin: origin },
      data: {
        name: "Saved schema",
        kind: "webhook",
        settings: {
          url: "http://127.0.0.1:8081/healthz",
          method: "GET",
          preset: "removed-example",
          preset_metadata: {
            name: "Removed example",
            vars: {
              channel: { label: "Channel", required: true },
              enabled: { label: "Enabled", type: "boolean" },
              notes: { label: "Notes", type: "textarea" },
              retries: { label: "Retries", type: "number" },
              mode: {
                label: "Mode",
                type: "select",
                options: [
                  { value: "short", label: "Short" },
                  { value: "long", label: "Long" },
                ],
              },
            },
          },
          vars: {
            channel: "C123",
            enabled: "false",
            notes: "Example",
            retries: "2",
            mode: "short",
            environment: "prod",
          },
        },
      },
    },
  );
  expect(created.status()).toBe(201);
  const { id } = (await created.json()) as { id: string };
  const metadata = await page.request.get(
    `/api/v1/groups/infrastructure/receivers/${id}`,
  );
  expect(metadata.ok()).toBeTruthy();
  const { slug } = (await metadata.json()) as { slug: string };
  const path = `/groups/infrastructure/receivers`;
  await page.goto(`${path}/${slug}/edit`);
  const editor = page.locator("#receiver-editor form[data-kind=webhook]");
  await expect(editor.locator("[data-applied-preset]")).toContainText(
    "Removed example",
  );
  await expect(
    editor.locator('[data-variable="channel"] [name="var_value"]'),
  ).toHaveValue("C123");
  await editor
    .locator('[data-variable="enabled"] input[type=checkbox]')
    .check();
  await editor
    .locator('[data-variable="notes"] textarea')
    .fill("Updated notes");
  await editor
    .locator('[data-variable="retries"] input[type=number]')
    .fill("3");
  await editor.locator('[data-variable="mode"] select').selectOption("long");
  await editor.getByRole("button", { name: "Save changes" }).click();
  await expect(page).toHaveURL(`${origin}${path}`);
  await page.goto(`${path}/${slug}/edit`);
  await expect(
    editor.locator('[data-variable="enabled"] input[type=checkbox]'),
  ).toBeChecked();
  await expect(editor.locator('[data-variable="notes"] textarea')).toHaveValue(
    "Updated notes",
  );
  await expect(
    editor.locator('[data-variable="retries"] input[type=number]'),
  ).toHaveValue("3");
  await expect(editor.locator('[data-variable="mode"] select')).toHaveValue(
    "long",
  );
  await expect(
    editor.locator('[data-var-rows] [name="var_value"]'),
  ).toHaveValue("prod");
});

test("use secret references in preset and custom variables", async ({
  page,
  dashboard: _dashboard,
}) => {
  const origin = new URL(page.url()).origin;
  const api = "/api/v1/groups/infrastructure";
  const headers = { Origin: origin };
  const secret = await page.request.post(`${api}/secrets`, {
    headers,
    data: {
      name: "channel-secret",
      source: "encrypted",
      value: "private-channel",
    },
  });
  expect(secret.status()).toBe(201);
  const created = await page.request.post(`${api}/receivers`, {
    headers,
    data: {
      name: "Secret variables",
      kind: "webhook",
      settings: {
        url: "http://127.0.0.1:8081/healthz",
        method: "GET",
        title: "{{ .Vars.channel }}",
        body: "{{ .Vars.custom }}",
        preset_metadata: {
          name: "Example",
          vars: {
            channel: { label: "Channel", required: true },
            count: { label: "Count", type: "number" },
          },
        },
        vars: {
          channel: "${channel-secret}",
          count: "2",
          custom: "${channel-secret}",
        },
      },
    },
  });
  expect(created.status()).toBe(201);
  const { id } = (await created.json()) as { id: string };
  const metadata = await page.request.get(
    `/api/v1/groups/infrastructure/receivers/${id}`,
  );
  expect(metadata.ok()).toBeTruthy();
  const { slug } = (await metadata.json()) as { slug: string };
  const path = "/groups/infrastructure/receivers";
  await page.goto(`${path}/${slug}/edit`);
  const editor = page.locator("#receiver-editor form[data-kind=webhook]");
  await expect(
    editor.locator('[data-variable="channel"] .secret-chip'),
  ).toHaveText("channel-secret");
  await expect(editor.locator("[data-var-rows] .secret-chip")).toHaveText(
    "channel-secret",
  );
  const count = editor.locator('[data-variable="count"]');
  await count.getByRole("button", { name: "Use secret reference" }).click();
  await count.locator(".secret-input-surface").fill("${channel-secret}");
  await expect(count.locator('[name="var_value"]')).toHaveValue(
    "${channel-secret}",
  );
  await count.getByRole("button", { name: "Use literal value" }).click();
  await expect(count.locator('[name="var_value"]')).toHaveValue("2");
  await editor.getByText("Preview", { exact: true }).click();
  await expect(editor.locator("[data-preview-title]")).toHaveValue(
    "secret-value",
  );
  await expect(editor.locator("[data-preview-body]")).toHaveValue(
    "secret-value",
  );
  expect(await page.content()).not.toContain("private-channel");
  await editor.locator('[name="name"]').fill("Updated secret variables");
  await editor.getByRole("button", { name: "Save changes" }).click();
  await expect(page).toHaveURL(`${origin}${path}`);
  await page.goto(`${path}/${slug}/edit`);
  await expect(
    editor.locator('[data-variable="channel"] [name="var_value"]'),
  ).toHaveValue("${channel-secret}");
});

// The icon picker dismisses on outside clicks without closing the receiver editor.
test("dismiss the receiver icon picker", async ({
  page,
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
  await page.goto(`/groups/${group.slug}/receivers`);
  await page.getByRole("button", { name: "New receiver" }).click();
  const dialog = page.getByRole("dialog", { name: "Create receiver" });
  const editor = dialog.locator("form[data-kind=webhook]");
  const picker = editor.locator("[data-icon-toggle]");
  const panel = editor.locator("[data-icon-panel]");
  const search = editor.getByRole("searchbox", {
    name: "Search receiver logos",
  });
  const name = editor.locator('[name="name"]');

  await picker.click();
  await expect(panel).toBeVisible();
  await expect(picker).toHaveAttribute("aria-expanded", "true");
  await search.click();
  await search.fill("slack");
  await expect(panel).toBeVisible();

  await name.click();
  await expect(panel).toBeHidden();
  await expect(picker).toHaveAttribute("aria-expanded", "false");
  await expect(name).toBeFocused();
  await expect(dialog).toBeVisible();
  await expect(editor.locator('[name="icon"]')).toHaveValue("");

  await picker.click();
  await expect(search).toHaveValue("");
  await search.press("Escape");
  await expect(panel).toBeHidden();
  await expect(picker).toBeFocused();
  await expect(dialog).toBeVisible();

  await picker.click();
  await expect(panel).toBeVisible();
  await picker.click();
  await expect(panel).toBeHidden();
});

// A receiver-owned image survives unrelated edits and is removed by a catalog selection.
test("upload and replace a receiver icon", async ({
  page,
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
  await page.goto(`/groups/${group.slug}/receivers`);
  const edit = page.getByRole("link", { name: "Edit receiver Slack" });
  await edit.click();
  const editor = page.locator("#receiver-editor form[data-kind=webhook]");
  const picker = editor.locator("[data-icon-toggle]");
  await expect(picker).toHaveAttribute("aria-label", /Choose service logo:/);
  await picker.click();
  const probe = `${new URL(page.url()).origin}/svg-preview-probe.css`;
  let externalRequests = 0;
  await page.route(probe, async (route) => {
    externalRequests++;
    await route.fulfill({
      contentType: "text/css",
      body: "circle { fill: red; }",
    });
  });
  const artwork = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><style>@import url("${probe}"); circle { fill: #00aa88; }</style><circle cx="12" cy="12" r="8"/></svg>`;
  await editor.getByLabel("Upload custom icon", { exact: true }).setInputFiles({
    name: "custom.svg",
    mimeType: "image/svg+xml",
    buffer: Buffer.from(artwork),
  });
  await expect(editor.locator('[name="icon"]')).toHaveValue("custom");
  await expect(editor.locator("[data-icon-preview] img")).toHaveAttribute(
    "src",
    /^data:image\/svg\+xml;base64,/,
  );
  await expect
    .poll(() =>
      editor
        .locator("[data-icon-preview] img")
        .evaluate((node) => (node as HTMLImageElement).naturalWidth),
    )
    .toBeGreaterThan(0);
  expect(externalRequests).toBe(0);
  await editor.getByRole("button", { name: "Save changes" }).click();
  await expect(page).toHaveURL(`/groups/infrastructure/receivers`);
  const row = page.getByRole("row").filter({ has: edit });
  const image = row.locator(".receiver-display-icon img");
  await expect(image).toHaveAttribute("src", /\/receiver-icons\//);
  const src = await image.getAttribute("src");
  if (!src) throw new Error("Missing uploaded icon URL");
  const response = await page.request.get(src);
  expect(response.ok()).toBeTruthy();
  expect(response.headers()["content-type"]).toContain("image/svg+xml");
  expect(response.headers()["content-security-policy"]).toContain("sandbox");
  expect(await response.text()).toBe(artwork);
  await edit.click();
  await expect(picker).toHaveAttribute("aria-label", /Custom icon/);
  await editor.getByRole("button", { name: "Save changes" }).click();
  await expect(page).toHaveURL(`/groups/infrastructure/receivers`);
  await expect(image).toHaveAttribute("src", src);
  await edit.click();
  await expect(picker).toHaveAttribute("aria-label", /Custom icon/);
  await picker.click();
  await editor.locator('[data-icon-choice="slack"]').click();
  await editor.getByRole("button", { name: "Save changes" }).click();
  await expect(page).toHaveURL(`/groups/infrastructure/receivers`);
  await expect(image).toHaveAttribute("src", /\/static\/icons\/slack\.svg$/);
  expect((await page.request.get(src)).status()).toBe(404);
});

// The actual SVG endpoint must isolate original, potentially active artwork.
test("isolate receiver SVG content", async ({
  page,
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

  const origin = new URL(page.url()).origin;
  const probe = `${origin}/svg-security-probe.css`;
  let externalRequests = 0;
  await page.route(probe, async (route) => {
    externalRequests++;
    await route.fulfill({
      contentType: "text/css",
      body: "circle { fill: red; }",
    });
  });
  const artwork = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" onload="parent.document.documentElement.setAttribute('data-svg-executed','yes')"><script>parent.document.documentElement.setAttribute('data-svg-executed','yes')</script><style>@import url("${probe}");</style><circle cx="12" cy="12" r="8"/></svg>`;

  await page.goto(`/groups/${group.slug}/receivers`);
  await page.getByRole("link", { name: "Edit receiver Slack" }).click();
  const editor = page.locator("#receiver-editor form[data-kind=webhook]");
  await editor.locator("[data-icon-toggle]").click();
  await editor.getByLabel("Upload custom icon", { exact: true }).setInputFiles({
    name: "active.svg",
    mimeType: "image/svg+xml",
    buffer: Buffer.from(artwork),
  });
  const preview = editor.locator("[data-icon-preview] img");
  await expect(preview).toHaveAttribute("src", /^data:image\/svg\+xml;base64,/);
  await expect
    .poll(() =>
      preview.evaluate((node) => (node as HTMLImageElement).naturalWidth),
    )
    .toBeGreaterThan(0);
  expect(
    await page.locator("html").getAttribute("data-svg-executed"),
  ).toBeNull();
  expect(externalRequests).toBe(0);

  await editor.getByRole("button", { name: "Save changes" }).click();
  await expect(page).toHaveURL(`/groups/infrastructure/receivers`);
  const row = page
    .getByRole("row")
    .filter({ has: page.getByRole("link", { name: "Edit receiver Slack" }) });
  const image = row.locator(".receiver-display-icon img");
  await expect(image).toHaveAttribute("src", /\/receiver-icons\//);
  await expect
    .poll(() =>
      image.evaluate((node) => (node as HTMLImageElement).naturalWidth),
    )
    .toBeGreaterThan(0);
  expect(
    await page.locator("html").getAttribute("data-svg-executed"),
  ).toBeNull();
  expect(externalRequests).toBe(0);

  const src = await image.getAttribute("src");
  if (!src) throw new Error("Missing uploaded SVG URL");
  const imageURL = new URL(src, origin).href;
  const response = await page.request.get(imageURL);
  expect(response.ok()).toBeTruthy();
  expect(response.headers()["content-type"]).toContain("image/svg+xml");
  expect(response.headers()["content-disposition"]).toBe("attachment");
  expect(response.headers()["content-security-policy"]).toContain(
    "default-src 'none'",
  );
  expect(response.headers()["content-security-policy"]).toContain("sandbox");
  expect(response.headers()["x-content-type-options"]).toBe("nosniff");
  expect(await response.text()).toBe(artwork);

  const viewer = await page.context().newPage();
  try {
    // Navigating to the real endpoint must download rather than create an SVG document.
    const [download] = await Promise.all([
      viewer.waitForEvent("download"),
      viewer.goto(imageURL).catch(() => null),
    ]);
    expect(await download.failure()).toBeNull();
    expect(viewer.url()).toBe("about:blank");
  } finally {
    await viewer.close();
  }
});
