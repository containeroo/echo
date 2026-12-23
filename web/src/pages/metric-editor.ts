import { required } from "../lib/dom";

// Keep the native form order so each condition stays with its metric after removals.
export function initMetricEditor(form: HTMLFormElement): void {
  const editor = form.querySelector<HTMLElement>("[data-metric-editor]");
  if (!editor) return;

  const rows = required(editor, "[data-metric-rows]", HTMLElement);
  const add = required(editor, "[data-add-metric]", HTMLButtonElement);
  const metric = required(
    editor,
    "[data-metric-template]",
    HTMLTemplateElement,
  );
  const condition = required(
    editor,
    "[data-condition-template]",
    HTMLTemplateElement,
  );

  function update(): void {
    add.disabled = rows.childElementCount >= Number(add.dataset.limit);
    for (const row of rows.children) {
      const count = row.querySelectorAll("[data-condition]").length;
      required(row, "[name=metric_count]", HTMLInputElement).value =
        String(count);
      const button = required(row, "[data-add-condition]", HTMLButtonElement);
      button.disabled = count >= Number(button.dataset.limit);
    }
  }

  editor.addEventListener("click", (event) => {
    if (!(event.target instanceof Element)) return;
    const button = event.target.closest("button");
    if (!button) return;
    if (button === add) {
      rows.append(metric.content.cloneNode(true));
      rows.lastElementChild?.querySelector("input")?.focus();
    } else if (button.hasAttribute("data-add-condition")) {
      const row = button.closest("[data-metric]");
      if (!row) return;
      const list = required(row, "[data-conditions]", HTMLElement);
      list.append(condition.content.cloneNode(true));
      list.lastElementChild?.querySelector("select")?.focus();
    } else if (button.hasAttribute("data-remove")) {
      button.closest("[data-condition], [data-metric]")?.remove();
    } else return;
    update();
    rows.dispatchEvent(new Event("input", { bubbles: true }));
  });
  update();
}
