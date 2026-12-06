import { randomBytes } from "node:crypto";
import { spawn } from "node:child_process";
import { createServer } from "node:net";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { setTimeout as delay } from "node:timers/promises";

// Maximum time allowed for the setup page to appear.
const SETUP_TIMEOUT_MS = 90_000;
// Maximum time allowed for Keycloak to start and import its realm.
const OIDC_TIMEOUT_MS = 180_000;
// Timeout for an individual readiness probe.
const SETUP_PROBE_TIMEOUT_MS = 2_000;
// Interval between setup probes.
const SETUP_POLL_INTERVAL_MS = 500;
// Entropy for setup tokens and encryption keys.
const CREDENTIAL_BYTES = 32;
// Entropy for unique disposable Compose project names.
const PROJECT_SUFFIX_BYTES = 6;

// AuthMode selects the authentication infrastructure for a disposable stack.
export type AuthMode = "local" | "proxy" | "oidc";

// EchoStack identifies a disposable application instance.
export interface EchoStack {
  origin: string;
  setupToken: string;
  directOrigin: string;
  issuer?: string;
}

const root = fileURLToPath(new URL("../../..", import.meta.url));

// Allocate a loopback port for the isolated Compose instance.
async function freePort(): Promise<number> {
  const server = createServer();
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  try {
    const address = server.address();
    if (!address || typeof address === "string")
      throw new Error("No TCP port allocated");
    return address.port;
  } finally {
    await new Promise<void>((resolve, reject) =>
      server.close((error) => (error ? reject(error) : resolve())),
    );
  }
}

// Run a command in the disposable project, keeping build output visible.
function compose(
  project: string,
  env: NodeJS.ProcessEnv,
  mode: AuthMode,
  ...args: string[]
): Promise<void> {
  return new Promise((resolve, reject) => {
    const files = ["-f", "test/playwright/compose.yaml"];
    if (mode !== "local")
      files.push("-f", `test/playwright/compose.${mode}.yaml`);
    const child = spawn(
      "docker",
      ["compose", ...files, "-p", project, ...args],
      {
        cwd: root,
        env,
        stdio: "inherit",
      },
    );
    child.once("error", reject);
    child.once("exit", (code, signal) => {
      if (code === 0) resolve();
      else
        reject(
          new Error(`Docker Compose ${args[0]} failed (${code ?? signal})`),
        );
    });
  });
}

// Wait for the real setup page to be available.
async function waitForSetup(origin: string): Promise<void> {
  const deadline = Date.now() + SETUP_TIMEOUT_MS;
  while (Date.now() < deadline) {
    try {
      const response = await fetch(`${origin}/setup`, {
        signal: AbortSignal.timeout(SETUP_PROBE_TIMEOUT_MS),
      });
      if (response.ok && (await response.text()).includes('name="setupToken"'))
        return;
    } catch {
      // The application may still be starting.
    }
    await delay(SETUP_POLL_INTERVAL_MS);
  }
  throw new Error("Echo did not expose the setup page within 90 seconds");
}

// Run a test against a fresh database and always remove the isolated Compose stack.
export async function withEchoStack(
  use: (stack: EchoStack) => Promise<void>,
  mode: AuthMode = "local",
  registration = true,
): Promise<void> {
  const project = `echo-playwright-${randomBytes(PROJECT_SUFFIX_BYTES).toString("hex")}`;
  const port = await freePort();
  const stack: EchoStack = {
    origin: `http://127.0.0.1:${port}`,
    directOrigin: `http://127.0.0.1:${port}`,
    setupToken: randomBytes(CREDENTIAL_BYTES).toString("hex"),
  };
  const env: NodeJS.ProcessEnv = {
    ...process.env,
    SCREENSHOT_PORT: String(port),
    SCREENSHOT_SETUP_TOKEN: stack.setupToken,
    SCREENSHOT_ENCRYPTION_KEY: randomBytes(CREDENTIAL_BYTES).toString("base64"),
  };
  env.E2E_AUTH_REGISTRATION = String(registration);
  let realmDir: string | undefined;
  let started = false;
  try {
    if (mode === "proxy") {
      const proxyPort = await distinctPort(port);
      stack.origin = `http://127.0.0.1:${proxyPort}`;
      env.E2E_PROXY_PORT = String(proxyPort);
    }
    if (mode === "oidc") {
      const keycloakPort = await distinctPort(port, 8080, 8081);
      stack.issuer = `http://127.0.0.1:${keycloakPort}/realms/echo-e2e`;
      env.E2E_KEYCLOAK_PORT = String(keycloakPort);
      env.E2E_OIDC_ISSUER = stack.issuer;
      env.E2E_OIDC_SESSION_SECRET =
        randomBytes(CREDENTIAL_BYTES).toString("hex");
      env.E2E_OIDC_CLIENT_SECRET =
        randomBytes(CREDENTIAL_BYTES).toString("hex");
      realmDir = await mkdtemp(join(tmpdir(), "echo-oidc-"));
      env.E2E_REALM_FILE = await prepareRealm(
        realmDir,
        stack.origin,
        env.E2E_OIDC_CLIENT_SECRET,
      );
    }
    started = true;
    await compose(project, env, mode, "up", "--build", "-d");
    await waitForSetup(stack.origin);
    if (stack.issuer) await waitForOIDC(stack.issuer);
    await use(stack);
  } catch (error) {
    if (started) {
      await compose(
        project,
        env,
        mode,
        "logs",
        "--no-color",
        "--tail=100",
      ).catch(() => {});
    }
    throw error;
  } finally {
    try {
      if (started)
        await compose(
          project,
          env,
          mode,
          "down",
          "--volumes",
          "--remove-orphans",
        );
    } finally {
      if (realmDir) await rm(realmDir, { recursive: true, force: true });
    }
  }
}

// Avoid allocating the same port for two services in one stack.
async function distinctPort(...excluded: number[]): Promise<number> {
  for (;;) {
    const port = await freePort();
    if (!excluded.includes(port)) return port;
  }
}

// Render an exact callback URI and a fresh client secret into the disposable realm.
async function prepareRealm(
  directory: string,
  origin: string,
  secret: string,
): Promise<string> {
  const template = await readFile(
    join(root, "test/playwright/realm/echo-e2e.json"),
    "utf8",
  );
  const realm = template
    .replace("__ECHO_CALLBACK__", `${origin}/auth/callback`)
    .replace("__ECHO_CLIENT_SECRET__", secret);
  const path = join(directory, "echo-e2e.json");
  await writeFile(path, realm);
  return path;
}

// Wait for Keycloak's imported realm and verify the issuer matches the configured address.
async function waitForOIDC(issuer: string): Promise<void> {
  const deadline = Date.now() + OIDC_TIMEOUT_MS;
  while (Date.now() < deadline) {
    try {
      const response = await fetch(
        `${issuer}/.well-known/openid-configuration`,
        {
          signal: AbortSignal.timeout(SETUP_PROBE_TIMEOUT_MS),
        },
      );
      if (response.ok) {
        const discovery = (await response.json()) as { issuer?: string };
        if (discovery.issuer === issuer) return;
      }
    } catch {
      // Keycloak may still be importing its realm.
    }
    await delay(SETUP_POLL_INTERVAL_MS);
  }
  throw new Error(`Keycloak did not expose the expected issuer: ${issuer}`);
}
