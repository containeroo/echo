import { positionPopover } from "../lib/popover";

export function initLabelPopovers(root: HTMLElement): void {
  // Delegate popover placement so newly refreshed rows work immediately.
  function placeLabels(): void {
    const panel = root.querySelector<HTMLElement>(
      ".label-popover:popover-open",
    );
    const trigger = panel?.previousElementSibling;
    if (panel && trigger instanceof HTMLButtonElement)
      positionPopover(panel, trigger);
  }

  root.addEventListener("toggle", placeLabels, true);
  window.addEventListener("resize", placeLabels);
  window.addEventListener("scroll", placeLabels, true);
}
