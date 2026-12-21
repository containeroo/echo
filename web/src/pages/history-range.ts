import { clearFieldError } from "../components/field-errors";
import { required } from "../lib/dom";

// Native datetime-local controls display UTC wall time without timezone conversion.
function wallTime(iso: string): string {
  return new Date(iso).toISOString().slice(0, 19);
}

// Preserve subsecond availability boundaries when the displayed second was left unchanged.
function boundary(input: HTMLInputElement, original: string): string {
  const iso = new Date(input.valueAsNumber).toISOString();
  return original && wallTime(original) === wallTime(iso) ? original : iso;
}

// Keep the picker next to its trigger, including in a narrow or scrolled viewport.
function position(picker: HTMLElement, trigger: HTMLElement): void {
  const rect = trigger.getBoundingClientRect();
  const left = Math.min(rect.left, innerWidth - picker.offsetWidth - 8);
  const below = rect.bottom + 6;
  const top =
    below + picker.offsetHeight <= innerHeight - 8
      ? below
      : rect.top - picker.offsetHeight - 6;
  picker.style.left = Math.max(8, left) + "px";
  picker.style.top = Math.max(8, top) + "px";
}

// Draft dates are separate from the active filters until Apply is pressed.
export function initHistoryRange(
  panel: HTMLElement,
  filters: HTMLFormElement,
  apply: () => void,
): (html: Document) => void {
  const trigger = required(filters, ".history-range", HTMLButtonElement);
  const picker = required(panel, "#history-picker", HTMLElement);
  const custom = required(picker, "form", HTMLFormElement);
  const from = required(custom, '[name="from"]', HTMLInputElement);
  const to = required(custom, '[name="to"]', HTMLInputElement);
  const start = required(filters, '[name="start"]', HTMLInputElement);
  const end = required(filters, '[name="end"]', HTMLInputElement);
  const period = required(filters, '[name="period"]', HTMLInputElement);
  const choices = picker.querySelectorAll<HTMLButtonElement>("[data-period]");

  function place(): void {
    if (picker.matches(":popover-open")) position(picker, trigger);
  }

  picker.addEventListener("toggle", () => {
    if (!picker.matches(":popover-open")) return;
    custom.reset();
    to.setCustomValidity("");
    const now = Date.now();
    from.value = wallTime(
      start.value || new Date(now - 86400000).toISOString(),
    );
    to.value = wallTime(end.value || new Date(now).toISOString());
    for (const choice of choices) {
      choice.setAttribute(
        "aria-pressed",
        String(start.disabled && choice.dataset.period === period.value),
      );
    }
    place();
  });
  window.addEventListener("resize", place);
  window.addEventListener("scroll", place, true);

  function select(key: string, first = "", last = ""): void {
    period.value = key;
    period.disabled = !key;
    start.value = first;
    end.value = last;
    start.disabled = end.disabled = !first;
    picker.hidePopover();
    trigger.focus();
    apply();
  }

  for (const choice of choices) {
    choice.addEventListener("click", () => select(choice.dataset.period ?? ""));
  }

  custom.addEventListener("input", () => {
    if (to.validity.customError) {
      to.setCustomValidity("");
      clearFieldError(to);
    }
  });
  custom.addEventListener("submit", (event) => {
    event.preventDefault();
    const first = boundary(from, start.value);
    const last = boundary(to, end.value);
    if (Date.parse(first) >= Date.parse(last)) {
      to.setCustomValidity("Choose an end time after the start time.");
      to.reportValidity();
      place();
      return;
    }
    select("", first, last);
  });

  // Keep the focused button in place and adopt the server's exact UTC bounds.
  return (html) => {
    const updated = required(html, ".history-range", HTMLButtonElement);
    trigger.replaceChildren(...updated.childNodes);
    trigger.title = updated.title;
    if (start.disabled) {
      start.value = required(
        html,
        '[data-history-filters] [name="start"]',
        HTMLInputElement,
      ).value;
      end.value = required(
        html,
        '[data-history-filters] [name="end"]',
        HTMLInputElement,
      ).value;
    }
  };
}
