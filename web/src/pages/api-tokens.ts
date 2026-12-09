// Initialize personal API token scope selection.
export function initAPITokens(): void {
  // Keep the explicit group selector relevant to the selected personal token scope.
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
