import { target } from "../lib/dom";

// Set how long copied feedback remains visible.
const COPY_FEEDBACK_DURATION_MS = 1800;

// Initialize shared menu, clipboard and dialog controls.
export function initUI(): void {
  // Close menus when focus leaves them, another menu opens, or Escape is pressed.
  const menus = [
    ...document.querySelectorAll<HTMLDetailsElement>("[data-menu]"),
  ];
  for (const menu of menus) {
    menu.addEventListener("toggle", () => {
      if (menu.open)
        for (const other of menus) if (other !== menu) other.open = false;
    });
    menu.addEventListener("focusout", (event) => {
      if (
        event.relatedTarget instanceof Node &&
        !menu.contains(event.relatedTarget)
      )
        menu.open = false;
    });
    menu.addEventListener("keydown", (event) => {
      if (event.key === "Escape" && menu.open) {
        menu.open = false;
        menu.querySelector("summary")?.focus();
      }
    });
  }
  document.addEventListener("click", (event) => {
    for (const menu of menus)
      if (event.target instanceof Node && !menu.contains(event.target))
        menu.open = false;
  });

  // Copy a value or show a selectable value when clipboard access is unavailable.
  document.addEventListener("click", async (event) => {
    const button = target(event)?.closest("[data-copy]");
    if (!(button instanceof HTMLElement) || button.dataset.copy === undefined)
      return;
    const label =
      button.querySelector(".copy-feedback") ||
      button.querySelector("span") ||
      button;
    try {
      await navigator.clipboard.writeText(button.dataset.copy);
      label.textContent = "Copied";
      button.dataset.copied = "true";
      setTimeout(() => {
        label.textContent = button.dataset.copyLabel || "Copy";
        delete button.dataset.copied;
      }, COPY_FEEDBACK_DURATION_MS);
    } catch {
      const dialog = document.createElement("dialog");
      dialog.className = "copy-dialog";
      const title = button.dataset.copyTitle || "Copy ping URL";
      dialog.setAttribute("aria-label", title);
      const heading = document.createElement("h2");
      heading.textContent = title;
      const input = document.createElement("input");
      input.readOnly = true;
      input.value = button.dataset.copy;
      input.setAttribute("aria-label", title);
      const close = document.createElement("button");
      close.className = "secondary-action";
      close.textContent = "Close";
      close.addEventListener("click", () => dialog.close());
      dialog.addEventListener("close", () => {
        dialog.remove();
        button.focus();
      });
      dialog.append(heading, input, close);
      document.body.append(dialog);
      dialog.showModal();
      input.select();
    }
  });

  // Open explicit confirmation and creation dialogs without submitting their forms.
  document.addEventListener("click", (event) => {
    const opener = target(event)?.closest("[data-open-dialog]");
    if (opener instanceof HTMLElement && opener.dataset.openDialog) {
      const dialog = document.getElementById(opener.dataset.openDialog);
      if (dialog instanceof HTMLDialogElement && !dialog.open)
        dialog.showModal();
    }
    const closer = target(event)?.closest("[data-close-dialog]");
    if (closer) closer.closest("dialog")?.close();
  });
}
