// Copy credentials on secure origins, with a manual selection fallback for local HTTP.
export async function copySecret(input: HTMLInputElement, button: HTMLElement) {
  const label = button.querySelector("[data-action-label]") ?? button;
  try {
    await navigator.clipboard.writeText(input.value);
    label.textContent = "Copied";
  } catch {
    input.type = "text";
    input.focus();
    input.select();
    label.textContent = "Select and copy";
  }
}
