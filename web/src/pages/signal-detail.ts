import { initAvailability } from "./availability";
import { clearFieldError } from "../components/field-errors";
import { initDurationChart } from "./duration-chart";
import { initExecutionDiagnostics } from "./execution-diagnostics";

// Match the dashboard refresh interval without reloading the selected page.
const SIGNAL_DETAIL_REFRESH_INTERVAL_MS = 10_000;

// Update live signal details without replacing configuration controls or activity filters.
export function initSignalDetail(): void {
  if (!document.querySelector("[data-signal-detail]")) return;
  initAvailability();
  initDurationChart(document);
  initExecutionDiagnostics();
  initBadgeDraft();
  initPingIntegrations();
  const feedback = document.querySelector<HTMLElement>(
    "[data-execution-refresh]",
  );
  // The activity filter can change the current URL without a full navigation.
  function syncEditorLinks(): void {
    const query = new URLSearchParams(location.search);
    const selected = document.querySelector<HTMLAnchorElement>(
      '[data-signal-detail] a[aria-current="page"]',
    );
    if (!selected) return;
    const tab = new URL(selected.href).searchParams.get("tab");
    if (tab) query.set("tab", tab);
    for (const link of document.querySelectorAll<HTMLAnchorElement>(
      "[data-signal-editor-link]",
    )) {
      const url = new URL(link.href);
      url.search = query.toString();
      link.href = url.href;
    }
  }

  document.addEventListener("echo:history-filtered", syncEditorLinks);
  syncEditorLinks();
  let pending = false;
  let stopped = false;
  let controller: AbortController | undefined;

  // Keep an in-flight response from replacing sections after the editor opens.
  function refreshBlocked(): boolean {
    return (
      stopped ||
      document.hidden ||
      document.querySelector(
        "#signal-editor[open], #reset-runtime-baseline[open], #execution-diagnostic[open], #ping-integrations[open]",
      ) !== null
    );
  }

  // Refresh only marked sections from the authorized server-rendered page.
  async function refresh(): Promise<void> {
    if (pending || refreshBlocked()) return;
    pending = true;
    controller = new AbortController();
    const url = new URL(window.location.href);
    // Activity has its own refresh and pagination; only its header needs live updates.
    if (document.querySelector("[data-history]")) {
      url.search = "?tab=overview";
    }
    try {
      const response = await fetch(url, {
        cache: "no-store",
        signal: controller.signal,
      });
      if (refreshBlocked()) return;
      if (response.redirected) {
        window.location.assign(response.url);
        return;
      }
      if (!response.ok) throw new Error("Signal refresh failed");
      const html = new DOMParser().parseFromString(
        await response.text(),
        "text/html",
      );
      if (refreshBlocked()) return;
      if (!html.querySelector("[data-signal-detail]"))
        throw new Error("Signal details missing");
      for (const current of document.querySelectorAll<HTMLElement>(
        "[data-signal-live]",
      )) {
        const next = html.querySelector<HTMLElement>(
          `[data-signal-live="${current.dataset.signalLive}"]`,
        );
        if (next) replaceLiveSection(current, next);
      }
      syncEditorLinks();
      if (feedback) feedback.textContent = "Live · 10s";
    } catch {
      if (!stopped && feedback)
        feedback.textContent = "Refresh unavailable · retrying";
    } finally {
      pending = false;
      controller = undefined;
    }
  }

  const timer = window.setInterval(
    () => void refresh(),
    SIGNAL_DETAIL_REFRESH_INTERVAL_MS,
  );
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) void refresh();
  });
  window.addEventListener("pagehide", () => {
    stopped = true;
    window.clearInterval(timer);
    controller?.abort();
  });
  // A page restored from the back-forward cache needs a fresh timer and snapshot.
  window.addEventListener("pageshow", (event) => {
    if (event.persisted) window.location.reload();
  });
}

// Preserve expanded statistics, focus and horizontal table position during refresh.
function replaceLiveSection(current: HTMLElement, next: HTMLElement): void {
  if (current.querySelector(".availability-tip:not([hidden])")) return;
  const active = document.activeElement;
  const details = current.querySelector<HTMLDetailsElement>(
    "[data-execution-details]",
  );
  const summaryFocused = details?.querySelector("summary") === active;
  const focusedCopy =
    active instanceof HTMLElement && current.contains(active)
      ? active.closest<HTMLElement>("[data-copy]")
      : null;
  if (
    active &&
    current.contains(active) &&
    active !== current &&
    !summaryFocused &&
    !focusedCopy
  )
    return;
  if (current.querySelector('[data-copied="true"]')) return;
  const selection = window.getSelection();
  if (
    selection &&
    !selection.isCollapsed &&
    current.contains(selection.anchorNode)
  )
    return;
  if (current.innerHTML === next.innerHTML) return;

  const incomingDetails = next.querySelector<HTMLDetailsElement>(
    "[data-execution-details]",
  );
  if (details && incomingDetails) incomingDetails.open = details.open;
  const scrollLeft = current.querySelector(".table-scroll")?.scrollLeft ?? 0;
  const spacing = current.querySelector<HTMLSelectElement>(
    "[data-duration-chart] select",
  )?.value;
  current.replaceChildren(...next.childNodes);
  initDurationChart(current, spacing);
  const table = current.querySelector(".table-scroll");
  if (table) table.scrollLeft = scrollLeft;
  if (summaryFocused) {
    const summary = current.querySelector<HTMLElement>("summary");
    if (summary) {
      summary.focus({ preventScroll: true });
      return;
    }
  }
  if (focusedCopy) {
    const replacement = [
      ...current.querySelectorAll<HTMLElement>("[data-copy]"),
    ].find((button) => button.dataset.copy === focusedCopy.dataset.copy);
    if (replacement) {
      replacement.focus({ preventScroll: true });
      return;
    }
  }
  if (summaryFocused || focusedCopy) {
    current.tabIndex = -1;
    current.focus({ preventScroll: true });
  }
}

// Preview edits locally while the published SVGs and links stay unchanged until save.
function initBadgeDraft(): void {
  const draft = document.querySelector<HTMLElement>("[data-badge-draft]");
  const form = draft?.closest("form");
  const label = form?.querySelector<HTMLInputElement>('[name="label"]');
  const visibility = form?.querySelector<HTMLSelectElement>(
    '[name="visibility"]',
  );
  const row = label?.closest<HTMLElement>(".sharing-label");
  const save = form?.querySelector<HTMLButtonElement>(".primary-action");
  const rotate = form?.querySelector<HTMLButtonElement>('[value="rotate"]');
  if (!draft || !form || !label || !visibility || !row || !save) return;

  const update = () => {
    const privateSignal = visibility.value === "private";
    row.hidden = privateSignal;
    label.required = !privateSignal;
    label.disabled = privateSignal;
    save.disabled = privateSignal && !rotate;
    if (rotate) rotate.hidden = privateSignal;
    if (privateSignal) clearFieldError(label);

    const text = label.value.trim();
    const published = label.defaultValue !== "" && text === label.defaultValue;
    draft.hidden = privateSignal || published;
    if (draft.hidden) return;

    for (const badge of draft.querySelectorAll("svg")) {
      updateBadgeLabel(badge, text || "Public label");
    }
  };

  form.addEventListener("input", update);
  update();
}

// Resize only the editable label, preserving the server-rendered mark and value segment.
function updateBadgeLabel(badge: SVGSVGElement, text: string): void {
  const label = badge.querySelector<SVGTextElement>("[data-badge-label]");
  const shadow = badge.querySelector<SVGTextElement>("[data-badge-shadow]");
  if (!label || !shadow) return;

  const bounds = badge.viewBox.baseVal;
  const fixed = bounds.width - label.textLength.baseVal.value;
  label.removeAttribute("textLength");
  label.textContent = text;
  shadow.textContent = text;
  const length = Math.max(1, Math.ceil(label.getComputedTextLength()));
  label.setAttribute("textLength", String(length));
  shadow.setAttribute("textLength", String(length));
  bounds.width = fixed + length;
  badge.setAttribute("width", String(bounds.width));
  const value = badge.dataset.value ?? "";
  badge.setAttribute("aria-label", `${text}: ${value}`);
}

// Switch integration examples with mouse or keyboard without fetching new content.
function initPingIntegrations(): void {
  const dialog =
    document.querySelector<HTMLDialogElement>("#ping-integrations");
  if (!dialog) return;

  const tabs = [...dialog.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
  const panels = [...dialog.querySelectorAll<HTMLElement>('[role="tabpanel"]')];

  function selectTab(index: number): void {
    for (const [position, tab] of tabs.entries()) {
      const selected = position === index;
      tab.setAttribute("aria-selected", String(selected));
      tab.tabIndex = selected ? 0 : -1;
    }
    for (const [position, panel] of panels.entries()) {
      panel.hidden = position !== index;
    }
    tabs[index]?.focus();
  }

  for (const [index, tab] of tabs.entries()) {
    tab.addEventListener("click", () => selectTab(index));
    tab.addEventListener("keydown", (event) => {
      const destinations: Record<string, number> = {
        ArrowLeft: (index + tabs.length - 1) % tabs.length,
        ArrowRight: (index + 1) % tabs.length,
        Home: 0,
        End: tabs.length - 1,
      };
      const next = destinations[event.key];
      if (next === undefined) return;

      event.preventDefault();
      selectTab(next);
    });
  }
}
