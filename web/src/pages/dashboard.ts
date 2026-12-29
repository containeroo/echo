import { signalColumns } from "../components/table-view";
import { listState } from "../components/list-state";
import { tableSort } from "../components/table-sort";
import { initLabelPopovers } from "../components/label-popovers";
import { scheduleTooltip } from "./schedule-tooltip";
import { required, optional, target } from "../lib/dom";
import { createPagination } from "../components/pagination";
import { initTableTooltips } from "../components/table-tooltip";
import { initReceiverControls } from "../components/receiver-controls";

const MILLISECONDS_PER_SECOND = 1000;
const SECONDS_PER_MINUTE = 60;
const SECONDS_PER_HOUR = 60 * SECONDS_PER_MINUTE;
const SECONDS_PER_DAY = 24 * SECONDS_PER_HOUR;
const DASHBOARD_REFRESH_INTERVAL_MS = 10_000;

// Initialize live signal filters.
export function initDashboard(): void {
  const signalTable = optional(document, "#signal-status", HTMLTableElement);
  if (!signalTable) return;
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
  const sort = tableSort(signalTable, resetFilters);
  const pagination = createPagination(
    required(document, '[data-pagination="signals"]', HTMLElement),
  );

  // Reset pagination when a user changes the result set.
  function resetFilters(): void {
    state.save({
      q: signalSearch?.value ?? "",
      label: selectedLabel,
      status: signalFilter === "all" ? "" : signalFilter,
    });
    filterSignals(true);
  }

  // Encode the exact key/value pair without collisions when values contain separators.
  function labelID(chip: HTMLElement): string {
    return JSON.stringify([
      chip.dataset.labelKey ?? "",
      chip.dataset.labelValue ?? "",
    ]);
  }

  // Rebuild available labels from authorized rows, preserving the selected filter.
  function updateLabelOptions(): void {
    if (!signalTable || !labelFilter) return;
    const labels = new Map<string, string>();
    for (const chip of signalTable.querySelectorAll<HTMLElement>(
      "[data-label-key]",
    )) {
      labels.set(
        labelID(chip),
        `${chip.dataset.labelKey}=${chip.dataset.labelValue}`,
      );
    }
    if (selectedLabel && !labels.has(selectedLabel)) {
      const previous = labelFilter.selectedOptions[0];
      if (previous?.value === selectedLabel)
        labels.set(selectedLabel, previous.textContent ?? "Selected label");
      else selectedLabel = "";
    }
    const options = [...labels].sort((a, b) => a[1].localeCompare(b[1]));
    labelFilter.replaceChildren(
      new Option("All labels", ""),
      ...options.map(([value, label]) => new Option(label, value)),
    );
    labelFilter.value = selectedLabel;
    labelFilter.hidden = options.length === 0;
  }

  // Update summary counts and apply the selected status and search without a reload.
  function filterSignals(reset = false): void {
    if (!signalTable || !signalSearch) return;
    clearLabel.hidden = !selectedLabel;
    const rows = [
      ...signalTable.querySelectorAll<HTMLTableRowElement>(
        "tbody tr[data-status]",
      ),
    ];
    const counts = { active: 0, missing: 0, waiting: 0, paused: 0 };
    const matches: HTMLTableRowElement[] = [];
    const search = signalSearch.value.trim().toLowerCase();
    for (const row of rows) {
      const status = row.dataset.status;
      if (
        status === "active" ||
        status === "missing" ||
        status === "waiting" ||
        status === "paused"
      )
        counts[status]++; // summary counts cover all rows, regardless of search and pagination
      row.hidden =
        !(signalFilter === "all" || row.dataset.status === signalFilter) ||
        !(row.dataset.search ?? "").toLowerCase().includes(search) ||
        (Boolean(selectedLabel) &&
          ![...row.querySelectorAll<HTMLElement>("[data-label-key]")].some(
            (chip) => labelID(chip) === selectedLabel,
          ));
      for (const chip of row.querySelectorAll<HTMLElement>(
        "[data-label-key]",
      )) {
        chip.setAttribute(
          "aria-pressed",
          String(labelID(chip) === selectedLabel),
        );
      }
      if (!row.hidden) matches.push(row);
    }
    for (const [name, count] of Object.entries({
      total: rows.length,
      ...counts,
    })) {
      required(document, `[data-count="${name}"]`, HTMLElement).textContent =
        String(count);
    }
    sort.order(matches);
    pagination.update(matches, reset);
    required(signalTable, "[data-no-results]", HTMLElement).hidden =
      !rows.length || matches.length > 0;
    required(document, "[data-results]", HTMLElement).textContent =
      `${matches.length} of ${rows.length}`;
    for (const button of document.querySelectorAll<HTMLElement>(
      "[data-filter]",
    )) {
      button.setAttribute(
        "aria-pressed",
        String(button.dataset.filter === signalFilter),
      );
    }
  }

  // Show elapsed time while preserving the exact UTC timestamp in the title.
  function updateRelativeTimes(): void {
    for (const time of document.querySelectorAll<HTMLTimeElement>(
      "time[data-relative]",
    )) {
      const seconds = Math.floor(
        (Date.now() - Date.parse(time.dateTime)) / MILLISECONDS_PER_SECOND,
      );
      if (!Number.isFinite(seconds)) continue;
      time.textContent = relativeTime(Math.max(0, seconds));
    }
  }

  // Display at most two units so recent pings remain precise without widening the table.
  function relativeTime(seconds: number): string {
    const units: [number, string, number, string][] = [
      [SECONDS_PER_DAY, "d", SECONDS_PER_HOUR, "h"],
      [SECONDS_PER_HOUR, "h", SECONDS_PER_MINUTE, "m"],
      [SECONDS_PER_MINUTE, "m", 1, "s"],
    ];
    for (const [size, label, nextSize, nextLabel] of units) {
      if (seconds < size) continue;
      const primary = `${Math.floor(seconds / size)}${label}`;
      const remainder = Math.floor((seconds % size) / nextSize);
      return `${primary}${remainder ? ` ${remainder}${nextLabel}` : ""} ago`;
    }
    return `${seconds}s ago`;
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

  signalSearch?.addEventListener("input", resetFilters);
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
      updateLabelOptions();
      resetFilters();
      signalSearch.focus();
    }
  });
  updateLabelOptions();
  filterSignals();
  updateRelativeTimes();
  setInterval(updateRelativeTimes, MILLISECONDS_PER_SECOND);
  compactDurations();

  // Preserve active controls and pending receiver edits across both sides of the fetch.
  function refreshBlocked(table: HTMLTableElement): boolean {
    return (
      document.hidden ||
      document.activeElement === clearLabel ||
      table.contains(document.activeElement) ||
      table.querySelector(".label-popover:popover-open") !== null ||
      (labelFilter !== null && document.activeElement === labelFilter) ||
      document.querySelector("dialog[open]") !== null ||
      receiverControlsBusy()
    );
  }

  // Refresh only table bodies, preserving search, filters, and the focused control.
  async function refreshDashboard() {
    const live = document.querySelector("[data-live]");
    if (!live) return;
    try {
      const table = signalTable;
      if (!table || refreshBlocked(table)) return;
      const revision = assignmentRevision;
      const response = await fetch(location.href, {
        redirect: "error",
        cache: "no-store",
      });
      if (!response.ok) throw new Error("Refresh failed");
      const page = new DOMParser().parseFromString(
        await response.text(),
        "text/html",
      );
      const body = page.querySelector(`#${table.id} tbody`);
      if (!body) throw new Error("Unexpected response");
      // Never replace a newer assignment state with HTML fetched before the mutation.
      if (revision !== assignmentRevision || refreshBlocked(table)) return;
      hideTableTooltip();
      table.tBodies.item(0)?.replaceWith(body);
      updateColumns();
      updateLabelOptions();
      filterSignals();
      updateRelativeTimes();
      compactDurations();
      live.innerHTML = "<i></i> Live · 10s";
      live.classList.remove("stale");
    } catch {
      live.textContent = "Refresh unavailable";
      live.classList.add("stale");
    } finally {
      // Schedule only after completion so dashboard requests cannot overlap.
      setTimeout(refreshDashboard, DASHBOARD_REFRESH_INTERVAL_MS);
    }
  }
  setTimeout(refreshDashboard, DASHBOARD_REFRESH_INTERVAL_MS);
}
