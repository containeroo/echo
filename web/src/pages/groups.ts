// Suggest a slug without overriding an explicit choice or the server's collision handling.
export function initGroups(): void {
  const slug = document.querySelector<HTMLInputElement>("[data-group-slug]");
  const name = slug?.form?.querySelector<HTMLInputElement>("input[name=name]");
  if (!slug || !name) return;
  const update = (): void => {
    const suggested = name.value.replace(/[^a-zA-Z0-9]+/g, "-").toLowerCase().replace(/^-+|-+$/g, "").slice(0, 32).replace(/-+$/g, "");
    slug.placeholder = suggested || "Generated from name";
  };
  name.addEventListener("input", update);
  update();
}
