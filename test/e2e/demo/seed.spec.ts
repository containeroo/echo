import { randomBytes } from "node:crypto";
import { readFile } from "node:fs/promises";
import { test } from "@playwright/test";
import { withEchoStack } from "../fixtures/stack";
import { seedScreenshots } from "../screenshots/seed";

// The demo reuses the screenshot data but deliberately retains its private stack.
test("seed an interactive demo", async ({ browser }) => {
  const stateFile = process.env.ECHO_DEMO_STATE;
  test.skip(!stateFile, "Run make seed-isolated to retain a demo stack");
  if (!stateFile) return;
  const password = randomBytes(24).toString("hex");
  const receiverURL = process.env.DEMO_RECEIVER_URL || "";
  if (receiverURL) {
    const url = new URL(receiverURL);
    if (!["http:", "https:"].includes(url.protocol))
      throw new Error("DEMO_RECEIVER_URL must be HTTP or HTTPS");
  }
  await withEchoStack(
    async (stack) => {
      const page = await browser.newPage({ baseURL: stack.origin });
      try {
        await seedScreenshots(page, stack, password, receiverURL);
        const sql = await readFile(
          new URL("./history.sql", import.meta.url),
          "utf8",
        );
        await stack.execPostgres(sql);
        console.log(`Demo Echo: ${stack.origin}/`);
        console.log(`Ingestion: ${stack.ingestionOrigin}/`);
        console.log(`Username: admin\nPassword: ${password}`);
        console.log("Remove the disposable demo with make seed-down.");
      } finally {
        await page.close();
      }
    },
    "local",
    true,
    () => false,
    { stateFile, adminPassword: password },
  );
});
