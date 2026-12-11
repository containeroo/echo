import { spawn } from "node:child_process";
import { fileURLToPath } from "node:url";

// Resolve the repository independently of the caller's working directory.
export const root = fileURLToPath(new URL("../../..", import.meta.url));

// Run Docker, hiding routine Compose output while retaining diagnostics on failure.
export function docker(
  args: string[],
  env: NodeJS.ProcessEnv = process.env,
  quiet = false,
): Promise<void> {
  return new Promise((resolve, reject) => {
    const child = spawn("docker", args, {
      cwd: root,
      env,
      stdio: quiet ? ["ignore", "pipe", "pipe"] : "inherit",
    });
    let output = "";
    child.stdout?.on("data", (chunk: Buffer) => {
      output += chunk.toString();
    });
    child.stderr?.on("data", (chunk: Buffer) => {
      output += chunk.toString();
    });
    child.once("error", reject);
    child.once("close", (code, signal) => {
      if (code === 0) {
        resolve();
        return;
      }
      reject(
        new Error(
          `Docker ${args.join(" ")} failed (${code ?? signal})\n${output}`,
        ),
      );
    });
  });
}
