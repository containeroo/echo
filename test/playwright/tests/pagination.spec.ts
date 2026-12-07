import { test, expect } from "../fixtures/echo";

// Exercise the shared pagination component with real management and dashboard routes.
test("remember page size and paginate management tables", async ({
  page,
  stack,
  dashboard: _dashboard,
}) => {
  for (let index = 0; index < 26; index++) {
    const response = await page.request.post(
      `${stack.origin}/api/v1/admin/groups`,
      {
        headers: { Origin: stack.origin },
        data: { name: `Pagination group ${String(index).padStart(2, "0")}` },
      },
    );
    expect(response.status()).toBe(201);
  }

  await page.goto("/admin/groups");
  const groups = page.locator('[data-management-table="groups"]');
  const rows = groups.locator("tbody tr[data-table-search-value]");
  const size = groups.getByRole("combobox", { name: "Rows per page" });
  const next = groups.getByRole("button", { name: "Next page" });
  const previous = groups.getByRole("button", { name: "Previous page" });
  await expect(rows.filter({ visible: true })).toHaveCount(25);
  await expect(size).toHaveValue("25");
  await expect(previous).toBeDisabled();
  await size.selectOption("10");
  await expect(rows.filter({ visible: true })).toHaveCount(10);
  await next.click();
  await expect(groups.locator("[data-pagination-page]")).toHaveText("2 / 3");
  await page.reload();
  await expect(groups.locator("[data-pagination-page]")).toHaveText("2 / 3");

  const search = groups.getByRole("searchbox", { name: "Search groups" });
  await search.fill("Pagination group 25");
  await expect(rows.filter({ visible: true })).toHaveCount(1);
  await expect(rows.filter({ visible: true })).toContainText(
    "Pagination group 25",
  );
  await expect(groups.locator("[data-pagination]")).toBeHidden();
  await search.fill("no such group");
  await expect(
    groups.getByText("No matching groups.", { exact: true }),
  ).toBeVisible();
  await search.clear();
  await expect(groups.locator("[data-pagination-page]")).toHaveText("1 / 3");

  // A different resource uses the same preference, even after navigation.
  await page.goto("/");
  await expect(
    page.locator('[data-pagination="signals"] [data-pagination-size]'),
  ).toHaveValue("10");
  await expect(page.locator('[data-pagination="signals"]')).toBeHidden();
  await page.goto("/admin/groups");
  await expect(size).toHaveValue("10");
  await size.selectOption("100");
  await expect(rows.filter({ visible: true })).toHaveCount(await rows.count());
  await expect(next).toBeDisabled();
  await expect(size).toBeVisible();
});
