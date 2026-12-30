import { mkdir, rename, rm } from "node:fs/promises";
import { dirname } from "node:path";
import { fileURLToPath } from "node:url";
import type { Browser, Page } from "@playwright/test";
import { test, expect } from "../fixtures/echo";
import { loginOIDC, setupRecovery } from "../fixtures/external-auth";
import {
  openSignal,
  publishSignal,
  seedScreenshots,
  seedAdministration,
} from "./seed";

// Wait for rendered assets, including images below the viewport in a full-page capture.
async function waitForCaptureAssets(page: Page): Promise<void> {
  await page.evaluate(async () => {
    // Hidden dialogs and icon pickers contain lazy images that may never load.
    const images = [...document.images].filter(
      (image) =>
        image.getClientRects().length > 0 &&
        getComputedStyle(image).visibility === "visible",
    );
    const pending = new Set(images);
    let fontsReady = false;
    let timer = 0;

    for (const image of images) {
      image.loading = "eager";
    }

    const assets = Promise.all([
      document.fonts.ready.then(() => {
        fontsReady = true;
      }),
      ...images.map(async (image) => {
        try {
          await image.decode();
          pending.delete(image);
        } catch {
          throw new Error(
            `Cannot decode screenshot image: ${image.currentSrc || image.src}`,
          );
        }
      }),
    ]);
    const timeout = new Promise<never>((_, reject) => {
      timer = window.setTimeout(() => {
        const waiting = [...pending].map(
          (image) => image.currentSrc || image.src,
        );
        if (!fontsReady) waiting.unshift("document fonts");
        reject(
          new Error(
            `Screenshot assets not ready after 15s: ${waiting.join(", ")}`,
          ),
        );
      }, 15_000);
    });

    try {
      await Promise.race([assets, timeout]);
    } finally {
      window.clearTimeout(timer);
    }
  });
}

// Capture the current view, replacing an existing image only after success.
async function capture(page: Page, name: string): Promise<void> {
  const output = fileURLToPath(
    new URL(`../../../docs/assets/screenshots/${name}.png`, import.meta.url),
  );
  const temporary = `${output}.tmp.png`;
  console.log(`Capturing ${name}.png`);
  await waitForCaptureAssets(page);
  await page.mouse.move(0, 0);
  await mkdir(dirname(output), { recursive: true });
  try {
    await page.screenshot({
      path: temporary,
      fullPage: !(await page.locator("dialog:modal").count()),
      animations: "disabled",
      timeout: 20_000,
    });
    await rename(temporary, output);
  } finally {
    await rm(temporary, { force: true });
  }
}

// Capture both SVG previews and verify that the published pages work without a session.
async function captureSharing(page: Page, browser: Browser): Promise<void> {
  await publishSignal(page, "Kubernetes health");
  await publishSignal(page, "Nightly snapshots");
  await publishSignal(page, "Database backup");

  await expect(
    page.getByRole("img", { name: "Status badge preview" }),
  ).toBeVisible();
  await expect(
    page.getByRole("img", { name: "Availability badge preview" }),
  ).toBeVisible();
  await capture(page, "signal-badges");

  const groupURL = await page
    .getByRole("link", { name: "Group page", exact: true })
    .getAttribute("href");
  if (!groupURL) throw new Error("Missing public group URL");

  const visitor = await browser.newPage({
    viewport: page.viewportSize(),
    colorScheme: "light",
  });
  try {
    await visitor.goto(groupURL);
    await expect(
      visitor.getByRole("heading", { name: "Service status" }),
    ).toBeVisible();
    await expect(visitor.getByRole("article")).toHaveCount(3);
    await capture(visitor, "status-group");

    await visitor
      .getByRole("link", { name: "Database backup", exact: true })
      .click();
    await expect(
      visitor.getByText("Database backup", { exact: true }),
    ).toBeVisible();
    await expect(
      visitor.getByText(/Availability · last 30 days/),
    ).toBeVisible();
    await capture(visitor, "status-page");
  } finally {
    await visitor.close();
  }
}

// Capture real user workflows using one disposable, seeded application.
test("documentation screenshots", async ({ page, stack, browser }) => {
  await seedScreenshots(page, stack);
  await expect(page.locator('[data-count="active"]')).toHaveText(/^[0-9]+$/);
  await capture(page, "dashboard");

  await openSignal(page, "Database backup");
  const configuration = page.getByRole("region", {
    name: "Signal configuration",
  });
  const viewConfiguration = page.getByRole("link", {
    name: "View configuration",
    exact: true,
  });
  await expect(viewConfiguration).toBeVisible();
  await expect(
    configuration.getByRole("button", { name: "Copy ping URL", exact: true }),
  ).toContainText("/ping/database-backup");
  await expect(page.locator(".signal-metadata")).toBeVisible();
  await expect(page.locator(".signal-overview .panel")).toHaveCount(0);
  await capture(page, "signal-overview");

  // Inspect the read-only configuration modal over the overview.
  await viewConfiguration.click();
  await expect(page).toHaveURL(/\/view\?tab=overview$/);
  const inspection = page.getByRole("dialog", { name: "Signal configuration" });
  await expect(inspection).toBeVisible();
  await page.getByText("Execution monitoring", { exact: true }).click();
  const runtime = page.locator('input[name="max_runtime"]');
  await expect(runtime).toBeVisible();
  await expect(runtime).toHaveValue("2h0m0s");
  await expect(runtime).toBeDisabled();
  const degradationPercent = inspection.locator(
    'input[name="degradation_percent"]',
  );
  await expect(degradationPercent).toBeHidden();
  await inspection.getByText("Runtime degradation", { exact: true }).click();
  await expect(degradationPercent).toBeVisible();
  await expect(degradationPercent).toHaveValue("50");
  await expect(degradationPercent).toBeDisabled();
  await expect(
    page.getByRole("switch", { name: "Store failure messages" }),
  ).toBeChecked();
  await inspection.getByRole("button", { name: "Close signal editor" }).click();
  await expect(page).toHaveURL(/\/database-backup\?tab=overview$/);

  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Executions", exact: true })
    .click();
  const executions = page.getByRole("region", { name: "Execution history" });
  await expect(executions.locator(".execution-table tbody tr")).toHaveCount(17);
  await expect(
    executions.getByText("Runtime baseline", { exact: true }),
  ).toBeVisible();
  await executions.getByRole("link", { name: "7d", exact: true }).click();
  await expect(
    executions.getByRole("img", { name: /Runtime chart/ }),
  ).toBeVisible();
  const statistics = executions.locator("[data-execution-details]");
  await statistics.locator("summary").click();
  await expect(statistics).toHaveAttribute("open", "");
  const failedRun = executions
    .getByRole("button", { name: "Failure message", exact: true })
    .first();
  await failedRun.click();
  const diagnostic = page.getByRole("dialog", { name: "Failure message" });
  await expect(diagnostic.locator("pre")).toBeVisible();
  await diagnostic.getByRole("button", { name: "Close", exact: true }).click();
  await expect(diagnostic).toBeHidden();
  await capture(page, "signal-executions");

  await page.getByRole("link", { name: "Edit signal", exact: true }).click();
  const signalEditor = page.getByRole("dialog", { name: "Edit signal" });
  await expect(signalEditor).toBeVisible();
  await page.getByText("Execution monitoring", { exact: true }).click();
  await expect(page.locator('input[name="max_runtime"]')).toHaveValue("2h0m0s");
  await expect(
    page.getByRole("switch", { name: "Store failure messages" }),
  ).toBeChecked();
  await capture(page, "signal-configuration");
  await signalEditor
    .getByRole("button", { name: "Close signal editor" })
    .click();
  await expect(page).toHaveURL(/\/database-backup\?runs=7d&tab=executions$/);

  await openSignal(page, "Nightly snapshots");
  await page
    .getByRole("navigation", { name: "Signal details" })
    .getByRole("link", { name: "Activity", exact: true })
    .click();
  const failure = page
    .getByRole("region", { name: "Operational history" })
    .locator("details.failure-message")
    .first();
  await failure.locator("summary").click();
  await expect(failure.locator("pre")).toHaveText(
    "Snapshot aborted: insufficient space on destination filesystem.",
  );
  await capture(page, "signal-activity");

  await openSignal(page, "Certificate renewal");
  await expect(page.locator(".overview-status")).toHaveText("Paused");
  await expect(
    page.getByRole("button", { name: "Resume monitoring" }),
  ).toBeVisible();
  await capture(page, "signal-paused");

  const response = await page.request.get("/api/v1/groups");
  expect(response.ok()).toBeTruthy();
  const groups = (await response.json()) as {
    id: string;
    slug: string;
    name: string;
  }[];
  const group = groups.find((entry) => entry.name === "Infrastructure");
  if (!group) throw new Error("Missing Infrastructure group");

  await page.goto(`/groups/${group.slug}/receivers`);
  await capture(page, "receivers");
  await page.getByRole("link", { name: "Slack", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Slack", exact: true }),
  ).toBeVisible();
  await capture(page, "receiver-overview");
  await page.goto(`/groups/${group.slug}/receivers`);
  await page.getByRole("link", { name: "Edit receiver Slack" }).click();
  const editor = page.locator("#receiver-editor form[data-kind=webhook]");
  await expect(editor).toBeVisible();
  await capture(page, "receiver-configuration");

  // Render a representative Slack Bot notification without contacting Slack.
  await page.goto(`/groups/${group.slug}/receivers`);
  await page.getByRole("button", { name: "New receiver" }).click();
  await editor.locator("[data-preset]").selectOption("slack-bot");
  page.once("dialog", (dialog) => dialog.accept());
  await editor.getByRole("button", { name: "Apply preset" }).click();
  await editor
    .locator('[data-variable="channel"] .secret-input-surface')
    .fill("C0123456789");
  await editor.getByText("Preview", { exact: true }).click();
  await editor.locator("[data-preview-event]").selectOption("restored");
  await expect(editor.locator("[data-preview-title]")).toHaveValue(
    "Nightly backup: Restored",
  );
  await capture(page, "notification-preview");

  await page.goto("/history?kind=notification");
  const delivered = page
    .locator("#operational-events tr")
    .filter({
      has: page.locator(".delivery-delivered"),
    })
    .first();
  // The notification worker processes the seeded failure asynchronously.
  await expect
    .poll(
      async () => {
        await page.reload();
        return delivered.count();
      },
      { timeout: 30_000 },
    )
    .toBeGreaterThan(0);
  const details = delivered.locator(".history-attempts");
  await details.locator("summary").click();
  await expect(details).toHaveAttribute("open", "");
  await capture(page, "history");

  await seedAdministration(page, stack, group);
  await page.goto("/admin/groups");
  await expect(
    page
      .locator("main table")
      .getByRole("link", { name: "Infrastructure", exact: true }),
  ).toBeVisible();
  await capture(page, "groups");
  await page.goto(`/groups/${group.slug}/settings`);
  await expect(
    page.getByRole("combobox", { name: "Role for alex" }),
  ).toBeVisible();
  await capture(page, "group-settings");

  await page.goto("/admin/receivers");
  await expect(
    page
      .locator("main table")
      .getByRole("link", { name: "Operations webhook", exact: true }),
  ).toBeVisible();
  await capture(page, "global-receivers");
  await page.goto("/admin/secrets");
  await expect(
    page.locator("main table").getByText("operations-token", { exact: true }),
  ).toBeVisible();
  await capture(page, "global-secrets");
  await page.goto(`/groups/${group.slug}/secrets`);
  await expect(
    page.locator("main table").getByText("backup-token", { exact: true }),
  ).toBeVisible();
  await capture(page, "group-secrets");

  await page.goto("/admin/api-tokens");
  await expect(
    page.locator("main table").getByText("Inventory sync", { exact: true }),
  ).toBeVisible();
  await capture(page, "api-tokens");
  await page.goto("/preferences");
  await expect(page.getByRole("heading", { name: "Appearance" })).toBeVisible();
  await capture(page, "preferences");

  await page.goto("/admin/users");
  await expect(
    page.getByRole("heading", { name: "Authentication", exact: true }),
  ).toBeVisible();
  await capture(page, "users");
  await page.getByRole("button", { name: "New user" }).click();
  await expect(
    page.getByRole("dialog", { name: "New local user" }),
  ).toBeVisible();
  await capture(page, "new-user");
  await page.keyboard.press("Escape");
  await page.goto("/maintenance");
  await expect(
    page.getByRole("heading", { name: "Housekeeping schedule" }),
  ).toBeVisible();
  await expect(page.locator("#storage summary")).toHaveText(
    "Storage by history type",
  );
  await expect(page.locator("#storage table")).toBeHidden();
  await capture(page, "maintenance");

  await page.goto("/admin/system");
  await expect(
    page.getByText("No snapshot yet.", { exact: true }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Refresh", exact: true }).click();
  await expect(
    page.getByRole("heading", { name: "Instances (1)" }),
  ).toBeVisible();
  await capture(page, "system");

  await captureSharing(page, browser);
});

test.describe("OIDC administration", () => {
  test.use({ authMode: "oidc", registration: false });

  test("pending sign-in and linked identity", async ({
    page,
    stack,
    browser,
  }) => {
    await setupRecovery(page, stack);
    const visitor = await browser.newPage();
    try {
      const callback = visitor.waitForResponse((response) =>
        response.url().startsWith(`${stack.origin}/auth/callback?`),
      );
      await loginOIDC(visitor, stack, "oidc-member");
      expect((await callback).status()).toBe(403);
    } finally {
      await visitor.close();
    }

    await page.goto("/admin/users");
    const pending = page.locator('[data-management-table="pending"]');
    await expect(pending).toBeVisible();
    await capture(page, "pending-sign-ins");
    await pending
      .getByRole("textbox", { name: /^New account for / })
      .fill("alex");
    await pending.getByRole("button", { name: "Approve sign-in" }).click();
    await expect(
      page
        .locator('[data-management-table="identities"]')
        .getByText("alex", { exact: true }),
    ).toBeVisible();
    await capture(page, "oidc-identities");
  });
});
