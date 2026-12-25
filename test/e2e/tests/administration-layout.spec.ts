import { test, expect } from "../fixtures/echo";

test("administration pages align titles and first panels", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  let reference: number[] | undefined;

  for (const path of [
    "groups",
    "receivers",
    "secrets",
    "users",
    "api-tokens",
    "system",
  ]) {
    await page.goto(`/admin/${path}`);
    const heading = page.locator("main .management-page-heading h1");
    const panel = page.locator("main > .panel").first();
    await expect(heading).toBeVisible();
    await expect(panel).toBeVisible();
    const titleBox = await heading.boundingBox();
    const panelBox = await panel.boundingBox();
    if (!titleBox || !panelBox) throw new Error(`Missing layout for ${path}`);
    const positions = [
      titleBox.x,
      titleBox.y,
      panelBox.x,
      panelBox.y,
      panelBox.width,
    ];
    reference ??= positions;
    for (const [index, position] of positions.entries()) {
      const expected = reference[index];
      if (expected === undefined) {
        throw new Error(`Missing reference position at index ${index}`);
      }
      expect(Math.abs(position - expected), path).toBeLessThanOrEqual(1);
    }
  }
});

test("administration pages fit a narrow viewport", async ({
  page,
  dashboard: _dashboard,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });

  for (const path of [
    "groups",
    "receivers",
    "secrets",
    "users",
    "api-tokens",
    "system",
  ]) {
    await page.goto(`/admin/${path}`);
    await expect(
      page.locator("main .management-page-heading h1"),
    ).toBeVisible();
    const overflow = await page.evaluate(
      () =>
        document.documentElement.scrollWidth -
        document.documentElement.clientWidth,
    );
    expect(overflow, path).toBeLessThanOrEqual(1);
  }
});
