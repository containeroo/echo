import { test, expect } from "../fixtures/echo";
import { setup } from "../fixtures/seed";

// Exercise the embedded reference with the real authentication and asset routes.
test("API reference requires sign-in and loads the local specification", async ({
  page,
  stack,
}) => {
  const anonymous = await page.request.get("/api/openapi.yaml", {
    maxRedirects: 0,
  });
  expect(anonymous.status()).toBe(401);
  await setup(page, stack);
  await page.goto("/account/api-tokens");
  await expect(
    page.getByRole("link", { name: "API documentation", exact: true }),
  ).toBeVisible();
  const guide = page.getByRole("dialog", { name: "API integration examples" });
  await expect(guide).toBeHidden();
  await page.getByRole("button", { name: "Integration examples" }).click();
  await expect(guide).toBeVisible();
  await expect(guide.getByRole("tab")).toHaveCount(5);
  const example = guide.getByRole("tabpanel").locator("pre");
  await expect(example).toContainText(`${stack.origin}/api/v1/groups`);
  await expect(example).toBeVisible();
  await expect(
    guide.getByRole("link", { name: "Download OpenAPI specification" }),
  ).toBeVisible();
  await guide.getByRole("button", { name: "Close", exact: true }).click();
  await expect(guide).toBeHidden();
  const externalRequests: string[] = [];
  page.on("request", (request) => {
    if (
      request.url().startsWith("http") &&
      new URL(request.url()).origin !== stack.origin
    ) {
      externalRequests.push(request.url());
    }
  });
  await page
    .getByRole("link", { name: "API documentation", exact: true })
    .click();
  await expect(page).toHaveURL(`${stack.origin}/api/docs`);
  await expect(
    page.getByText("List accessible groups", { exact: true }).first(),
  ).toBeVisible();
  const specification = await page.request.get("/api/openapi.yaml");
  expect(specification.ok()).toBeTruthy();
  expect(await specification.text()).toContain(`${stack.origin}/api/v1`);
  expect(externalRequests).toEqual([]);
});
