import type { SecretCatalog } from "./secret-catalog";
// Limit the number of visible masking dots.
const MAX_MASKED_CHARACTERS = 12;
type Reference = { start: number; end: number; text: string; name: string };
export function element<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className: string,
  text?: string,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

// Only the raw reference contributes to the submitted value, never chip labels or controls.
export function raw(node: Node): string {
  if (node instanceof Text) return node.data;
  if (node instanceof HTMLElement && node.dataset.reference !== undefined)
    return node.dataset.reference;
  return Array.from(node.childNodes, raw).join("");
}

export function references(value: string): Reference[] {
  return Array.from(value.matchAll(/\$\{([^{}]*)\}/g), (match) => ({
    start: match.index,
    end: match.index + match[0].length,
    text: match[0],
    name: match[1] ?? "",
  }));
}

export function secretRenderer(
  icon: HTMLTemplateElement,
  catalog: SecretCatalog,
) {
  function keyIcon() {
    return icon.content.cloneNode(true);
  }

  function chip(ref: Reference) {
    const entry = catalog.find(ref.name);
    const node = element(
      "span",
      `secret-chip${entry ? "" : " secret-chip-unknown"}`,
    );
    node.dataset.reference = ref.text;
    node.contentEditable = "false";
    node.title = entry
      ? `${entry.name} · ${entry.source} · ${entry.used} receivers`
      : `Unknown secret: ${ref.name}`;
    node.append(
      keyIcon(),
      element("span", "secret-chip-name", ref.name || "Invalid reference"),
    );
    return node;
  }

  // Render text and atomic chips; literal password text is never rendered in the preview.
  function render(node: HTMLElement, value: string, masked = false) {
    const fragment = document.createDocumentFragment();
    let offset = 0;
    const literal = (text: string) =>
      document.createTextNode(
        masked && text
          ? "•".repeat(Math.min(text.length, MAX_MASKED_CHARACTERS))
          : text,
      );
    for (const ref of references(value)) {
      fragment.append(literal(value.slice(offset, ref.start)), chip(ref));
      offset = ref.end;
    }
    fragment.append(literal(value.slice(offset)));
    node.replaceChildren(fragment);
  }

  return { chip, render, keyIcon };
}
