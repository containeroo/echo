import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { fileURLToPath } from "node:url";

const execute = promisify(execFile);
// Resolve the repository independently of Playwright's working directory.
export const root = fileURLToPath(new URL("../../..", import.meta.url));

// Run the Go subprocess protocol, preserving its diagnostics on failure.
export async function command(binary: string, args: string[]): Promise<string> {
  try {
    const { stdout, stderr } = await execute(binary, args, {
      cwd: root,
      encoding: "utf8",
      maxBuffer: 16 * 1024 * 1024,
    });
    if (stderr) process.stderr.write(stderr);
    return stdout.trim();
  } catch (error) {
    const result = error as { stderr?: string; stdout?: string };
    if (result.stderr) process.stderr.write(result.stderr);
    if (result.stdout) process.stderr.write(result.stdout);
    // Do not print generated credentials or test SQL from command arguments.
    throw new Error(`Test tool ${args[0] ?? ""} failed`);
  }
}

// Invoke the shared Go test stack executable built by global setup.
export function tool(...args: string[]): Promise<string> {
  const binary = process.env.ECHO_TEST_STACK;
  if (!binary) throw new Error("Playwright global setup has not run");
  return command(binary, args);
}
