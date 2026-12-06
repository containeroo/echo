// Enable visibility toggles for explicitly marked password fields.
export function initPasswordVisibility(): void {
  for (const control of document.querySelectorAll<HTMLElement>(
    ".password-field",
  )) {
    const input = control.querySelector<HTMLInputElement>(
      'input[type="password"]',
    );
    const button = control.querySelector<HTMLButtonElement>(
      "[data-password-toggle]",
    );
    const showIcon = button?.querySelector<HTMLElement>("[data-password-show]");
    const hideIcon = button?.querySelector<HTMLElement>("[data-password-hide]");
    if (!input || !button || !showIcon || !hideIcon) continue;

    const label = button.dataset.passwordLabel || "password";
    const setVisible = (visible: boolean): void => {
      input.type = visible ? "text" : "password";
      const action = `${visible ? "Hide" : "Show"} ${label}`;
      button.setAttribute("aria-label", action);
      button.title = action;
      showIcon.hidden = visible;
      hideIcon.hidden = !visible;
    };

    button.setAttribute("aria-controls", input.id);
    button.addEventListener("click", () =>
      setVisible(input.type === "password"),
    );
    input.form?.addEventListener("reset", () => setVisible(false));
    input.form?.addEventListener("submit", () => setVisible(false));
    window.addEventListener("pagehide", () => setVisible(false));
    button.hidden = false;
  }
}
