import { optional, target } from "../lib/dom";

// Wait briefly for typing to stop before requesting a new history page.
const HISTORY_SEARCH_DELAY_MS = 300;

// Initialize server-side history filters and incremental cursor pagination.
export function initHistory(): void {
  const panel = optional(document, "[data-history]", HTMLElement);
  if (!panel) return;
  const form = optional(panel, "[data-history-filters]", HTMLFormElement);
  const results = optional(panel, "[data-history-results]", HTMLElement);
  const feedback = optional(panel, "[data-history-feedback]", HTMLElement);
  const refresh = optional(panel, "[data-history-refresh]", HTMLAnchorElement);
  const submit = optional(panel, "[data-history-submit]", HTMLButtonElement);
  const search = optional(panel, 'input[name="q"]', HTMLInputElement);
  const clear = optional(
    panel,
    "[data-history-clear-search]",
    HTMLButtonElement,
  );
  if (
    !form ||
    !results ||
    !feedback ||
    !refresh ||
    !submit ||
    !search ||
    !clear
  )
    return;

  let timer: number | undefined;
  let pending: AbortController | undefined;
  let filtersDirty = false;

  // Cancel both queued and in-flight requests before changing the filter state.
  function cancelPending(): void {
    window.clearTimeout(timer);
    timer = undefined;
    pending?.abort();
    pending = undefined;
  }

  // Build a fresh URL from the form, intentionally dropping the older-events cursor.
  function filterURL(form: HTMLFormElement): URL {
    const url = new URL(form.action || window.location.href);
    url.search = "";
    url.hash = "";
    for (const [key, value] of new FormData(form)) {
      if (typeof value === "string" && value.trim())
        url.searchParams.set(key, value.trim());
    }
    return url;
  }

  // Append only unseen entries and adopt the next cursor without disturbing open details.
  function appendHistory(results: HTMLElement, next: Element): void {
    const body = results.querySelector("tbody");
    const incoming = next.querySelector("tbody");
    const more = results.querySelector<HTMLAnchorElement>(
      "[data-history-more]",
    );
    const count = results.querySelector<HTMLElement>("[data-history-count]");
    if (!body || !incoming || !more || !count)
      throw new Error("History pagination missing");

    const existing = new Set(
      [...body.querySelectorAll<HTMLElement>("[data-history-key]")].map(
        (row) => row.dataset.historyKey,
      ),
    );
    for (const row of incoming.querySelectorAll<HTMLElement>(
      "[data-history-key]",
    )) {
      if (existing.has(row.dataset.historyKey)) continue;
      body.append(row);
      existing.add(row.dataset.historyKey);
    }
    count.textContent = `${existing.size} entries loaded`;

    const nextMore = next.querySelector("[data-history-more]");
    const href = nextMore?.getAttribute("href");
    if (href) {
      more.setAttribute("href", href);
      return;
    }
    const focused = document.activeElement === more;
    more.remove();
    if (focused) {
      count.tabIndex = -1;
      count.focus({ preventScroll: true });
    }
  }

  // Fetch a filtered page or append a cursor page from the same authorized history route.
  async function loadHistory(
    results: HTMLElement,
    feedback: HTMLElement,
    refresh: HTMLAnchorElement,
    submit: HTMLButtonElement,
    url: URL,
    append: boolean,
  ): Promise<void> {
    cancelPending();
    const request = new AbortController();
    pending = request;
    results.setAttribute("aria-busy", "true");
    const more = results.querySelector<HTMLAnchorElement>(
      "[data-history-more]",
    );
    more?.setAttribute("aria-disabled", "true");
    const moreLabel = more?.querySelector("[data-history-more-label]");
    if (moreLabel) moreLabel.textContent = append ? "Loading…" : "Load more";
    feedback.textContent = append ? "" : "Loading…";

    try {
      const response = await fetch(url, {
        signal: request.signal,
        cache: "no-store",
      });
      if (request.signal.aborted) return;
      if (response.redirected) {
        window.location.assign(response.url);
        return;
      }
      if (!response.ok) throw new Error("History request failed");
      const html = new DOMParser().parseFromString(
        await response.text(),
        "text/html",
      );
      if (request.signal.aborted) return;
      const next = html.querySelector("[data-history-results]");
      const nextRefresh = html.querySelector("[data-history-refresh]");
      if (!next || !nextRefresh) throw new Error("History results missing");
      if (append) {
        appendHistory(results, next);
      } else {
        results.replaceChildren(...next.childNodes);
        filtersDirty = false;
        refresh.setAttribute(
          "href",
          nextRefresh.getAttribute("href") || url.href,
        );
        const clear =
          panel?.querySelector<HTMLAnchorElement>(".activity-window a");
        if (clear) {
          const unbounded = new URL(url);
          unbounded.searchParams.delete("start");
          unbounded.searchParams.delete("end");
          clear.href = unbounded.href;
        }
        window.history.replaceState(window.history.state, "", url);
        document.dispatchEvent(new Event("echo:history-filtered"));
      }
      feedback.textContent = "";
      submit.hidden = true;
    } catch {
      if (!request.signal.aborted) {
        feedback.textContent = append
          ? "Unable to load more activity. Try again."
          : "Unable to refresh activity. Try again.";
        if (!append) submit.hidden = false;
      }
    } finally {
      // An aborted older request must not clear a newer request’s loading state.
      if (pending === request) {
        results.removeAttribute("aria-busy");
        if (!filtersDirty) more?.removeAttribute("aria-disabled");
        if (moreLabel) moreLabel.textContent = "Load more";
        pending = undefined;
      }
    }
  }

  // Schedule a new filtered page and discard any previously loaded older pages.
  const schedule = (delay: number): void => {
    cancelPending();
    filtersDirty = true;
    timer = window.setTimeout(() => {
      void loadHistory(
        results,
        feedback,
        refresh,
        submit,
        filterURL(form),
        false,
      );
    }, delay);
  };

  submit.hidden = true;
  clear.hidden = !search.value;
  form.classList.add("history-enhanced");
  search.addEventListener("input", () => {
    clear.hidden = !search.value;
    schedule(HISTORY_SEARCH_DELAY_MS);
  });
  clear.addEventListener("click", () => {
    search.value = "";
    clear.hidden = true;
    search.focus();
    schedule(0);
  });
  form.addEventListener("change", (event) => {
    if (event.target instanceof HTMLSelectElement) schedule(0);
  });
  form.addEventListener("submit", (event) => {
    if (!submit.hidden) return;
    event.preventDefault();
    schedule(0);
  });
  results.addEventListener("click", (event) => {
    const more = target(event)?.closest<HTMLAnchorElement>(
      "[data-history-more]",
    );
    if (
      !more ||
      event.ctrlKey ||
      event.metaKey ||
      event.shiftKey ||
      event.altKey
    )
      return;
    event.preventDefault();
    // The visible Load more cursor may still belong to the previous filter.
    if (pending || timer !== undefined || filtersDirty) return;
    void loadHistory(
      results,
      feedback,
      refresh,
      submit,
      new URL(more.href),
      true,
    );
  });
}

// Initialize elapsed runtime counters in both dashboard rows and execution history.
export function initRunElapsed(): void {
  // Requery elements on each tick because the dashboard replaces its rows during refresh.
  function update(): void {
    for (const time of document.querySelectorAll<HTMLTimeElement>(
      "time[data-run-elapsed]",
    )) {
      const started = Date.parse(time.dateTime);
      if (!Number.isFinite(started)) continue;
      const seconds = Math.max(0, Math.floor((Date.now() - started) / 1000));
      time.textContent = formatElapsed(seconds);
    }
  }
  if (!document.querySelector("#signal-status, [data-signal-detail]")) return;
  update();
  window.setInterval(update, 1000);
}

// Format elapsed duration using hours, minutes and seconds without a relative-time suffix.
function formatElapsed(seconds: number): string {
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  const remainder = seconds % 60;
  if (hours) return `${hours}h${minutes ? ` ${minutes}m` : ""}`;
  if (minutes) return `${minutes}m${remainder ? ` ${remainder}s` : ""}`;
  return `${remainder}s`;
}
