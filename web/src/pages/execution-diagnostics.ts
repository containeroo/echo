import { required, target } from "../lib/dom";

// Show a stable diagnostic dialog for both initial and live-refreshed execution rows.
export function initExecutionDiagnostics(): void {
  const dialog = document.querySelector("#execution-diagnostic");
  if (!(dialog instanceof HTMLDialogElement)) return;

  const heading = required(dialog, "[data-diagnostic-heading]", HTMLElement);
  const context = required(dialog, "[data-diagnostic-context]", HTMLElement);
  const message = required(dialog, "[data-diagnostic-message]", HTMLElement);
  const copy = required(dialog, "[data-copy]", HTMLButtonElement);
  const feedback = required(copy, ".copy-feedback", HTMLElement);

  document.addEventListener("click", (event) => {
    const button = target(event)?.closest("[data-execution-diagnostic]");
    if (!(button instanceof HTMLButtonElement) || dialog.open) return;

    const text = button.dataset.executionDiagnostic;
    const row = button.closest("tr");
    if (text === undefined || !row) return;

    // Treat reported diagnostics exclusively as text, never as markup.
    heading.textContent = button.textContent?.trim() || "Execution message";
    message.textContent = text;
    copy.dataset.copy = text;
    feedback.textContent = "Copy message";
    delete copy.dataset.copied;
    const metadata: string[] = [];
    if (row.dataset.executionFinished)
      metadata.push(`Finished: ${row.dataset.executionFinished}`);
    if (row.dataset.executionExitCode)
      metadata.push(`Exit code: ${row.dataset.executionExitCode}`);
    context.textContent = metadata.join(" · ");
    context.hidden = metadata.length === 0;
    dialog.showModal();
    message.scrollTop = 0;
  });
}
