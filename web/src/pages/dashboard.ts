import { initBulk } from "./bulk";
import { updateRelativeTimes } from "../components/relative-time";
import { signalColumns } from "../components/table-view";
import { listState } from "../components/list-state";
import { tableSort } from "../components/table-sort";
import { initLabelPopovers } from "../components/label-popovers";
import { scheduleTooltip } from "./schedule-tooltip";
import { required, optional, target } from "../lib/dom";

import { initTableTooltips } from "../components/table-tooltip";
import { initReceiverControls } from "../components/receiver-controls";

const DASHBOARD_REFRESH_INTERVAL_MS = 10_000;

// Initialize live signal filters.
export function initDashboard(): void {
  const signalTable = optional(document, "#signal-status", HTMLTableElement);
  if (!signalTable) return;
  const selecting = initBulk(signalTable);
  const updateColumns = signalColumns(signalTable);
  const hideTableTooltip = initTableTooltips(signalTable, scheduleTooltip);
  let assignmentRevision = 0;
  const receiverControlsBusy = initReceiverControls(
    signalTable,
    hideTableTooltip,
    () => {
      assignmentRevision++;
    },
  );
  const signalSearch = optional(document, "#signal-search", HTMLInputElement);
  const labelFilter = optional(
    document,
    "#signal-label-filter",
    HTMLSelectElement,
  );
  const clearLabel = required(
    document,
    "#clear-label-filter",
    HTMLButtonElement,
  );
  const state = listState("signals");
  if (signalSearch) signalSearch.value = state.read("q");
  const status = state.read("status");
  let signalFilter = ["active", "waiting", "paused", "missing"].includes(status)
    ? status
    : "all";
  let selectedLabel = state.read("label");
  tableSort(signalTable, () => resetFilters());
  let timer: number | undefined;
  let request: AbortController | undefined;
  document.addEventListener("echo:request-page", () => reload());
  function reload(delay = 0) {
    request?.abort();
    window.clearTimeout(timer);
    timer = window.setTimeout(() => void refreshDashboard(true), delay);
  }
  function resetFilters(delay = 0) {
    state.save({
      q: signalSearch?.value ?? "",
      label: selectedLabel,
      status: signalFilter === "all" ? "" : signalFilter,
      page: "",
    });
    showFilters();
    reload(delay);
  }
  // Encode the exact key/value pair without collisions when values contain separators.
  function labelID(chip: HTMLElement): string {
    return JSON.stringify([
      chip.dataset.labelKey ?? "",
      chip.dataset.labelValue ?? "",
    ]);
  }

  function showFilters() {
    if (!signalTable || !labelFilter) return;
    clearLabel.hidden = !selectedLabel;
    labelFilter.value = selectedLabel;
    labelFilter.hidden = labelFilter.options.length <= 1;
    for (const chip of signalTable.querySelectorAll<HTMLElement>(
      "[data-label-key]",
    ))
      chip.setAttribute(
        "aria-pressed",
        String(labelID(chip) === selectedLabel),
      );
    for (const button of document.querySelectorAll<HTMLElement>(
      "[data-filter]",
    ))
      button.setAttribute(
        "aria-pressed",
        String(button.dataset.filter === signalFilter),
      );
  }
  function showPage() {
    const footer = required(
      document,
      '[data-pagination="signals"]',
      HTMLElement,
    );
    const { total, matches } = footer.dataset;
    required(document, "[data-results]", HTMLElement).textContent =
      matches + " of " + total;
    required(document, "[data-no-results]", HTMLElement).hidden =
      total === "0" || matches !== "0";
    showFilters();
    footer.dispatchEvent(new Event("echo:page", { bubbles: true }));
  }
  // Remove redundant trailing zero duration units without rounding nonzero values.
  function compactDurations(): void {
    for (const element of document.querySelectorAll<HTMLElement>(
      "[data-compact-duration]",
    )) {
      const value = element.textContent ?? "";
      element.textContent = value
        .replace(/(h)0m0(?:\.0+)?s$/, "$1")
        .replace(/(m)0(?:\.0+)?s$/, "$1");
    }
  }

  initLabelPopovers(signalTable);

  // Keep the other filters when changing the selected label.
  function selectLabel(value: string): void {
    if (!labelFilter) return;
    selectedLabel = value;
    labelFilter.value = value;
    resetFilters();
  }

  signalSearch?.addEventListener("input", () => resetFilters(180));
  labelFilter?.addEventListener("change", () => selectLabel(labelFilter.value));
  clearLabel.addEventListener("click", () => {
    selectLabel("");
    labelFilter?.focus();
  });
  signalTable.addEventListener("click", (event) => {
    const chip = target(event)?.closest<HTMLElement>("[data-label-key]");
    if (!chip || !labelFilter) return;
    const panel = chip.closest<HTMLElement>(".label-popover");
    panel?.hidePopover();
    const id = labelID(chip);
    selectLabel(selectedLabel === id ? "" : id);
  });
  for (const button of document.querySelectorAll<HTMLElement>(
    "[data-filter]",
  )) {
    button.addEventListener("click", () => {
      signalFilter = button.dataset.filter ?? "all";
      resetFilters();
    });
  }
  document.addEventListener("click", (event) => {
    if (!target(event)?.closest("[data-clear-filters]")) return;
    if (signalSearch) {
      signalFilter = "all";
      signalSearch.value = "";
      selectedLabel = "";
      if (labelFilter) labelFilter.value = "";

      resetFilters();
      signalSearch.focus();
    }
  });
  showPage();

  compactDurations();

  // Preserve active controls and pending receiver edits across both sides of the fetch.
  function refreshBlocked(table: HTMLTableElement): boolean {
    return (
      selecting() ||
      document.hidden ||
      document.activeElement === clearLabel ||
      table.contains(document.activeElement) ||
      table.querySelector(".label-popover:popover-open") !== null ||
      (labelFilter !== null && document.activeElement === labelFilter) ||
      document.querySelector("dialog[open]") !== null ||
      receiverControlsBusy()
    );
  }

  let lastUpdate = new Date();
  // Refresh only table bodies, preserving search, filters, and the focused control.
  async function refreshDashboard(explicit = false) {
    const table = signalTable;
    if (!table || (!explicit && (request || refreshBlocked(table)))) return;
    const controller = new AbortController();
    request = controller;
    const live = required(document, "[data-live]", HTMLElement);
    const revision = assignmentRevision;
    const url = location.href;
    table.setAttribute("aria-busy", "true");
    try {
      const response = await fetch(url, {
        signal: AbortSignal.any([
          controller.signal,
          AbortSignal.timeout(2 * DASHBOARD_REFRESH_INTERVAL_MS),
        ]),
        redirect: "error",
        cache: "no-store",
      });
      if (!response.ok) throw new Error("Refresh failed");
      const page = new DOMParser().parseFromString(
        await response.text(),
        "text/html",
      );
      if (
        controller.signal.aborted ||
        url !== location.href ||
        (!explicit && refreshBlocked(table))
      )
        return;
      if (revision !== assignmentRevision) {
        if (explicit) reload();
        return;
      }
      const body = required(
        page,
        "#signal-status tbody",
        HTMLTableSectionElement,
      );
      const selector = '[data-pagination="signals"]';
      const footer = required(page, selector, HTMLElement);
      const labels = required(page, "#signal-label-filter", HTMLSelectElement);
      hideTableTooltip();
      table.tBodies.item(0)?.replaceWith(body);
      const oldFooter = required(document, selector, HTMLElement);
      const focused = oldFooter.contains(document.activeElement)
        ? document.activeElement
        : null;
      oldFooter.replaceWith(footer);
      if (focused instanceof HTMLElement && !footer.hidden) {
        const match = footer.querySelector<HTMLElement>(
          focused.hasAttribute("data-pagination-prev")
            ? "[data-pagination-prev]"
            : focused.hasAttribute("data-pagination-next")
              ? "[data-pagination-next]"
              : "select",
        );
        (match?.matches(":disabled")
          ? footer.querySelector("select")
          : match
        )?.focus({ preventScroll: true });
      }
      labelFilter?.replaceChildren(...labels.children);
      for (const count of page.querySelectorAll<HTMLElement>("[data-count]"))
        required(
          document,
          '[data-count="' + count.dataset.count + '"]',
          HTMLElement,
        ).textContent = count.textContent;
      updateColumns();
      showPage();
      updateRelativeTimes();
      compactDurations();
      live.innerHTML = "<i></i> Live · 10s";
      lastUpdate = new Date();
      live.removeAttribute("title");
      live.classList.remove("stale");
    } catch {
      if (controller.signal.aborted) return;
      live.textContent = "Refresh unavailable";
      live.title = "Last updated " + lastUpdate.toLocaleString();
      live.classList.add("stale");
    } finally {
      if (request === controller) {
        request = undefined;
        table.removeAttribute("aria-busy");
      }
    }
  }
  setInterval(() => void refreshDashboard(), DASHBOARD_REFRESH_INTERVAL_MS);
}
