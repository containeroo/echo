import { target } from "../lib/dom";

// Keep tooltips inside the viewport on hover or keyboard focus.
export function initTableTooltips(
  container: HTMLElement,
  describe: (cell: HTMLElement) => string,
): () => void {
  const tooltip = document.createElement("div");
  tooltip.id =
    "signal-table-tooltip-" +
    document.querySelectorAll("[id^=signal-table-tooltip-]").length;
  tooltip.setAttribute("role", "tooltip");
  tooltip.hidden = true;
  (container.closest("dialog") ?? document.body).append(tooltip);
  let active: HTMLElement | null = null;

  let timer: number | undefined;

  // Dismiss the current tooltip, including before a live table refresh.
  function hide(): void {
    if (active?.matches("[data-schedule], [data-pause-until]"))
      active.removeAttribute("aria-describedby");
    window.clearInterval(timer);
    tooltip.hidden = true;
    active = null;
  }

  // Position the tooltip inside the viewport, independently of the table's overflow.
  function show(trigger: HTMLElement): void {
    hide();
    active = trigger;
    const schedule = trigger.hasAttribute("data-schedule");
    tooltip.className = schedule ? "schedule-tooltip" : "receiver-tooltip";
    const timed = trigger.hasAttribute("data-pause-until");
    tooltip.textContent =
      schedule || timed ? describe(trigger) : (trigger.dataset.tooltip ?? "");
    if (timed) {
      timer = window.setInterval(() => {
        if (!trigger.isConnected) return hide();
        tooltip.textContent = describe(trigger);
      }, 1000);
    }
    tooltip.setAttribute("aria-hidden", String(!schedule && !timed));
    if (schedule || timed) trigger.setAttribute("aria-describedby", tooltip.id);
    tooltip.hidden = false;
    position();
  }

  // Reposition a visible tooltip when focus or scrolling moves its trigger.
  function position(): void {
    if (!active) return;
    if (!active.isConnected) return hide();
    const rect = active.getBoundingClientRect();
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

  container.addEventListener("pointerover", enter);
  container.addEventListener("pointerout", (event) => {
    if (active?.contains(target(event))) leave(event);
  });
  container.addEventListener("focusin", enter);
  container.addEventListener("focusout", (event) => {
    if (active?.contains(target(event))) leave(event);
  });
  tooltip.addEventListener("pointerleave", leave);
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape") hide();
  });
  window.addEventListener("resize", position);
  window.addEventListener("scroll", position, true);

  // Focus may already be inside the container when the deferred script runs.
  const focused = document.activeElement;
  if (
    focused instanceof HTMLElement &&
    container.contains(focused) &&
    focused.matches("[data-tooltip], [data-schedule]") &&
    focused.getAttribute("aria-expanded") !== "true"
  )
    show(focused);
  return hide;
}
