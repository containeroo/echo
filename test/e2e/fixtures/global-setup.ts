import { mkdtemp, mkdir, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { command } from "./tool";

// Build the shared Go stack tool and one application image for all browser workers.
export default async function globalSetup(): Promise<() => Promise<void>> {
  const directory = await mkdtemp(join(tmpdir(), "echo-playwright-"));
  const binary = join(directory, "echo-test-stack");
  const ports = join(directory, "ports");
  let image = "";
  try {
    await mkdir(ports);
    await command("go", ["build", "-o", binary, "./test/stack/cmd"]);
    image = await command(binary, ["build"]);
  } catch (error) {
    await rm(directory, { recursive: true, force: true });
    throw error;
  }
  process.env.ECHO_TEST_STACK = binary;
  process.env.ECHO_PLAYWRIGHT_IMAGE = image;
  process.env.ECHO_PLAYWRIGHT_PORTS = ports;
  return async () => {
    try {
      await command(binary, ["image-rm", "--image", image]);
    } finally {
      delete process.env.ECHO_TEST_STACK;
      delete process.env.ECHO_PLAYWRIGHT_IMAGE;
      delete process.env.ECHO_PLAYWRIGHT_PORTS;
      await rm(directory, { recursive: true, force: true });
    }
  };
}
