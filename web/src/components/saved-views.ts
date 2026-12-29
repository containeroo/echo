import { required } from "../lib/dom";
import { readPreference, writePreference } from "../lib/preferences";
import { dashboardLink } from "./table-view";

type View = { name: string; query: string };
const limit = 50;

// Store named filters per signed-in user and dashboard, never arbitrary links.
export function initSavedViews() {
  const root = document.querySelector<HTMLElement>("[data-saved-views]");
  if (!root) return;
  const key = JSON.stringify([
    "echo:views",
    location.pathname,
    root.dataset.savedViews,
  ]);
  const name = required(root, "input", HTMLInputElement);
  const list = required(root, "ul", HTMLUListElement);
  const icon = required(root, "template", HTMLTemplateElement);
  const feedback = required(root, "[role=status]", HTMLElement);
  let views: View[] = [];
  try {
    const stored: unknown = JSON.parse(
      readPreference("localStorage", key) ?? "[]",
    );
    if (Array.isArray(stored))
      views = stored
        .filter(
          (v) => typeof v?.name === "string" && typeof v.query === "string",
        )
        .slice(0, limit);
  } catch {
    /* Ignore a damaged preference. */
  }
  function render() {
    list.replaceChildren();
    for (const view of views) {
      const row = document.createElement("li");
      const link = document.createElement("a");
      link.textContent = view.name;
      const url = new URL(location.href);
      url.search = view.query;
      link.href = dashboardLink(url).href;
      const remove = document.createElement("button");
      remove.type = "button";
      remove.className = "row-link danger-link";
      remove.setAttribute("aria-label", "Remove view " + view.name);
      remove.append(icon.content.cloneNode(true));
      remove.addEventListener("click", () => {
        if (
          save(
            views.filter((v) => v !== view),
            "View removed.",
          )
        )
          name.focus();
      });
      row.append(link, remove);
      list.append(row);
    }
    list.hidden = !views.length;
  }
  function save(next: View[], message: string) {
    const value = JSON.stringify(next);
    writePreference("localStorage", key, value);
    if (readPreference("localStorage", key) !== value) {
      feedback.textContent = "Browser storage unavailable.";
      return false;
    }
    views = next;
    render();
    feedback.textContent = message;
    return true;
  }
  root.addEventListener("submit", (event) => {
    event.preventDefault();
    const title = name.value.trim();
    if (!title || views.some((v) => v.name === title)) {
      feedback.textContent = "Enter a unique view name.";
      name.focus();
      return;
    }
    if (views.length >= limit) {
      feedback.textContent = "Remove a view before adding another.";
      return;
    }
    if (
      save(
        [
          ...views,
          { name: title, query: dashboardLink(new URL(location.href)).search },
        ],
        "View saved in this browser.",
      )
    )
      name.value = "";
  });
  render();
}
