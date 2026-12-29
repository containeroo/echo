import { required } from "../lib/dom";

type Result = { name: string; kind: string; url: string };
const resultLimit = 50;

// Use links rendered for the signed-in user, including installations under a URL prefix.
export function initQuickSearch() {
  const dialog = document.querySelector<HTMLDialogElement>("#quick-search");
  if (!dialog) return;
  const opener = required(document, ".quick-open", HTMLButtonElement);
  const input = required(dialog, "input", HTMLInputElement);
  const list = required(dialog, "[data-results-list]", HTMLElement);
  const status = required(dialog, "[role=status]", HTMLElement);
  const pages: Result[] = [];
  const sources = new Map<string, string>();
  for (const link of document.querySelectorAll<HTMLAnchorElement>(
    ".sidebar nav a,.sidebar .account-menu a,.sidebar .group-menu a",
  )) {
    const name = link.textContent.trim();
    pages.push({
      name,
      kind: link.closest(".group-menu") ? "Group" : "Page",
      url: link.href,
    });
    if (
      link.closest("nav") &&
      ["Signals", "Receivers", "Global receivers"].includes(name)
    )
      sources.set(link.href, name);
  }
  let results: Result[] = [];
  let controller: AbortController | undefined;
  let loading = false;
  let failed = false;
  const render = () => {
    const query = input.value.trim().toLowerCase();
    const matches = results.filter((r) =>
      (r.name + " " + r.kind).toLowerCase().includes(query),
    );
    list.replaceChildren();
    for (const result of matches.slice(0, resultLimit)) {
      const link = document.createElement("a");
      link.href = result.url;
      link.textContent = result.name;
      const kind = document.createElement("small");
      kind.textContent = result.kind;
      link.append(kind);
      list.append(link);
    }
    status.textContent = loading
      ? "Loading resources…"
      : failed
        ? "Some resources could not be loaded."
        : !matches.length
          ? "No results."
          : matches.length > resultLimit
            ? "Showing the first 50 results. Narrow your search."
            : "";
  };
  let timer: number | undefined;
  const open = () => {
    if (document.querySelector("dialog[open]")) return;
    input.value = "";
    dialog.showModal();
    input.focus();
    void load();
  };
  async function load() {
    controller?.abort();
    results = [...pages];
    loading = true;
    failed = false;

    render();
    controller = new AbortController();
    const signal = controller.signal;
    await Promise.all(
      [...sources].map(async ([url, kind]) => {
        try {
          const source = new URL(url);
          const query = input.value.trim();
          if (query)
            source.searchParams.set(
              kind === "Signals" ? "q" : "receivers-q",
              query,
            );
          const response = await fetch(source, {
            signal,
            redirect: "error",
            cache: "no-store",
          });
          if (!response.ok) throw new Error();
          const doc = new DOMParser().parseFromString(
            await response.text(),
            "text/html",
          );
          if (signal.aborted) return;
          for (const link of doc.querySelectorAll<HTMLAnchorElement>(
            "#signal-status a[data-row-link],[data-management-table=receivers] a[data-row-link]",
          )) {
            const path = link.getAttribute("href");
            if (!path) continue;
            const destination = new URL(path, url);
            if (destination.origin !== location.origin) continue;
            const group = link
              .closest("tr")
              ?.querySelector(".table-group")
              ?.textContent.trim();
            results.push({
              name: link.textContent.trim(),
              kind: group ? kind + " · " + group : kind,
              url: destination.href,
            });
          }
        } catch {
          if (!signal.aborted) failed = true;
        }
      }),
    );
    if (!signal.aborted) {
      loading = false;
      render();
    }
  }
  opener.hidden = false;
  opener.addEventListener("click", open);
  dialog.addEventListener("close", () => {
    window.clearTimeout(timer);
    controller?.abort();
    list.replaceChildren();
  });
  input.addEventListener("input", () => {
    controller?.abort();
    window.clearTimeout(timer);
    render();
    timer = window.setTimeout(load, 180);
  });
  dialog.addEventListener("keydown", (event) => {
    const links = [...list.querySelectorAll("a")];
    if (event.key === "Enter" && event.target === input) {
      event.preventDefault();
      links[0]?.click();
      return;
    }
    if (!["ArrowDown", "ArrowUp"].includes(event.key)) return;
    event.preventDefault();
    const index = links.findIndex((link) => link === event.target);
    const next = index + (event.key === "ArrowDown" ? 1 : -1);
    (links[next] ?? input).focus();
  });
  document.addEventListener("keydown", (event) => {
    if (
      (event.ctrlKey || event.metaKey) &&
      !event.altKey &&
      event.key.toLowerCase() === "k"
    ) {
      event.preventDefault();
      void open();
    }
  });
}
