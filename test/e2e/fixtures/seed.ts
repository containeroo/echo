import { randomBytes } from "node:crypto";
import type { Page } from "@playwright/test";
import type { EchoStack } from "./stack";

// Create the initial administrator through the actual browser setup form.
export async function setup(
  page: Page,
  { origin, setupToken }: EchoStack,
  password = randomBytes(24).toString("hex"),
): Promise<void> {
  await page.goto(`${origin}/setup`);
  await page.locator("[name=setupToken]").fill(setupToken);
  await page.locator("[name=username]").fill("admin");
  await page.locator("[name=password]").fill(password);
  await page.locator("[name=confirmPassword]").fill(password);
  await page.getByRole("button", { name: "Create administrator" }).click();
  await page.waitForURL(
    (url) => url.pathname === "/" || url.pathname === "/login",
  );
  if (new URL(page.url()).pathname === "/login") {
    await page.locator("[name=username]").fill("admin");
    await page.locator("[name=password]").fill(password);
    await page.getByRole("button", { name: "Sign in" }).click();
    await page.waitForURL(`${origin}/`);
  }
  await page.getByRole("heading", { name: "Signals", exact: true }).waitFor();
}

// Populate the shared minimal fixture using the Go storage importer.
export async function seed(_page: Page, stack: EchoStack): Promise<void> {
  await stack.seed("minimal");
}
