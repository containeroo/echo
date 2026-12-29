import { readPreference, writePreference } from "../lib/preferences";

// Apply density across lists, including rows replaced by live updates.
export function initTableView() {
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
