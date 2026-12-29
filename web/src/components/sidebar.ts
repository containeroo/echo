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

  const groupSearch = sidebar.querySelector<HTMLInputElement>(
    "[data-group-search]",
  );
  if (groupSearch) {
    const groups = sidebar.querySelectorAll<HTMLAnchorElement>(".group-menu a");
    const empty = required(sidebar, "[data-group-empty]", HTMLElement);
    const filter = () => {
      const query = groupSearch.value.trim().toLowerCase();
      for (const group of groups)
        group.hidden = !group.textContent.toLowerCase().includes(query);
      empty.hidden = [...groups].some((group) => !group.hidden);
    };
    groupSearch.hidden = false;
    groupSearch.addEventListener("input", filter);
    groupSearch.closest("details")?.addEventListener("toggle", (event) => {
      if (event.target instanceof HTMLDetailsElement && event.target.open) {
        groupSearch.value = "";
        filter();
        groupSearch.focus();
      }
    });
    groupSearch.addEventListener("keydown", (event) => {
      if (event.key === "Enter")
        [...groups].find((group) => !group.hidden)?.click();
    });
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
  window.addEventListener("storage", (event) => {
    if (event.key !== SIDEBAR_KEY) return;
    preference = event.newValue;
    if (!mobile.matches) restore();
  });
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
