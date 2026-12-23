// Preview the selected theme without persisting the preference.
export function initThemePreview(): void {
  const select = document.querySelector<HTMLSelectElement>(
    'select[name="theme"]',
  );
  const stylesheet =
    document.querySelector<HTMLLinkElement>("#theme-stylesheet");
  const form = select?.form;
  const button = form?.querySelector<HTMLButtonElement>(
    'button[type="submit"]',
  );
  if (!select || !stylesheet || !form || !button) return;

  const savedTheme = select.value;
  const url = new URL(stylesheet.href);

  // Keep the stylesheet and save button in sync with the current selection.
  const preview = () => {
    url.searchParams.set("name", select.value);
    if (stylesheet.href !== url.href) stylesheet.href = url.href;
    button.disabled = select.value === savedTheme;
  };

  select.addEventListener("change", preview);
  form.addEventListener("editor-discard", preview);
  window.addEventListener("pageshow", (event) => {
    if (event.persisted) {
      location.reload();
    }
  });
  preview();
}
