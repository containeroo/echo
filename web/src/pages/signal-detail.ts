import { initDurationChart } from "./duration-chart";

// Match the dashboard refresh interval without reloading the selected page.
const SIGNAL_DETAIL_REFRESH_INTERVAL_MS = 10_000;

// Update live signal details without replacing configuration controls or activity filters.
export function initSignalDetail(): void {
  if (!document.querySelector("[data-signal-detail]")) return;
  initDurationChart(document);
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
        "#signal-editor[open], #reset-runtime-baseline[open]",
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
  const openMessages = new Set(
    [
      ...current.querySelectorAll<HTMLDetailsElement>(
        "[data-failure-message-id][open]",
      ),
    ].map((message) => message.dataset.failureMessageId),
  );
  for (const message of next.querySelectorAll<HTMLDetailsElement>(
    "[data-failure-message-id]",
  )) {
    message.open = openMessages.has(message.dataset.failureMessageId);
  }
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
