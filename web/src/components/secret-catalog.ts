import { object } from "../lib/api";

export type Entry = { name: string; source: string; used: string };
export type SecretCatalog = ReturnType<typeof secretCatalog>;

export function secretCatalog(
  catalog: HTMLTemplateElement,
  changed: () => void,
) {
  let entries = Array.from(
    catalog.content.querySelectorAll<HTMLElement>("[data-secret-name]"),
    (item) => ({
      name: item.dataset.secretName ?? "",
      source: sourceLabel(item.dataset.secretSource ?? ""),
      used: item.dataset.secretUsed ?? "0",
    }),
  );
  let byName = new Map(entries.map((entry) => [entry.name, entry]));
  let catalogRequest: AbortController | undefined;
  function updateCatalog(next: Entry[]): void {
    entries = next;
    byName = new Map(entries.map((entry) => [entry.name, entry]));
    changed();
  }
  function add(name: string, source: string) {
    catalogRequest?.abort();
    catalogRequest = undefined;
    updateCatalog(
      [
        ...entries.filter((entry) => entry.name !== name),
        { name, source: sourceLabel(source), used: "0" },
      ].sort((a, b) => a.name.localeCompare(b.name)),
    );
  }
  // Read metadata from the same authorized scope as the receiver.
  async function refreshCatalog(): Promise<void> {
    if (
      !catalog?.dataset.manageUrl ||
      !document.querySelector("#receiver-editor[open]")
    )
      return;
    catalogRequest?.abort();
    const request = new AbortController();
    catalogRequest = request;
    try {
      const response = await fetch(catalog.dataset.manageUrl, {
        headers: { Accept: "application/json" },
        cache: "no-store",
        redirect: "error",
        signal: request.signal,
      });
      if (!response.ok) return;
      const result: unknown = await response.json();
      if (catalogRequest !== request || !Array.isArray(result)) return;
      const next: Entry[] = [];
      for (const value of result) {
        const item = object(value);
        if (
          typeof item?.name !== "string" ||
          typeof item.used_by !== "number" ||
          typeof item.source !== "string"
        )
          return;
        next.push({
          name: item.name,
          source: sourceLabel(item.source),
          used: String(item.used_by),
        });
      }
      updateCatalog(next);
    } catch {
      // Keep the current catalog on temporary failures; the next focus retries.
    }
  }

  return {
    get entries() {
      return entries;
    },
    find: (name: string) => byName.get(name),
    add,
    refresh: refreshCatalog,
  };
}
function sourceLabel(source: string): string {
  return (
    (
      {
        encrypted: "Encrypted value",
        env: "Environment variable",
        file: "Mounted file",
      } as Record<string, string>
    )[source] ?? "Unknown source"
  );
}
