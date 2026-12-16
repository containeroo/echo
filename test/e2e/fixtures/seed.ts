import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";
import type { Page } from "@playwright/test";
import type { EchoStack } from "./stack";

interface ID {
  id: string;
}
interface SavedSignal extends ID {
  ping_path: string;
  permanent_ping_path: string;
}
type Schedule =
  | { every: string; cron?: never; timezone?: never }
  | { every?: never; cron: string; timezone: string };
type SignalInput = Schedule & {
  title: string;
  description?: string;
  labels?: Record<string, string>;
  ping_alias: string;
  grace_period: string;
  receiver_ids: string[];
  secure?: boolean;
  ping_token?: string;
};
interface ReceiverInput {
  name: string;
  kind: "webhook";
  icon: string;
  settings: { url: string; method: "GET" | "POST" };
}
interface Example {
  group: ID;
  signal: SignalInput;
  status: "active" | "waiting" | "missing";
}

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

// Submit data using the authenticated browser session and same-origin write protection.
async function create(
  page: Page,
  origin: string,
  path: string,
  data: SignalInput | ReceiverInput | { name: string },
): Promise<Record<string, unknown>> {
  const response = await page.request.post(`${origin}${path}`, {
    headers: { Origin: origin },
    data,
  });
  assert.equal(response.status(), 201, `POST ${path}: ${response.status()}`);
  const result: unknown = await response.json();
  assert.ok(
    result && typeof result === "object" && !Array.isArray(result),
    `Invalid response: ${path}`,
  );
  return result as Record<string, unknown>;
}

// Validate the generated identifier returned by the API.
function identifier(result: Record<string, unknown>): ID {
  assert.ok(
    typeof result.id === "string" && result.id.length > 0,
    "Missing created ID",
  );
  return { id: result.id };
}

// Create a signal and validate the returned ping endpoints.
async function createSignal(
  page: Page,
  origin: string,
  group: ID,
  data: SignalInput,
): Promise<SavedSignal> {
  const result = await create(
    page,
    origin,
    `/api/v1/groups/${group.id}/signals`,
    data,
  );
  assert.ok(
    typeof result.ping_path === "string" &&
      typeof result.permanent_ping_path === "string",
    "Missing ping paths",
  );
  return {
    ...identifier(result),
    ping_path: result.ping_path,
    permanent_ping_path: result.permanent_ping_path,
  };
}

// SeedOptions keeps local development examples separate from existing resources.
export interface SeedOptions {
  // Prefix local demo group names to avoid ordinary development groups.
  groupPrefix?: string;
  // Use the actual management listener when the server runs on the host.
  healthURL?: string;
}

// Populate the real application through its documented API and ping endpoints.
export async function seed(
  page: Page,
  { origin, ingestionOrigin }: EchoStack,
  receiverURL = "",
  options: SeedOptions = {},
): Promise<Record<string, string>> {
  const infrastructure = identifier(
    await create(page, origin, "/api/v1/admin/groups", {
      name: `${options.groupPrefix ?? ""}Infrastructure`,
    }),
  );
  const applications = identifier(
    await create(page, origin, "/api/v1/admin/groups", {
      name: `${options.groupPrefix ?? ""}Applications`,
    }),
  );
  const receiver = async (group: ID, name: string, icon: string): Promise<ID> =>
    identifier(
      await create(page, origin, `/api/v1/groups/${group.id}/receivers`, {
        name,
        kind: "webhook",
        icon,
        // Tests use the local health endpoint; only the demo may explicitly opt into a webhook sink.
        settings: receiverURL
          ? { url: receiverURL, method: "POST" }
          : {
              url: options.healthURL ?? "http://127.0.0.1:8081/healthz",
              method: "GET",
            },
      }),
    );
  const slack = await receiver(infrastructure, "Slack", "slack");
  const alertmanager = await receiver(
    infrastructure,
    "Alertmanager",
    "alertmanager",
  );
  const discord = await receiver(applications, "Discord", "discord");
  const examples: Example[] = [
    {
      group: infrastructure,
      signal: {
        title: "Database backup",
        description: "Daily backup to object storage",
        labels: { environment: "production", service: "postgresql" },
        ping_alias: "database-backup",
        every: "24h",
        grace_period: "30m",
        receiver_ids: [slack.id],
      },
      status: "active",
    },
    {
      group: infrastructure,
      signal: {
        title: "Kubernetes health",
        ping_alias: "cluster-health",
        every: "5m",
        grace_period: "2m",
        receiver_ids: [alertmanager.id],
      },
      status: "active",
    },
    {
      group: infrastructure,
      signal: {
        title: "Nightly snapshots",
        description: "Persistent volume snapshots",
        labels: { environment: "production", severity: "critical" },
        ping_alias: "nightly-snapshots",
        cron: "0 2 * * *",
        timezone: "UTC",
        grace_period: "1h",
        receiver_ids: [slack.id, alertmanager.id],
      },
      status: "missing",
    },
    {
      group: applications,
      signal: {
        title: "Search index",
        labels: { environment: "staging" },
        ping_alias: "search-index",
        every: "1h",
        grace_period: "10m",
        receiver_ids: [discord.id],
      },
      status: "active",
    },
    {
      group: applications,
      signal: {
        title: "Weekly report",
        ping_alias: "weekly-report",
        cron: "0 8 * * 1",
        timezone: "UTC",
        grace_period: "30m",
        receiver_ids: [discord.id],
      },
      status: "waiting",
    },
    {
      group: applications,
      signal: {
        title: "Certificate renewal",
        ping_alias: "cert-renewal",
        every: "24h",
        grace_period: "2h",
        receiver_ids: [discord.id],
        secure: true,
        ping_token: randomBytes(32).toString("hex"),
      },
      status: "active",
    },
  ];
  const dashboards: Record<string, string> = {};
  for (const { group, signal, status } of examples) {
    const saved = await createSignal(page, origin, group, signal);
    dashboards[signal.title] = `/groups/${group.id}/signals`;
    if (status === "waiting") continue;
    assert.equal(saved.ping_path, `/ping/${signal.ping_alias}`);
    const headers: Record<string, string> = signal.ping_token
      ? { Authorization: `Bearer ${signal.ping_token}` }
      : {};
    const ping = await page.request.post(
      `${ingestionOrigin}${saved.ping_path}`,
      {
        headers,
      },
    );
    assert.equal(ping.status(), 200, `Ping ${signal.ping_alias}`);
    if (status === "missing") {
      const fail = await page.request.post(
        `${ingestionOrigin}${saved.ping_path}/fail`,
        {
          headers,
        },
      );
      assert.equal(fail.status(), 200, `Fail ${signal.ping_alias}`);
    }
  }
  return dashboards;
}
