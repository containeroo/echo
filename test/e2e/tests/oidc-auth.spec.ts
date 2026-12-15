import { test, expect } from "../fixtures/echo";
import {
  createPrivateGroup,
  expectOrdinaryUser,
  setupRecovery,
} from "../fixtures/external-auth";
import type { Page } from "@playwright/test";
import type { EchoStack } from "../fixtures/stack";

// Complete the real authorization-code flow using Keycloak's browser login form.
async function login(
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

test.use({ authMode: "oidc" });

test("Keycloak OIDC enforces state, group claims, account permissions and session revocation", async ({
  page,
  browser,
  stack,
}) => {
  await setupRecovery(page, stack);
  await createPrivateGroup(page, stack);

  // Verify a real authorization request uses PKCE and a mismatched callback cannot issue a session.
  const invalid = await browser.newContext();
  try {
    const start = await invalid.request.get(`${stack.origin}/login`, {
      maxRedirects: 0,
    });
    expect(start.status()).toBeGreaterThanOrEqual(300);
    expect(start.status()).toBeLessThan(400);
    const authorization = new URL(start.headers().location ?? "");
    expect(authorization.searchParams.get("response_type")).toBe("code");
    expect(authorization.searchParams.get("code_challenge_method")).toBe(
      "S256",
    );
    expect(authorization.searchParams.get("code_challenge")).toBeTruthy();
    expect(authorization.searchParams.get("state")).toBeTruthy();
    expect(authorization.searchParams.get("redirect_uri")).toBe(
      `${stack.origin}/auth/callback`,
    );
    const rejected = await invalid.request.get(
      `${stack.origin}/auth/callback?code=invalid&state=tampered`,
    );
    expect(rejected.status()).toBe(403);
    expect(
      (await invalid.request.get(`${stack.origin}/api/v1/groups`)).status(),
    ).toBe(401);
  } finally {
    await invalid.close();
  }

  for (const name of ["oidc-denied", "oidc-no-group"]) {
    const context = await browser.newContext();
    try {
      const externalPage = await context.newPage();
      const callback = externalPage.waitForResponse((response) =>
        response.url().startsWith(`${stack.origin}/auth/callback?`),
      );
      await login(externalPage, stack, name);
      expect((await callback).status()).toBe(403);
      await expect(
        externalPage.getByText(
          "OIDC sign-in failed. Please try again or contact your administrator.",
        ),
      ).toBeVisible();
      expect(
        (await context.request.get(`${stack.origin}/api/v1/groups`)).status(),
      ).toBe(401);
    } finally {
      await context.close();
    }
  }

  const member = await browser.newContext();
  try {
    const externalPage = await member.newPage();
    await login(externalPage, stack, "oidc-member");
    await expect(externalPage).toHaveURL(`${stack.origin}/`);
    await expectOrdinaryUser(externalPage, stack);
    const directory = await page.request.get(
      `${stack.origin}/api/v1/admin/users`,
    );
    expect(directory.status()).toBe(200);
    expect(await directory.json()).toEqual([
      expect.objectContaining({ username: "admin", admin: true }),
      expect.objectContaining({
        username: "oidc-member",
        admin: false,
        has_external_identity: true,
        has_local_credentials: false,
      }),
    ]);
    const session = (await member.cookies(stack.origin)).find(
      (cookie) => cookie.name === "echo_session",
    );
    expect(session?.httpOnly).toBe(true);
    expect(session?.value).toBeTruthy();
    if (!session) throw new Error("Missing Echo session cookie");
    const logout = await member.request.post(`${stack.origin}/logout`, {
      headers: { Origin: stack.origin },
      maxRedirects: 0,
    });
    expect(logout.status()).toBe(303);
    await externalPage.goto(`${stack.origin}/login?continue=1`);
    const card = externalPage.locator(".auth-card");
    await expect(
      card.getByRole("heading", { name: "Continue to Echo" }),
    ).toBeVisible();
    await expect(
      card.getByText("Sign in with your identity provider to access Echo."),
    ).toBeVisible();
    await expect(
      card.getByRole("link", { name: "Continue", exact: true }),
    ).toHaveAttribute("href", "/");
    expect(
      (await member.request.get(`${stack.origin}/api/v1/groups`)).status(),
    ).toBe(401);
    // Replaying the old cookie must fail even if the browser never discarded it.
    const replay = await browser.newContext();
    try {
      await replay.addCookies([session]);
      expect(
        (await replay.request.get(`${stack.origin}/api/v1/groups`)).status(),
      ).toBe(401);
    } finally {
      await replay.close();
    }
  } finally {
    await member.close();
  }
});

test.describe("manual approval", () => {
  test.use({ registration: false });

  test("explains when a verified identity needs account approval", async ({
    page,
    browser,
    stack,
  }) => {
    await setupRecovery(page, stack);
    const member = await browser.newContext();
    try {
      const externalPage = await member.newPage();
      const callback = externalPage.waitForResponse((response) =>
        response.url().startsWith(`${stack.origin}/auth/callback?`),
      );
      await login(externalPage, stack, "oidc-member");
      expect((await callback).status()).toBe(403);
      await expect(
        externalPage.getByText(
          "Your account is not enabled for sign-in. Ask an administrator to approve or link your account, or check whether it is enabled.",
        ),
      ).toBeVisible();
      expect(
        (await member.request.get(`${stack.origin}/api/v1/groups`)).status(),
      ).toBe(401);
      await page.goto(`${stack.origin}/admin/users`);
      await expect(
        page.locator('[data-management-table="pending"]'),
      ).toBeVisible();
    } finally {
      await member.close();
    }
  });
});
