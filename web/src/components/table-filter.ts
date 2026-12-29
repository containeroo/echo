import { listState } from "./list-state";
import { tableSort } from "./table-sort";
import { required } from "../lib/dom";
import { initTableTooltips } from "./table-tooltip";
import { createPagination } from "./pagination";

// Initialize search and pagination for explicitly marked management tables.
export function initManagementTables(): void {
  for (const root of document.querySelectorAll<HTMLElement>(
    "[data-management-table]",
  )) {
    initManagementTable(root);
  }
}

// Filter only public metadata explicitly provided by the server-rendered rows.
function initManagementTable(root: HTMLElement): void {
  const table = required(root, "table", HTMLTableElement);
  if (table.querySelector("[data-tooltip]"))
    initTableTooltips(table, (item) => item.dataset.tooltip ?? "");
  const toolbar = required(root, "[data-table-search-toolbar]", HTMLElement);
  const search = required(toolbar, "[data-table-search]", HTMLInputElement);
  const state = listState(root.dataset.managementTable!);
  search.value = state.read("q");
  const count = required(toolbar, "[data-table-count]", HTMLElement);
  const footer = required(root, "[data-pagination]", HTMLElement);
  const empty = required(table, "[data-table-no-results]", HTMLTableRowElement);
  const clear = document.createElement("button");
  clear.type = "button";
  clear.className = "secondary-action";
  clear.textContent = "Clear search";
  clear.addEventListener("click", () => {
    search.value = "";
    search.dispatchEvent(new Event("input"));
    search.focus();
  });
  const message = document.createElement("p");
  message.textContent = empty.cells[0]?.textContent ?? "";
  empty.cells[0]?.replaceChildren(message, clear);
  const rows = [
    ...table.querySelectorAll<HTMLTableRowElement>(
      "tbody tr[data-table-search-value]",
    ),
  ];
  const sort = tableSort(table, () => filter(true));
  const pagination = createPagination(footer);

  // Apply the search to all records before selecting the visible page.
  function filter(reset = false): void {
    const query = search.value.trim().toLowerCase();
    const matches = rows.filter((row) => {
      const value = row.dataset.tableSearchValue ?? "";
      const match = value.toLowerCase().includes(query);
      row.hidden = !match;
      return match;
    });
    count.textContent = `${matches.length} of ${rows.length}`;
    empty.hidden = rows.length === 0 || matches.length !== 0;
    sort.order(matches);
    pagination.update(matches, reset);
  }

  toolbar.hidden = rows.length === 0;
  search.addEventListener("input", () => {
    state.save({ q: search.value });
    filter(true);
  });
  filter();
}
