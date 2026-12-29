import { listState } from "./list-state";

// Compare the rendered name or an exact value supplied by the template.
function key(row: HTMLTableRowElement, index: number): string {
  const cell = row.cells[index];
  if (!cell) return "";
  if (cell.dataset.sortValue !== undefined) return cell.dataset.sortValue;
  if (cell.dataset.label === "Status" && row.dataset.status)
    return row.dataset.status;
  const time = cell.querySelector("time");
  if (time?.dateTime) return time.dateTime;
  return (cell.querySelector(".resource-name") ?? cell).textContent.trim();
}

// Sort all matching records before pagination, retaining source order for ties.
export function tableSort(table: HTMLTableElement, changed: () => void) {
  const collator = new Intl.Collator(undefined, {
    numeric: true,
    sensitivity: "base",
  });
  const columns = new Map<string, HTMLTableCellElement>();
  const state = listState(
    table.closest<HTMLElement>("[data-management-table]")?.dataset
      .managementTable ?? "signals",
  );
  let selected = state.read("sort");
  let descending = state.read("desc") === "1";
  const headers = table.tHead?.rows[0]?.cells ?? [];
  for (const cell of headers) {
    const name = cell.textContent.trim();
    if (
      !name ||
      ["Actions", "Receivers", "New account", "Existing account"].includes(name)
    )
      continue;
    columns.set(name, cell);
    const button = document.createElement("button");
    button.type = "button";
    button.className = "sort-column";
    button.textContent = name;
    button.addEventListener("click", () => {
      descending = selected === name && !descending;
      selected = name;
      state.save({ sort: name, desc: descending ? "1" : "" });
      changed();
    });
    cell.replaceChildren(button);
  }
  return {
    order(rows: HTMLTableRowElement[]) {
      const header = columns.get(selected);
      for (const cell of columns.values()) {
        if (cell === header)
          cell.setAttribute(
            "aria-sort",
            descending ? "descending" : "ascending",
          );
        else cell.removeAttribute("aria-sort");
      }
      if (!header || !rows.length) return;
      const entries = rows.map((row) => ({
        row,
        value: key(row, header.cellIndex),
      }));
      entries.sort(
        (a, b) => (descending ? -1 : 1) * collator.compare(a.value, b.value),
      );
      const body = table.tBodies[0];
      if (!body) return;
      const fragment = document.createDocumentFragment();
      for (const [i, entry] of entries.entries()) {
        rows[i] = entry.row;
        fragment.append(entry.row);
      }
      body.prepend(fragment);
    },
  };
}
