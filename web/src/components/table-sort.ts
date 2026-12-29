import { listState } from "./list-state";

// Expose the server sort order on both header buttons and the mobile selector.
export function tableSort(table: HTMLTableElement, changed: () => void) {
  const columns = new Map<string, HTMLTableCellElement>();
  const root = table.closest<HTMLElement>(
    "[data-management-table],#signal-overview",
  );
  const state = listState(root?.dataset.managementTable ?? "signals");
  let selected =
    root?.querySelector<HTMLElement>("[data-pagination]")?.dataset.sortColumn ??
    "";
  let descending = state.read("desc") === "1";
  const mobile = document.createElement("select");
  mobile.className = "mobile-sort";
  mobile.setAttribute("aria-label", "Sort by");
  const headers = table.tHead?.rows[0]?.cells ?? [];
  for (const cell of headers) {
    const key = cell.dataset.sort;
    if (!key) continue;
    const name = cell.textContent.trim();
    columns.set(key, cell);
    mobile.add(new Option(name + " ↑", key));
    mobile.add(new Option(name + " ↓", "-" + key));
    const button = document.createElement("button");
    button.type = "button";
    button.className = "sort-column";
    button.textContent = name;
    button.addEventListener("click", () => {
      descending = selected === key && !descending;
      selected = key;
      state.save({ sort: key, desc: descending ? "1" : "" });
      reflect();
      changed();
    });
    cell.replaceChildren(button);
  }
  if (columns.size) {
    if (!columns.has(selected)) selected = "";
    mobile.add(new Option("Sort by…", ""), 0);
    mobile.addEventListener("change", () => {
      descending = mobile.value.startsWith("-");
      selected = descending ? mobile.value.slice(1) : mobile.value;
      state.save({ sort: selected, desc: descending ? "1" : "" });
      reflect();
      changed();
    });
    root?.querySelector(".list-toolbar")?.append(mobile);
  }
  reflect();
  function reflect() {
    mobile.value = (descending ? "-" : "") + selected;
    mobile.options[0]!.disabled = !!selected;
    const header = columns.get(selected);
    for (const cell of columns.values()) {
      if (cell === header)
        cell.setAttribute("aria-sort", descending ? "descending" : "ascending");
      else cell.removeAttribute("aria-sort");
    }
  }
}
