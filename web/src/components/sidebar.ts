import { required } from "../lib/dom";
import { readPreference, writePreference } from "../lib/preferences";

const SIDEBAR_KEY = "echo:sidebar-collapsed";

// Keep the desktop preference independent of the temporary mobile menu.
export function initSidebar(): void {
  const sidebar = document.querySelector<HTMLElement>(".sidebar");
  if (!sidebar) return;

  const toggle = required(sidebar, ".sidebar-toggle", HTMLButtonElement);
  const mobile = matchMedia("(max-width: 780px)");
  const compact = matchMedia("(max-width: 1120px)");
  const content = document.querySelectorAll<HTMLElement>(
    "body > main, body > footer, .skip-link",
  );
  let preference = readPreference("localStorage", SIDEBAR_KEY);

  for (const item of sidebar.querySelectorAll<HTMLElement>("nav a, summary")) {
    const label = item.getAttribute("aria-label") || item.textContent.trim();
    item.setAttribute("aria-label", label);
    item.title = label;
  }

  const setCollapsed = (collapsed: boolean) => {
    for (const menu of sidebar.querySelectorAll("details[open]")) {
      menu.removeAttribute("open");
    }
    sidebar.classList.toggle("collapsed", collapsed);
    toggle.setAttribute("aria-expanded", String(!collapsed));
    toggle.title = collapsed ? "Expand navigation" : "Collapse navigation";
    toggle.setAttribute("aria-label", toggle.title);
    for (const element of content) element.inert = mobile.matches && !collapsed;
  };

  const restore = () => {
    const collapsed =
      preference === null ? compact.matches : preference === "true";
    setCollapsed(mobile.matches || collapsed);
  };
  restore();
  toggle.hidden = false;
  mobile.addEventListener("change", restore);
  compact.addEventListener("change", restore);

  toggle.addEventListener("click", () => {
    const collapsed = !sidebar.classList.contains("collapsed");
    setCollapsed(collapsed);
    if (mobile.matches) return;
    preference = String(collapsed);
    writePreference("localStorage", SIDEBAR_KEY, preference);
  });

  const dismiss = () => {
    setCollapsed(true);
    toggle.focus();
  };
  sidebar.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && mobile.matches && !event.defaultPrevented)
      dismiss();
  });
  document.addEventListener("click", (event) => {
    if (
      mobile.matches &&
      !sidebar.classList.contains("collapsed") &&
      event.target instanceof Node &&
      !sidebar.contains(event.target)
    )
      dismiss();
  });
}
