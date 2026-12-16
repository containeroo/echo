import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { tool } from "./tool";

export type AuthMode = "local" | "proxy" | "oidc";
export type SeedProfile = "minimal" | "screenshots" | "demo" | "large";

// Browser-visible endpoints and the Go fixture subprocess interface.
export interface EchoStack {
  execPostgres: (sql: string) => Promise<void>;
  seed: (profile: SeedProfile) => Promise<void>;
  origin: string;
  setupToken: string;
  ingestionOrigin: string;
  directOrigin: string;
  issuer?: string;
}

// Playwright owns the browser-test lifetime; Go owns provisioning and teardown.
export async function withEchoStack(
  use: (stack: EchoStack) => Promise<void>,
  mode: AuthMode = "local",
  registration = true,
  failed: () => boolean = () => false,
): Promise<void> {
  const image = process.env.ECHO_PLAYWRIGHT_IMAGE;
  const ports = process.env.ECHO_PLAYWRIGHT_PORTS;
  if (!image || !ports) throw new Error("Playwright global setup has not run");
  const directory = await mkdtemp(join(tmpdir(), "echo-e2e-stack-"));
  const path = join(directory, "state.json");
  try {
    const state = JSON.parse(
      await tool("up", path, image, ports, mode, String(registration)),
    ) as Omit<EchoStack, "execPostgres" | "seed">;
    await use({
      origin: state.origin,
      directOrigin: state.directOrigin,
      ingestionOrigin: state.ingestionOrigin,
      setupToken: state.setupToken,
      ...(state.issuer ? { issuer: state.issuer } : {}),
      execPostgres: async (sql) => {
        await tool("sql", path, sql);
      },
      seed: async (profile) => {
        await tool("seed", path, profile);
      },
    });
    if (failed()) await tool("logs", path).catch(() => {});
  } catch (error) {
    await tool("logs", path).catch(() => {});
    throw error;
  } finally {
    // Preserve private state when teardown fails, so the stack can be removed manually.
    await tool("down", path);
    await rm(directory, { recursive: true, force: true });
  }
}
