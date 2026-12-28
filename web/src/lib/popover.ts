// Keep the picker next to its trigger, including in a narrow or scrolled viewport.
export function positionPopover(
  picker: HTMLElement,
  trigger: HTMLElement,
): void {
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
