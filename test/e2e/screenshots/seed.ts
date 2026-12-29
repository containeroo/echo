import { randomBytes } from "node:crypto";
import { expect, type Page } from "@playwright/test";
import { setup } from "../fixtures/seed";
import type { EchoStack } from "../fixtures/stack";

// Open a seeded signal from the requested dashboard.
export async function openSignal(
  page: Page,
  title: string,
  dashboard = "/",
): Promise<void> {
  await page.goto(dashboard);
  await page.getByRole("link", { name: title, exact: true }).click();
  await expect(
    page.getByRole("heading", { name: title, exact: true }),
  ).toBeVisible();
}

// Publish through the manager form so captures exercise real sharing and generated URLs.
export async function publishSignal(page: Page, title: string): Promise<void> {
  await openSignal(page, title);
  await page.getByRole("link", { name: "Sharing", exact: true }).click();
  await page
    .getByRole("combobox", { name: "Visibility", exact: true })
    .selectOption("public");
  await page.getByLabel("Public label", { exact: true }).fill(title);
  await page.getByRole("button", { name: "Save visibility" }).click();
  await expect(
    page.getByRole("link", { name: "Group page", exact: true }),
  ).toBeVisible();
}

// Populate the curated shared fixture and verify the screenshot dashboard.
export async function seedScreenshots(
  page: Page,
  stack: EchoStack,
): Promise<void> {
  await setup(page, stack);
  await stack.seed("screenshots");
  await verifyScreenshotDashboard(page);
}

// Validate the exact six-signal dashboard only in the disposable screenshot fixture.
async function verifyScreenshotDashboard(page: Page): Promise<void> {
  await page.goto("/", { waitUntil: "load" });
  await expect(
    page.locator("#signal-status tbody tr[data-status]"),
  ).toHaveCount(6);
  for (const [name, count] of Object.entries({
    total: 6,
    active: 3,
    missing: 1,
    waiting: 1,
    paused: 1,
  })) {
    await expect(page.locator(`[data-count="${name}"]`)).toHaveText(
      String(count),
    );
  }
  const running = page.locator("#signal-status tbody tr").filter({
    has: page.getByRole("link", { name: "Search index", exact: true }),
  });
  await expect(running.locator(".execution-running")).toContainText(
    "1 running",
  );
}

// Populate administration views only after capturing the original signal and receiver lists.
export async function seedAdministration(
  page: Page,
  stack: EchoStack,
  group: { id: string; slug: string },
): Promise<void> {
  const headers = { Origin: stack.origin };
  for (const [username, role] of [
    ["alex", "manager"],
    ["sam", "viewer"],
  ] as const) {
    const account = await page.request.post("/admin/users", {
      headers,
      maxRedirects: 0,
      form: {
        operation: "create",
        username,
        password: randomBytes(24).toString("hex"),
      },
    });
    expect(account.status()).toBe(303);
    const membership = await page.request.post(
      `/groups/${group.slug}/settings`,
      {
        headers,
        maxRedirects: 0,
        form: { operation: "membership", username, role },
      },
    );
    expect(membership.status()).toBe(303);
  }

  for (const scope of [
    {
      path: "/admin",
      name: "operations-token",
      receiver: "Operations webhook",
    },
    {
      path: `/groups/${group.id}`,
      name: "backup-token",
      receiver: "Backup notifications",
    },
  ]) {
    const secret = await page.request.post(`/api/v1${scope.path}/secrets`, {
      headers,
      data: {
        name: scope.name,
        source: "encrypted",
        value: randomBytes(24).toString("hex"),
      },
    });
    expect(secret.status()).toBe(201);
    const receiver = await page.request.post(`/api/v1${scope.path}/receivers`, {
      headers,
      data: {
        name: scope.receiver,
        kind: "webhook",
        settings: {
          url: "http://127.0.0.1:8081/healthz",
          method: "GET",
          headers: { Authorization: "Bearer ${" + scope.name + "}" },
        },
      },
    });
    expect(receiver.status()).toBe(201);
  }

  // Issue the token outside the browser so its one-time value never appears in a capture.
  const token = await page.request.post("/admin/api-tokens", {
    headers,
    form: {
      operation: "create",
      name: "Inventory sync",
      permission: "read",
      expiry: "90",
    },
  });
  expect(token.status()).toBe(201);
  await token.dispose();
}
