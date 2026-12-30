import { initTableTooltips } from "../components/table-tooltip";

// Initialize token actions and personal token scope selection.
export function initAPITokens(): void {
  const actions = document.querySelector<HTMLElement>("[data-token-actions]");
  if (actions)
    initTableTooltips(actions, (button) => button.dataset.tooltip ?? "");

  const scope = document.querySelector<HTMLSelectElement>("[data-token-scope]");
  const groups = document.querySelector<HTMLFieldSetElement>(
    "[data-token-groups]",
  );
  if (!scope || !groups) return;
  const choices = [
    ...groups.querySelectorAll<HTMLInputElement>('input[type="checkbox"]'),
  ];
  if (!choices.length) scope.value = "all";
  const update = () => {
    groups.hidden = scope.value === "all";
    groups.disabled = groups.hidden;
    if (choices[0]) {
      choices[0].setCustomValidity(
        groups.hidden || choices.some((choice) => choice.checked)
          ? ""
          : "Select at least one group.",
      );
    }
  };
  scope.addEventListener("change", update);
  groups.addEventListener("change", update);
  scope.form?.addEventListener("editor-discard", update);
  update();
}
