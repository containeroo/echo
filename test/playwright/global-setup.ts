import { randomBytes } from "node:crypto";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { docker } from "./fixtures/docker";

// Build one uniquely tagged image and share a port reservation directory across workers.
export default async function globalSetup(): Promise<() => Promise<void>> {
  const image = `echo-playwright:${randomBytes(8).toString("hex")}`;
  const ports = await mkdtemp(join(tmpdir(), "echo-playwright-ports-"));
  try {
    console.log(`Building shared E2E image: ${image}`);
    await docker(["build", "--tag", image, "."]);
  } catch (error) {
    await rm(ports, { recursive: true, force: true });
    throw error;
  }
  process.env.ECHO_PLAYWRIGHT_IMAGE = image;
  process.env.ECHO_PLAYWRIGHT_PORTS = ports;

  // Playwright runs the returned cleanup after workers finish, including failed tests.
  return async () => {
    try {
      await docker(["image", "rm", image], process.env, true);
    } finally {
      delete process.env.ECHO_PLAYWRIGHT_IMAGE;
      delete process.env.ECHO_PLAYWRIGHT_PORTS;
      await rm(ports, { recursive: true, force: true });
    }
  };
}
