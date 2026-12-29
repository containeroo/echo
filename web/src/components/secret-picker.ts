import { element } from "./secret-references";
import type { Entry } from "./secret-catalog";
// Reserve space between the control and its popover.
const POPOVER_GAP_PX = 8;

type Picker = {
  id: string;
  list: HTMLElement;
  empty: HTMLElement;
  insert(name: string): void;
};

export function pickerOptions(
  picker: Picker,
  entries: Entry[],
  query: string,
  keyIcon: () => Node,
) {
  const { id, list, empty } = picker;
  const term = query.toLowerCase();
  const matches = entries.filter((entry) => entry.name.includes(term));
  list.replaceChildren();
  const options = matches.map((entry, index) => {
    const option = element("div", "secret-input-option");
    option.id = `${id}-option-${index}`;
    option.setAttribute("role", "option");
    option.append(
      keyIcon(),
      element("span", "secret-option-name", entry.name),
      element("small", "muted", entry.source),
    );
    option.addEventListener("pointerdown", (event) => event.preventDefault());
    option.addEventListener("click", () => picker.insert(entry.name));
    list.append(option);
    return option;
  });
  empty.hidden = options.length > 0;
  empty.textContent = entries.length
    ? "No matching secrets."
    : "No secrets yet. Create one to reuse it here.";

  return { matches, options };
}

export function selectOption(
  options: HTMLElement[],
  list: HTMLElement,
  index: number,
  focused: HTMLElement,
) {
  for (const [i, option] of options.entries())
    option.setAttribute("aria-selected", String(i === index));
  const target = options[index];
  if (target) {
    focused.setAttribute("aria-activedescendant", target.id);
    // Keep keyboard selection in the list viewport without scrolling the dialog.
    const top = target.offsetTop - list.offsetTop;
    if (top < list.scrollTop) list.scrollTop = top;
    else if (top + target.offsetHeight > list.scrollTop + list.clientHeight)
      list.scrollTop = top + target.offsetHeight - list.clientHeight;
  } else focused.removeAttribute("aria-activedescendant");
}

// Keep the popover inside the modal viewport, flipping above the input when needed.
export function positionPanel(
  panel: HTMLElement,
  shell: HTMLElement,
  anchor: HTMLElement,
) {
  if (panel.hidden) return;
  panel.classList.remove("is-above");
  const modal = shell.closest("dialog")?.getBoundingClientRect();
  const control = anchor.getBoundingClientRect();
  const bottom = Math.min(
    window.innerHeight,
    modal?.bottom ?? window.innerHeight,
  );
  const top = Math.max(0, modal?.top ?? 0);
  if (
    bottom - control.bottom < panel.offsetHeight + POPOVER_GAP_PX &&
    control.top - top > bottom - control.bottom
  ) {
    panel.classList.add("is-above");
  }
}
