import { readPreference, writePreference } from "../lib/preferences";

// Keep each list's filters in its own history entry, including multi-table pages.
export function listState(name: string) {
  const prefix = name === "signals" ? "" : name + "-";
  return {
    read(key: string) {
      return new URL(location.href).searchParams.get(prefix + key) ?? "";
    },
    save(values: Record<string, string>) {
      const url = new URL(location.href);
      for (const [key, value] of Object.entries(values)) {
        if (value) url.searchParams.set(prefix + key, value);
        else url.searchParams.delete(prefix + key);
      }
      if (url.href !== location.href)
        history.replaceState(history.state, "", url);
    },
  };
}

// Restore a filtered parent list from a detail breadcrumb in this tab only.
export function initListReturn() {
  const key = (path: string) => "echo:list:" + path;
  const parent = document.querySelector<HTMLAnchorElement>(
    ".signal-detail-heading .eyebrow a",
  );
  if (parent) {
    const query = readPreference("sessionStorage", key(parent.pathname));
    if (query) parent.search = query;
  }
  window.addEventListener("pagehide", () => {
    if (
      document.querySelector("#signal-status,[data-management-table=receivers]")
    ) {
      const filters = new URLSearchParams();
      for (const [name, value] of new URLSearchParams(location.search)) {
        if (
          [
            "q",
            "status",
            "label",
            "sort",
            "desc",
            "receivers-q",
            "receivers-sort",
            "receivers-desc",
            "page",
            "receivers-page",
          ].includes(name)
        )
          filters.set(name, value);
      }
      writePreference(
        "sessionStorage",
        key(location.pathname),
        filters.toString(),
      );
    }
  });
}
