import { required, target } from "../lib/dom";

// Manage dynamic key/value rows while retaining their native form controls.
export function pairEditor(
  root: HTMLElement,
  options: {
    rows: string;
    template: string;
    add: string;
    remove: string;
    key: string;
    value: string;
    limit?: number;
    changed?: () => void;
  },
): {
  append: (key?: string, value?: string) => HTMLElement | undefined;
  clear: () => void;
} {
  const rows = required(root, options.rows, HTMLElement);
  const blank = required(root, options.template, HTMLTemplateElement).content
    .firstElementChild;
  const button = required(root, options.add, HTMLButtonElement);

  // Keep the row limit and any metadata synchronized after edits.
  function update(): void {
    button.disabled =
      options.limit !== undefined && rows.children.length >= options.limit;
    options.changed?.();
  }

  // Clone the native form row and initialize its values without injecting HTML.
  function append(key = "", value = ""): HTMLElement | undefined {
    if (options.limit !== undefined && rows.children.length >= options.limit)
      return undefined;
    const row = blank?.cloneNode(true);
    if (!(row instanceof HTMLElement)) return undefined;
    required(row, options.key, HTMLInputElement).value = key;
    required(row, options.value, HTMLInputElement).value = value;
    rows.append(row);
    if (row.querySelector("[data-secret-input]"))
      row.dispatchEvent(new Event("secret-input-added", { bubbles: true }));
    update();
    return row;
  }

  button.addEventListener("click", () =>
    append()?.querySelector("input")?.focus(),
  );
  rows.addEventListener("click", (event) => {
    const remove = target(event)?.closest(options.remove);
    if (!remove) return;
    const row = remove.closest(".pair-row");
    if (!row) return;
    const next = row.nextElementSibling ?? row.previousElementSibling;
    row.remove();
    update();
    const focus = next?.querySelector<HTMLInputElement>(options.key);
    if (focus) focus.focus();
    else button.focus();
  });
  rows.addEventListener("input", update);
  update();
  return {
    append,
    clear: () => {
      rows.replaceChildren();
      update();
    },
  };
}
