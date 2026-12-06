// Resolve a required element in a server-rendered component.
export function required<T extends Element>(
  root: ParentNode,
  selector: string,
  type: { new (): T },
): T {
  const node = root.querySelector(selector);
  if (!(node instanceof type))
    throw new Error(`Missing or invalid element: ${selector}`);
  return node;
}

// Resolve an optional element, checking its actual DOM type.
export function optional<T extends Element>(
  root: ParentNode,
  selector: string,
  type: { new (): T },
): T | null {
  const node = root.querySelector(selector);
  return node instanceof type ? node : null;
}

// Return a typed form field that supports a string value.
export function field(
  form: HTMLFormElement,
  name: string,
): HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement {
  const node = form.elements.namedItem(name);
  if (
    node instanceof HTMLInputElement ||
    node instanceof HTMLSelectElement ||
    node instanceof HTMLTextAreaElement
  )
    return node;
  throw new Error(`Missing form field: ${name}`);
}

// Normalize event targets before delegated DOM operations.
export function target(event: Event): Element | null {
  return event.target instanceof Element ? event.target : null;
}
