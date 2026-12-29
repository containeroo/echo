import { randomBytes } from "node:crypto";
import { expect, type Page } from "@playwright/test";
import type { EchoStack } from "./stack";

// Verify setup signs in the initial administrator, then exercise explicit local recovery.
export async function setupRecovery(
  page: Page,
  stack: EchoStack,
): Promise<void> {
  const password = randomBytes(24).toString("hex");
  await page.goto(`${stack.origin}/setup`);
  await page.locator("[name=setupToken]").fill(stack.setupToken);
  await page.locator("[name=username]").fill("admin");
  await page.locator("[name=password]").fill(password);
  await page.locator("[name=confirmPassword]").fill(password);
  const submitted = page.waitForResponse(
    (response) =>
      response.url() === `${stack.origin}/setup` &&
      response.request().method() === "POST",
  );
  await page.getByRole("button", { name: "Create administrator" }).click();
  const response = await submitted;
  expect(response.status()).toBe(303);
  expect(response.headers().location).toBe("/");
  await expect(page).toHaveURL(`${stack.origin}/`);
  await expect(
    page.getByRole("heading", { name: "Signals", exact: true }),
  ).toBeVisible();
  expect(
    (await page.request.get(`${stack.origin}/api/v1/admin/users`)).status(),
  ).toBe(200);

  // Revoke the setup session and verify that explicit local recovery still works.
  const logout = await page.request.post(`${stack.origin}/logout`, {
    headers: { Origin: stack.origin },
    maxRedirects: 0,
  });
  expect(logout.status()).toBe(303);
  expect(
    (await page.request.get(`${stack.origin}/api/v1/groups`)).status(),
  ).toBe(401);
  await page.goto(`${stack.origin}/auth/local`);
  await page.locator("[name=username]").fill("admin");
  await page.locator("[name=password]").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(
    page.getByRole("heading", { name: "Signals", exact: true }),
  ).toBeVisible();
  expect(
    (await page.request.get(`${stack.origin}/api/v1/admin/users`)).status(),
  ).toBe(200);
  expect((await page.request.get(`${stack.origin}/setup`)).status()).toBe(404);
}

// Verify a provisioned identity has no implicit group access or instance privileges.
export async function expectOrdinaryUser(
  page: Page,
  stack: EchoStack,
): Promise<void> {
  await expect(
    page.getByRole("heading", { name: "Signals", exact: true }),
  ).toBeVisible();
  const groups = await page.request.get(`${stack.origin}/api/v1/groups`);
  expect(groups.status()).toBe(200);
  expect(await groups.json()).toEqual([]);
  expect(
    (await page.request.get(`${stack.origin}/api/v1/admin/users`)).status(),
  ).toBe(403);
  expect((await page.goto(`${stack.origin}/admin/users`))?.status()).toBe(403);
}

// Seed a group the external user must not inherit from the provider allowlist.
export async function createPrivateGroup(
  page: Page,
  stack: EchoStack,
): Promise<void> {
  const response = await page.request.post(
    `${stack.origin}/api/v1/admin/groups`,
    {
      headers: { Origin: stack.origin },
      data: { name: "Private infrastructure" },
    },
  );
  expect(response.status()).toBe(201);
}

// Complete the real authorization-code flow using Keycloak's browser login form.
export async function loginOIDC(
  page: Page,
  stack: EchoStack,
  username: string,
): Promise<void> {
  await page.goto(`${stack.origin}/login`);
  await expect(page).toHaveURL((url) =>
    url.href.startsWith(`${stack.issuer}/protocol/openid-connect/auth`),
  );
  await page.locator("#username").fill(username);
  await page.locator("#password").fill("e2e-password-123");
  await page.locator("#kc-login").click();
}
