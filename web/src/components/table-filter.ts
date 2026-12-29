import { listState } from "./list-state";
import { tableSort } from "./table-sort";
import { required } from "../lib/dom";
import { initTableTooltips } from "./table-tooltip";
import { navigateList } from "./pagination";

const searchDelay = 350;

// Use fresh server markup for account actions, permission checks and per-row dialogs.
export function initManagementTables() {
  for (const root of document.querySelectorAll<HTMLElement>(
    "[data-management-table]",
  )) {
    const table = required(root, "table", HTMLTableElement);
    if (table.querySelector("[data-tooltip]"))
      initTableTooltips(table, (item) => item.dataset.tooltip ?? "");
    const toolbar = required(root, "[data-table-search-toolbar]", HTMLElement);
    const search = required(toolbar, "[data-table-search]", HTMLInputElement);
    const state = listState(root.dataset.managementTable!);
    search.value = state.read("q");
    const footer = required(root, "[data-pagination]", HTMLElement);
    const { total, matches } = footer.dataset;
    required(toolbar, "[data-table-count]", HTMLElement).textContent =
      matches + " of " + total;
    toolbar.hidden = total === "0";
    const empty = required(
      table,
      "[data-table-no-results]",
      HTMLTableRowElement,
    );
    empty.hidden = total === "0" || matches !== "0";
    const clear = document.createElement("button");
    clear.type = "button";
    clear.className = "secondary-action";
    clear.textContent = "Clear search";
    const message = document.createElement("p");
    message.textContent = empty.cells[0]?.textContent ?? "";
    empty.cells[0]?.replaceChildren(message, clear);
    let timer: number | undefined;
    function submit() {
      window.clearTimeout(timer);
      state.save({ q: search.value, page: "" });
      navigateList(search);
    }
    clear.addEventListener("click", () => {
      search.value = "";
      submit();
    });
    search.addEventListener("input", (event) => {
      window.clearTimeout(timer);
      if (event instanceof InputEvent && event.isComposing) return;
      timer = window.setTimeout(submit, searchDelay);
    });
    search.addEventListener("keydown", (event) => {
      if (event.key === "Enter" && !event.isComposing) {
        event.preventDefault();
        submit();
      }
    });
    tableSort(table, () => {
      state.save({ page: "", q: search.value });
      navigateList();
    });
  }
}
