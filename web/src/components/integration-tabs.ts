// Switch integration examples with mouse or keyboard without fetching new content.
export function initIntegrationTabs(): void {
  for (const dialog of document.querySelectorAll<HTMLDialogElement>(
    ".ping-integrations-dialog",
  )) {
    initDialogTabs(dialog);
  }
}

// Bind tab selection within one integration dialog.
function initDialogTabs(dialog: HTMLDialogElement): void {
  const tabs = [...dialog.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
  const panels = [...dialog.querySelectorAll<HTMLElement>('[role="tabpanel"]')];

  function selectTab(index: number): void {
    for (const [position, tab] of tabs.entries()) {
      const selected = position === index;
      tab.setAttribute("aria-selected", String(selected));
      tab.tabIndex = selected ? 0 : -1;
    }
    for (const [position, panel] of panels.entries()) {
      panel.hidden = position !== index;
    }
    tabs[index]?.focus();
  }

  for (const [index, tab] of tabs.entries()) {
    tab.addEventListener("click", () => selectTab(index));
    tab.addEventListener("keydown", (event) => {
      const destinations: Record<string, number> = {
        ArrowLeft: (index + tabs.length - 1) % tabs.length,
        ArrowRight: (index + 1) % tabs.length,
        Home: 0,
        End: tabs.length - 1,
      };
      const next = destinations[event.key];
      if (next === undefined) return;

      event.preventDefault();
      selectTab(next);
    });
  }
}
