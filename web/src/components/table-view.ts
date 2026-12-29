import { readPreference, writePreference } from "../lib/preferences";

// Apply density across lists, including rows replaced by live updates.
export function initTableView() {
  const share = document.querySelector<HTMLButtonElement>("[data-share-view]");
  share?.addEventListener("click", () => {
    share.dataset.copy = dashboardLink(new URL(location.href)).href;
    share.dataset.copyLabel = "";
  });
  const key = "echo:density";
  const setDensity = (value: string) =>
    document.body.classList.toggle("compact-tables", value === "compact");
  const value = readPreference("localStorage", key) ?? "comfortable";
  setDensity(value);
  for (const select of document.querySelectorAll<HTMLSelectElement>(
    "[data-density]",
  )) {
    select.value = value;
    select.closest("label")?.removeAttribute("hidden");
    select.addEventListener("change", () => {
      setDensity(select.value);
      writePreference("localStorage", key, select.value);
    });
  }
  document
    .querySelector('[data-open-dialog="table-view"]')
    ?.removeAttribute("hidden");
}

// Match by heading because the group column is only present in aggregate views.
export function signalColumns(table: HTMLTableElement) {
  const controls = document.querySelectorAll<HTMLInputElement>(
    ".column-options input",
  );
  const key = (input: HTMLInputElement) => "echo:hide-column:" + input.value;
  const headers = [...(table.tHead?.rows[0]?.cells ?? [])];
  function apply() {
    for (const control of controls) {
      const header = headers.find(
        (cell) => cell.textContent.trim() === control.value,
      );
      if (!header) continue;
      header.hidden = !control.checked;
      for (const row of table.tBodies[0]?.rows ?? []) {
        const cell = row.cells[header.cellIndex];
        if (cell && cell.colSpan === 1) cell.hidden = header.hidden;
      }
    }
  }
  for (const input of controls) {
    input.checked = readPreference("localStorage", key(input)) !== "true";
    input.addEventListener("change", () => {
      writePreference("localStorage", key(input), String(!input.checked));
      apply();
    });
  }
  apply();
  return apply;
}

// Only share list state. Never copy unrelated query parameters or fragments.
export function dashboardLink(source: URL) {
  const url = new URL(location.pathname, location.origin);
  for (const name of ["q", "status", "label", "sort", "desc"]) {
    const value = source.searchParams.get(name);
    if (value) url.searchParams.set(name, value);
  }
  return url;
}
