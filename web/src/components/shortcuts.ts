// Leave native editing, menus and modal dismissal to their own controls.
export function initListShortcuts() {
  document.addEventListener("keydown", (event) => {
    if (
      event.defaultPrevented ||
      event.isComposing ||
      event.metaKey ||
      event.ctrlKey ||
      event.altKey ||
      !["/", "Escape"].includes(event.key) ||
      document.querySelector(
        "dialog[open],:popover-open,details[open] > summary:focus",
      )
    )
      return;
    const active = document.activeElement;
    const searches = [
      ...document.querySelectorAll<HTMLInputElement>(
        "#signal-search,[data-table-search]",
      ),
    ].filter((input) => input.getClientRects().length);
    const search = searches.find((input) => input === active) ?? searches[0];
    if (!search) return;
    if (event.key === "/") {
      if (active?.closest("input,select,textarea,[contenteditable]")) return;
      event.preventDefault();
      search.focus();
      search.select();
      return;
    }
    if (active !== search && active !== document.body) return;
    if (search.id === "signal-search")
      document
        .querySelector<HTMLButtonElement>("[data-clear-filters]")
        ?.click();
    else {
      search.value = "";
      search.dispatchEvent(new Event("input", { bubbles: true }));
    }
    event.preventDefault();
  });
}
