import { required } from "../lib/dom";

// Define the supported page sizes and default for all resource tables.
const MIN_PAGE_SIZE = 10;
const PAGE_SIZES = [MIN_PAGE_SIZE, 25, 50, 100];
const DEFAULT_PAGE_SIZE = 25;
const PAGE_SIZE_KEY = "echo:table-page-size";
const PAGE_SIZE_EVENT = "echo:table-page-size-changed";

// Read an optional browser preference without requiring storage availability.
function readPreference(
  storage: "localStorage" | "sessionStorage",
  key: string,
): string | null {
  try {
    return window[storage].getItem(key);
  } catch {
    return null;
  }
}

// Persist a browser preference when storage is available.
function writePreference(
  storage: "localStorage" | "sessionStorage",
  key: string,
  value: string,
): void {
  try {
    window[storage].setItem(key, value);
  } catch {
    // Pagination remains usable when browser storage is disabled.
  }
}

// Return a supported page size, rejecting invalid stored values.
function preferredPageSize(): number {
  const size = Number(readPreference("localStorage", PAGE_SIZE_KEY));
  return PAGE_SIZES.includes(size) ? size : DEFAULT_PAGE_SIZE;
}

// Read the last page for this particular table and route in the current tab.
function savedPage(key: string, size: number): number {
  const [storedSize, storedPage] = (
    readPreference("sessionStorage", key) ?? ""
  ).split(":");
  if (Number(storedSize) !== size) return 1;
  const page = Number(storedPage);
  return Number.isSafeInteger(page) && page > 0 ? page : 1;
}

// Manage pagination for a complete, already-filtered collection of rows.
export function createPagination(footer: HTMLElement) {
  const select = required(footer, "[data-pagination-size]", HTMLSelectElement);
  const previous = required(
    footer,
    "[data-pagination-prev]",
    HTMLButtonElement,
  );
  const next = required(footer, "[data-pagination-next]", HTMLButtonElement);
  const range = required(footer, "[data-pagination-range]", HTMLElement);
  const position = required(footer, "[data-pagination-page]", HTMLElement);
  const key = `echo:table-page:${location.pathname}:${footer.dataset.pagination}`;
  let pageSize = preferredPageSize();
  let currentPage = savedPage(key, pageSize);
  let matches: HTMLTableRowElement[] = [];

  // Clamp the page, update its controls and show only the matching page of rows.
  function render(): void {
    const pages = Math.max(1, Math.ceil(matches.length / pageSize));
    currentPage = Math.min(Math.max(currentPage, 1), pages);
    const start = (currentPage - 1) * pageSize;
    const end = Math.min(start + pageSize, matches.length);
    for (const [index, row] of matches.entries()) {
      row.hidden = index < start || index >= end;
    }
    footer.hidden = matches.length <= MIN_PAGE_SIZE;
    previous.disabled = currentPage === 1;
    next.disabled = currentPage === pages;
    select.value = String(pageSize);
    range.textContent = `${matches.length ? start + 1 : 0}–${end} of ${matches.length}`;
    position.textContent = `${currentPage} / ${pages}`;
    writePreference("sessionStorage", key, `${pageSize}:${currentPage}`);
  }

  // Apply a shared page-size preference, resetting every table to its first page.
  function changeSize(size: number): void {
    if (!PAGE_SIZES.includes(size) || size === pageSize) return;
    pageSize = size;
    currentPage = 1;
    render();
  }

  select.addEventListener("change", () => {
    const size = Number(select.value);
    if (!PAGE_SIZES.includes(size)) return;
    writePreference("localStorage", PAGE_SIZE_KEY, String(size));
    changeSize(size);
    // Storage events notify other tabs, not other tables in this document.
    window.dispatchEvent(
      new CustomEvent<number>(PAGE_SIZE_EVENT, { detail: size }),
    );
  });
  window.addEventListener(PAGE_SIZE_EVENT, (event) => {
    if (event instanceof CustomEvent && typeof event.detail === "number")
      changeSize(event.detail);
  });
  window.addEventListener("storage", (event) => {
    if (event.key === PAGE_SIZE_KEY || event.key === null)
      changeSize(preferredPageSize());
  });
  previous.addEventListener("click", () => {
    currentPage--;
    render();
  });
  next.addEventListener("click", () => {
    currentPage++;
    render();
  });

  return {
    // Replace the filtered collection, optionally restarting at the first page.
    update(rows: HTMLTableRowElement[], reset = false): void {
      matches = rows;
      if (reset) currentPage = 1;
      render();
    },
  };
}
