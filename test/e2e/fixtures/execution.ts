import { randomUUID } from "node:crypto";
import { expect, type Page } from "@playwright/test";
import type { EchoStack } from "./stack";

// Exercise the real report path while avoiding sleeps in a disposable database.
export async function reportMeasuredRun(
  page: Page,
  stack: EchoStack,
  ping: string,
  seconds: number,
): Promise<void> {
  if (!Number.isSafeInteger(seconds) || seconds <= 0) {
    throw new Error("Expected a positive whole-second runtime");
  }
  const rid = randomUUID();
  expect((await page.request.post(`${ping}/start?rid=${rid}`)).status()).toBe(
    200,
  );
  await stack.execPostgres(`
UPDATE signal_runs SET started_at = clock_timestamp() - make_interval(secs => ${seconds})
WHERE run_id = '${rid}'::uuid;
`);
  expect((await page.request.post(`${ping}/0?rid=${rid}`)).status()).toBe(200);
}
