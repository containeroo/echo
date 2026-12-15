import { test, expect } from "../fixtures/echo";
import {
  createPrivateGroup,
  expectOrdinaryUser,
  setupRecovery,
} from "../fixtures/external-auth";

// Supply synthetic credentials to the test ingress, never identity headers to Echo.
function proxyCredentials(username: string): Record<string, string> {
  return {
    Authorization: `Basic ${Buffer.from(`${username}:e2e-password-123`).toString("base64")}`,
  };
}

const forgedIdentity = {
  "X-E2E-Verified-User": "admin",
  "X-E2E-Verified-Groups": "echo-users",
  "X-Forwarded-For": "127.0.0.1",
};

test.use({ authMode: "proxy" });

test("trusted proxy provisions users without trusting client identity headers", async ({
  page,
  browser,
  stack,
}) => {
  await setupRecovery(page, stack);
  await createPrivateGroup(page, stack);

  const anonymous = await browser.newContext();
  try {
    // Neither a direct connection nor an anonymous request via ingress may forge identity.
    for (const origin of [stack.directOrigin, stack.origin]) {
      const response = await anonymous.request.get(`${origin}/api/v1/groups`, {
        headers: forgedIdentity,
      });
      expect(response.status()).toBe(401);
    }
    for (const name of ["proxy-denied", "proxy-no-group"]) {
      const response = await anonymous.request.get(
        `${stack.origin}/api/v1/groups`,
        {
          headers: { ...proxyCredentials(name), ...forgedIdentity },
        },
      );
      expect(response.status()).toBe(403);
    }
  } finally {
    await anonymous.close();
  }

  const member = await browser.newContext({
    extraHTTPHeaders: proxyCredentials("proxy-member"),
  });
  try {
    const externalPage = await member.newPage();
    await externalPage.goto(stack.origin);
    await expectOrdinaryUser(externalPage, stack);
    // A client-supplied administrator identity must not override the verified member.
    expect(
      (
        await member.request.get(`${stack.origin}/api/v1/admin/users`, {
          headers: forgedIdentity,
        })
      ).status(),
    ).toBe(403);
    const directory = await page.request.get(
      `${stack.origin}/api/v1/admin/users`,
    );
    expect(directory.status()).toBe(200);
    expect(await directory.json()).toEqual([
      expect.objectContaining({ username: "admin", admin: true }),
      expect.objectContaining({
        username: "proxy-member",
        admin: false,
        enabled: true,
        has_external_identity: true,
        has_local_credentials: false,
      }),
    ]);
    // Account disabling must take effect on the next proxy-authenticated request.
    const disabled = await page.request.post(`${stack.origin}/admin/users`, {
      headers: { Origin: stack.origin },
      form: { username: "proxy-member", operation: "disable" },
      maxRedirects: 0,
    });
    expect(disabled.status()).toBe(303);
    expect(
      (await member.request.get(`${stack.origin}/api/v1/groups`)).status(),
    ).toBe(403);
  } finally {
    await member.close();
  }
});

test.describe("manual approval", () => {
  test.use({ registration: false });

  test("verified proxy identity needs approval before accessing Echo", async ({
    page,
    browser,
    stack,
  }) => {
    await setupRecovery(page, stack);
    const member = await browser.newContext({
      extraHTTPHeaders: proxyCredentials("proxy-pending"),
    });
    try {
      expect(
        (await member.request.get(`${stack.origin}/api/v1/groups`)).status(),
      ).toBe(403);
      await page.goto(`${stack.origin}/admin/users`);
      await expect(
        page.getByText("proxy-pending", { exact: true }),
      ).toBeVisible();
      const approved = await page.request.post(`${stack.origin}/admin/users`, {
        headers: { Origin: stack.origin },
        form: {
          operation: "approve",
          username: "proxy-pending",
          subject: "proxy-pending",
        },
        maxRedirects: 0,
      });
      expect(approved.status()).toBe(303);
      const externalPage = await member.newPage();
      await externalPage.goto(stack.origin);
      await expectOrdinaryUser(externalPage, stack);
    } finally {
      await member.close();
    }
  });
});
