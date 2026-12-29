import { listState } from "./list-state";
import { readPreference, writePreference } from "../lib/preferences";
import { target } from "../lib/dom";

const focusKey = "echo:table-focus";

// Restore the search position or paging control across a server navigation.
export function navigateList(control?: HTMLElement) {
  if (control) {
    const root = control.closest<HTMLElement>(
      "[data-management-table],[data-pagination]",
    );
    const name = root?.dataset.managementTable ?? root?.dataset.pagination;
    const action = Object.keys(control.dataset).find(
      (k) => k.startsWith("pagination") || k === "tableSearch",
    );
    if (name && action)
      writePreference(
        "sessionStorage",
        focusKey,
        JSON.stringify([
          location.href,
          name,
          action,
          control instanceof HTMLInputElement ? control.selectionStart : null,
        ]),
      );
  }
  location.reload();
}

// Delegate controls so refreshed execution tables retain their pagination.
export function initPagination() {
  const previous = readPreference("sessionStorage", focusKey);
  if (previous) {
    writePreference("sessionStorage", focusKey, "");
    try {
      const [url, name, action, caret] = JSON.parse(previous);
      if (url === location.href) {
        for (const control of document.querySelectorAll<HTMLElement>(
          "[data-table-search],[data-pagination-prev],[data-pagination-next],[data-pagination-size],[data-pagination-jump]",
        )) {
          const root = control.closest<HTMLElement>(
            "[data-management-table],[data-pagination]",
          );
          if (
            (root?.dataset.managementTable ?? root?.dataset.pagination) !==
              name ||
            !Object.hasOwn(control.dataset, action)
          )
            continue;
          control.closest("details")?.setAttribute("open", "");
          if (control.matches(":disabled"))
            root?.querySelector<HTMLElement>("[data-pagination-size]")?.focus();
          else control.focus();
          if (
            control instanceof HTMLInputElement &&
            control.type === "search" &&
            typeof caret === "number"
          )
            control.setSelectionRange(caret, caret);
        }
      }
    } catch {
      /* Discard invalid tab state. */
    }
  }
  function change(control: HTMLElement, offset: number, targetPage?: number) {
    const footer = control.closest<HTMLElement>("[data-pagination]");
    const name = footer?.dataset.pagination;
    if (!name) return;
    const page = targetPage ?? Number(footer.dataset.page) + offset;
    listState(name).save({ page: page > 1 ? String(page) : "" });
    if (name === "signals")
      footer.dispatchEvent(new Event("echo:request-page", { bubbles: true }));
    else navigateList(control);
  }
  document.addEventListener("click", (event) => {
    const control = target(event)?.closest<HTMLButtonElement>(
      "[data-pagination-prev],[data-pagination-next]",
    );
    if (control)
      change(control, control.hasAttribute("data-pagination-prev") ? -1 : 1);
  });
  document.addEventListener("keydown", (event) => {
    const input = event.target;
    if (
      event.key === "Enter" &&
      input instanceof HTMLInputElement &&
      input.hasAttribute("data-pagination-jump")
    ) {
      event.preventDefault();
      input.blur();
    }
  });
  document.addEventListener("change", (event) => {
    const select = event.target;
    if (
      select instanceof HTMLInputElement &&
      select.hasAttribute("data-pagination-jump")
    ) {
      if (!select.value || !select.checkValidity()) {
        select.value = select.defaultValue;
        return;
      }
      if (select.value !== select.defaultValue)
        change(select, 0, select.valueAsNumber);
      return;
    }
    if (
      !(select instanceof HTMLSelectElement) ||
      !select.hasAttribute("data-pagination-size")
    )
      return;
    document.cookie =
      "echo-page-size=" +
      encodeURIComponent(select.value) +
      "; Path=/; Max-Age=31536000; SameSite=Lax";
    for (const footer of document.querySelectorAll<HTMLElement>(
      "[data-pagination]",
    ))
      listState(footer.dataset.pagination!).save({ page: "" });
    change(select, 0, 1);
  });
}
