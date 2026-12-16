import { randomBytes } from "node:crypto";
import { createServer } from "node:net";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { docker, root } from "./docker";

// Maximum time allowed for the setup page to appear.
const SETUP_TIMEOUT_MS = 90_000;
// Maximum time allowed for Keycloak to start and import its realm.
const OIDC_TIMEOUT_MS = 180_000;
// Timeout for an individual readiness probe.
const SETUP_PROBE_TIMEOUT_MS = 2_000;
// Interval between setup probes.
const SETUP_POLL_INTERVAL_MS = 500;
// Entropy for setup tokens and OIDC secrets.
const CREDENTIAL_BYTES = 32;
// Random bytes encoded as 32 literal ASCII bytes for AES-256.
const RECEIVER_KEY_RANDOM_BYTES = 24;
// Entropy for unique disposable Compose project names.
const PROJECT_SUFFIX_BYTES = 6;

// AuthMode selects the authentication infrastructure for a disposable stack.
export type AuthMode = "local" | "proxy" | "oidc";

// EchoStack identifies an application instance used by development fixtures.
export interface EchoStack {
  // Execute fixture SQL only in the selected development PostgreSQL service.
  execPostgres: (sql: string) => Promise<void>;
  origin: string;
  setupToken: string;
  ingestionOrigin: string;
  directOrigin: string;
  issuer?: string;
}

// Reserve a free loopback port for the entire suite, preventing reuse by another worker.
async function freePort(...excluded: number[]): Promise<number> {
  const directory = process.env.ECHO_PLAYWRIGHT_PORTS;
  if (!directory) throw new Error("Playwright global setup has not run");

  for (;;) {
    const port = await availablePort();
    if (excluded.includes(port)) continue;
    try {
      // The atomic directory creation coordinates independent worker processes.
      await mkdir(join(directory, String(port)));
      return port;
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "EEXIST") throw error;
    }
  }
}

// Ask the operating system for an unused TCP port on the loopback interface.
async function availablePort(): Promise<number> {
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

// Run Compose for one isolated stack, printing service logs only when requested.
function compose(
  project: string,
  env: NodeJS.ProcessEnv,
  mode: AuthMode,
  ...args: string[]
): Promise<void> {
  const files = ["-f", "test/e2e/compose/compose.yaml"];
  if (mode !== "local")
    files.push("-f", `test/e2e/compose/compose.${mode}.yaml`);
  return docker(
    ["compose", ...files, "-p", project, ...args],
    env,
    args[0] !== "logs",
  );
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

// RetainedStack identifies the private state file for an explicitly retained demo stack.
interface RetainedStack {
  stateFile: string;
  adminPassword: string;
}

// Write only generated Compose values; keep local demo credentials private.
async function saveRetainedStack(
  project: string,
  env: NodeJS.ProcessEnv,
  retain: RetainedStack,
): Promise<void> {
  const keys = [
    "ECHO_PLAYWRIGHT_IMAGE",
    "SCREENSHOT_PORT",
    "INGESTION_PORT",
    "SCREENSHOT_SETUP_TOKEN",
    "SCREENSHOT_ENCRYPTION_KEY",
  ];
  const values = keys.map((key) => {
    const value = env[key];
    if (!value || value.includes("\r") || value.includes("\n"))
      throw new Error(`Missing demo setting: ${key}`);
    return `${key}=${value}`;
  });
  await writeFile(
    retain.stateFile,
    [
      `COMPOSE_PROJECT_NAME=${project}`,
      ...values,
      `DEMO_ADMIN_PASSWORD=${retain.adminPassword}`,
      "",
    ].join("\n"),
    { flag: "wx", mode: 0o600 },
  );
}

// Run against a fresh database; only the explicitly retained demo survives success.
export async function withEchoStack(
  use: (stack: EchoStack) => Promise<void>,
  mode: AuthMode = "local",
  registration = true,
  failed: () => boolean = () => false,
  retain?: RetainedStack,
): Promise<void> {
  if (!process.env.ECHO_PLAYWRIGHT_IMAGE)
    throw new Error("Playwright global setup has not run");
  if (retain && mode !== "local")
    throw new Error("Only local demo stacks can be retained");
  const project = `echo-playwright-${randomBytes(PROJECT_SUFFIX_BYTES).toString("hex")}`;
  const port = await freePort();
  const ingestionPort = await freePort(port);
  const stack: EchoStack = {
    execPostgres: (sql) =>
      compose(
        project,
        env,
        mode,
        "exec",
        "-T",
        "postgres",
        "psql",
        "-X",
        "-v",
        "ON_ERROR_STOP=1",
        "-U",
        "echo",
        "-d",
        "echo",
        "-c",
        sql,
      ),
    origin: `http://127.0.0.1:${port}`,
    ingestionOrigin: `http://127.0.0.1:${ingestionPort}`,
    directOrigin: `http://127.0.0.1:${port}`,
    setupToken: randomBytes(CREDENTIAL_BYTES).toString("hex"),
  };
  const env: NodeJS.ProcessEnv = {
    ...process.env,
    INGESTION_PORT: String(ingestionPort),
    SCREENSHOT_PORT: String(port),
    SCREENSHOT_SETUP_TOKEN: stack.setupToken,
    SCREENSHOT_ENCRYPTION_KEY: randomBytes(RECEIVER_KEY_RANDOM_BYTES).toString(
      "base64",
    ),
  };
  env.E2E_AUTH_REGISTRATION = String(registration);
  let realmDir: string | undefined;
  let started = false;
  let stateSaved = false;
  let retained = false;
  try {
    if (mode === "proxy") {
      const proxyPort = await freePort(port, ingestionPort);
      stack.origin = `http://127.0.0.1:${proxyPort}`;
      env.E2E_PROXY_PORT = String(proxyPort);
    }
    if (mode === "oidc") {
      const keycloakPort = await freePort(
        port,
        ingestionPort,
        8080,
        8081,
        8082,
      );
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
    if (retain) {
      await saveRetainedStack(project, env, retain);
      stateSaved = true;
    }
    started = true;
    await compose(project, env, mode, "up", "--no-build", "-d");
    await waitForSetup(stack.origin);
    if (stack.issuer) await waitForOIDC(stack.issuer);
    await use(stack);
    retained = Boolean(retain) && !failed();
    // Playwright reports assertion failures through testInfo during fixture teardown.
    if (failed())
      await compose(
        project,
        env,
        mode,
        "logs",
        "--no-color",
        "--tail=100",
      ).catch(() => {});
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
      if (!retained) {
        if (started)
          await compose(
            project,
            env,
            mode,
            "down",
            "--volumes",
            "--remove-orphans",
          );
        // If teardown fails, retain the state file so make seed-down can retry it.
        if (stateSaved && retain) await rm(retain.stateFile);
      }
    } finally {
      if (realmDir) await rm(realmDir, { recursive: true, force: true });
    }
  }
}

// Render an exact callback URI and a fresh client secret into the disposable realm.
async function prepareRealm(
  directory: string,
  origin: string,
  secret: string,
): Promise<string> {
  const template = await readFile(
    join(root, "test/e2e/compose/echo-e2e.json"),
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
