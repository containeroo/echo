// Success notifications dismiss automatically; errors remain until dismissed.
const SUCCESS_DURATION_MS = 6000;

// Identify the visual treatment and announcement priority of a notification.
type ToastKind = "success" | "error";

// Show a dismissible, theme-aware notification without changing the page layout.
export function showToast(
  kind: ToastKind,
  title: string,
  message: string,
  host: HTMLElement = document.body,
): void {
  let region = host.querySelector<HTMLElement>(":scope > [data-toast-region]");
  if (!region) {
    region = document.createElement("section");
    region.className = "toast-region";
    region.dataset.toastRegion = "";
    region.setAttribute("aria-label", "Notifications");
    host.append(region);
  }

  const toast = document.createElement("div");
  toast.className = "toast";
  toast.dataset.toastKind = kind;
  const icon = document.createElement("span");
  icon.className = "toast-icon";
  icon.setAttribute("aria-hidden", "true");
  icon.textContent = kind === "success" ? "✓" : "!";

  const content = document.createElement("div");
  content.className = "toast-content";
  content.setAttribute("role", kind === "success" ? "status" : "alert");
  content.setAttribute("aria-atomic", "true");
  const heading = document.createElement("strong");
  const detail = document.createElement("p");
  const close = document.createElement("button");
  close.type = "button";
  close.className = "toast-close";
  close.setAttribute("aria-label", "Dismiss notification");
  close.textContent = "×";

  let timer: ReturnType<typeof setTimeout> | undefined;
  // Stop the timeout while the user reads or interacts with the toast.
  function pause(): void {
    clearTimeout(timer);
  }
  // Dismiss the toast and remove its pending timer.
  function dismiss(): void {
    pause();
    toast.remove();
  }
  // Restart the timeout only when the successful toast is not being interacted with.
  function resume(): void {
    pause();
    if (
      kind === "success" &&
      !toast.matches(":hover") &&
      !toast.contains(document.activeElement)
    ) {
      timer = setTimeout(dismiss, SUCCESS_DURATION_MS);
    }
  }
  close.addEventListener("click", dismiss);
  toast.addEventListener("pointerenter", pause);
  toast.addEventListener("pointerleave", resume);
  toast.addEventListener("focusin", pause);
  toast.addEventListener("focusout", () => queueMicrotask(resume));
  content.append(heading, detail);
  toast.append(icon, content, close);
  region.append(toast);
  // Populate the live region after insertion; textContent never interprets remote HTML.
  heading.textContent = title;
  detail.textContent = message;
  resume();
}
