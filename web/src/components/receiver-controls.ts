import { target } from "../lib/dom";
import { showToast } from "./toast";

// Provide one shared receiver control popover that survives live table refreshes.
export function initReceiverControls(
  table: HTMLTableElement,
  hideTooltip: () => void,
  onChange: () => void,
): () => boolean {
  const panel = document.createElement("div");
  panel.className = "receiver-control-popover";
  panel.setAttribute("popover", "auto");
  panel.setAttribute("role", "dialog");
  panel.setAttribute("aria-label", "Receiver notifications");

  const title = document.createElement("strong");
  const scope = document.createElement("small");
  scope.textContent = "Notifications for this signal only";
  const action = document.createElement("button");
  action.type = "button";
  action.className = "receiver-control-action";
  action.setAttribute("role", "switch");
  action.textContent = "Notifications enabled";
  const help = document.createElement("small");
  panel.append(title, scope, action, help);
  document.body.append(panel);

  let active: HTMLButtonElement | null = null;
  let pending = false;

  // Update the accessible state and explain the effect of the next action.
  function render(trigger: HTMLButtonElement): void {
    const enabled = trigger.dataset.receiverEnabled === "true";
    const name = trigger.dataset.receiverName ?? "Receiver";
    const label = `${name} · ${enabled ? "Enabled" : "Muted"}`;
    trigger.dataset.tooltip = label;
    trigger.setAttribute("aria-label", label);
    title.textContent = name;
    action.setAttribute("aria-checked", String(enabled));
    help.textContent = enabled
      ? "Muting cancels pending notifications for this signal."
      : "Unmuting resumes future notifications only.";
  }

  // Position the shared popover within the viewport instead of the table's overflow.
  function place(trigger: HTMLButtonElement): void {
    const rect = trigger.getBoundingClientRect();
    const margin = 8;
    panel.style.left = `${Math.max(margin, Math.min(rect.left, innerWidth - panel.offsetWidth - margin))}px`;
    const below = rect.bottom + margin;
    const top =
      below + panel.offsetHeight <= innerHeight - margin
        ? below
        : rect.top - panel.offsetHeight - margin;
    panel.style.top = `${Math.max(margin, top)}px`;
  }

  // Close on dismissal or when a viewport change invalidates the anchor position.
  function close(): void {
    if (panel.matches(":popover-open")) panel.hidePopover();
  }

  table.addEventListener("click", (event) => {
    const trigger = target(event)?.closest<HTMLButtonElement>(
      "button[data-receiver-url]",
    );
    if (!trigger || pending) return;
    if (active === trigger && panel.matches(":popover-open")) {
      close();
      return;
    }
    active?.setAttribute("aria-expanded", "false");
    active = trigger;
    trigger.setAttribute("aria-expanded", "true");
    hideTooltip();
    render(trigger);
    if (!panel.matches(":popover-open")) panel.showPopover();
    place(trigger);
    action.focus({ preventScroll: true });
  });

  panel.addEventListener("toggle", () => {
    if (panel.matches(":popover-open")) return;
    active?.setAttribute("aria-expanded", "false");
    active = null;
  });
  window.addEventListener("resize", close);
  window.addEventListener("scroll", close, true);

  action.addEventListener("click", async () => {
    const trigger = active;
    const url = trigger?.dataset.receiverUrl;
    if (!trigger || !url || pending) return;
    const enabled = trigger.dataset.receiverEnabled !== "true";
    pending = true;
    action.disabled = true;
    try {
      const response = await fetch(url, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enabled }),
        redirect: "error",
      });
      if (response.status !== 204) throw new Error("Receiver update failed");
      trigger.dataset.receiverEnabled = String(enabled);
      onChange();
      render(trigger);
      showToast(
        "success",
        enabled ? "Receiver enabled" : "Receiver muted",
        "Updated for this signal only.",
      );
    } catch {
      showToast(
        "error",
        "Unable to update receiver",
        "Refresh the dashboard and try again.",
      );
    } finally {
      pending = false;
      action.disabled = false;
      if (active === trigger) action.focus({ preventScroll: true });
    }
  });

  return () => pending || panel.matches(":popover-open");
}
