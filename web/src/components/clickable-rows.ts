import { target } from "../lib/dom";

// Keep native controls and independently interactive row content out of navigation.
const INTERACTIVE_CONTENT = [
  "a",
  "button",
  "input",
  "select",
  "textarea",
  "label",
  "summary",
  "form",
  "[contenteditable]",
  "[tabindex]:not([data-schedule])",
  "[role='button']",
  "[role='link']",
  "[data-tooltip]",
  "[data-row-ignore]",
].join(", ");

// Enhance opt-in table rows without changing their native table semantics.
export function initClickableRows(): void {
  document.documentElement.classList.add("clickable-rows");

  // Delegate clicks so rows inserted by live refresh also work.
  document.addEventListener("click", (event) => {
    if (!isPlainClick(event)) return;

    const clicked = target(event);
    const row = clicked?.closest("tr[data-clickable-row]");
    if (!row || clicked?.closest(INTERACTIVE_CONTENT)) return;
    if (hasSelectedText(row)) return;

    const link = row.querySelector<HTMLAnchorElement>("a[data-row-link][href]");
    if (!link) return;

    // Activate the real link so existing navigation guards also see the click.
    link.click();
  });
}

// Leave modified clicks and already handled events to their native behavior.
function isPlainClick(event: MouseEvent): boolean {
  return (
    !event.defaultPrevented &&
    event.button === 0 &&
    !event.ctrlKey &&
    !event.metaKey &&
    !event.shiftKey &&
    !event.altKey
  );
}

// Suppress navigation when a user has selected text in the clicked row.
function hasSelectedText(row: Element): boolean {
  const selection = window.getSelection();
  if (!selection || selection.isCollapsed) return false;

  for (let index = 0; index < selection.rangeCount; index++) {
    if (selection.getRangeAt(index).intersectsNode(row)) return true;
  }
  return false;
}
