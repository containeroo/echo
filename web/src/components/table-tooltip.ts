import { target } from "../lib/dom";

// Keep dashboard tooltips visible above scrolling tables on hover or keyboard focus.
export function initTableTooltips(
  table: HTMLTableElement,
  describeSchedule: (cell: HTMLElement) => string,
): () => void {
  const tooltip = document.createElement("div");
  tooltip.id = "signal-table-tooltip";
  tooltip.setAttribute("role", "tooltip");
  tooltip.hidden = true;
  document.body.append(tooltip);
  let active: HTMLElement | null = null;

  // Dismiss the current tooltip, including before a live table refresh.
  function hide(): void {
    if (active?.hasAttribute("data-schedule"))
      active.removeAttribute("aria-describedby");
    tooltip.hidden = true;
    active = null;
  }

  // Position the tooltip inside the viewport, independently of the table's overflow.
  function show(trigger: HTMLElement): void {
    hide();
    active = trigger;
    const schedule = trigger.hasAttribute("data-schedule");
    tooltip.className = schedule ? "schedule-tooltip" : "receiver-tooltip";
    tooltip.textContent = schedule
      ? describeSchedule(trigger)
      : (trigger.dataset.tooltip ?? "");
    // Receiver controls already have an accessible name.
    tooltip.setAttribute("aria-hidden", String(!schedule));
    if (schedule) trigger.setAttribute("aria-describedby", tooltip.id);
    tooltip.hidden = false;
    const rect = trigger.getBoundingClientRect();
    const width = tooltip.offsetWidth;
    const height = tooltip.offsetHeight;
    const margin = 8;
    const left = rect.left + (rect.width - width) / 2;
    tooltip.style.left = `${Math.max(margin, Math.min(left, innerWidth - width - margin))}px`;
    const top = rect.top - height;
    const below = Math.min(rect.bottom, innerHeight - height - margin);
    tooltip.style.top = `${top >= margin ? top : Math.max(margin, below)}px`;
  }

  // Delegation keeps tooltips working when the dashboard replaces its rows.
  function enter(event: Event): void {
    const trigger = target(event)?.closest<HTMLElement>(
      "[data-tooltip], [data-schedule]",
    );
    if (
      trigger &&
      trigger !== active &&
      trigger.getAttribute("aria-expanded") !== "true"
    )
      show(trigger);
  }

  // Keep the tooltip open while the pointer moves between the icon and its name.
  function leave(event: PointerEvent | FocusEvent): void {
    if (!active) return;
    const next = event.relatedTarget;
    if (
      next instanceof Node &&
      (active.contains(next) || tooltip.contains(next))
    )
      return;
    if (event.type === "pointerout" && document.activeElement === active)
      return;
    hide();
  }

  table.addEventListener("pointerover", enter);
  table.addEventListener("pointerout", (event) => {
    if (active?.contains(target(event))) leave(event);
  });
  table.addEventListener("focusin", enter);
  table.addEventListener("focusout", (event) => {
    if (active?.contains(target(event))) leave(event);
  });
  tooltip.addEventListener("pointerleave", leave);
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape") hide();
  });
  window.addEventListener("resize", hide);
  window.addEventListener("scroll", hide, true);
  return hide;
}
