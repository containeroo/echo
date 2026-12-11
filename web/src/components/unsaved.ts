// Keep form snapshots in memory only; receiver settings can contain credentials.
const baselines = new WeakMap<HTMLFormElement, string>();
// Store a navigation target until its associated save succeeds or fails.
const pendingDestinations = new WeakMap<HTMLFormElement, string>();

// Capture the effective submitted fields, excluding action buttons and disabled inputs.
function editorState(form: HTMLFormElement): string {
  return JSON.stringify(Array.from(new FormData(form).entries()));
}

// Record a successfully initialized or saved editor state.
export function markPristine(form: HTMLFormElement): void {
  baselines.set(form, editorState(form));
}

// Compare actual values so reverting an edit removes the warning.
export function isDirty(form: HTMLFormElement): boolean {
  const baseline = baselines.get(form);
  return baseline !== undefined && baseline !== editorState(form);
}

// Complete an enhanced save before following a requested navigation destination.
export function savedDestination(
  form: HTMLFormElement,
  fallback: string,
): string {
  markPristine(form);
  const destination = pendingDestinations.get(form) ?? fallback;
  pendingDestinations.delete(form);
  // A save can replace sibling forms or an editor explicitly identified by the action.
  for (const editor of document.querySelectorAll<HTMLFormElement>(
    "[data-editor-family]",
  )) {
    if (replacesEditor(form, editor)) markPristine(editor);
  }
  return destination;
}

// Leave the editor dirty on validation or network failure.
export function cancelPendingNavigation(form: HTMLFormElement): void {
  pendingDestinations.delete(form);
}

// Identify editors replaced by a successful submission without knowing application routes.
function replacesEditor(
  form: HTMLFormElement,
  editor: HTMLFormElement,
): boolean {
  const family = editor.dataset.editorFamily;
  return (
    !!family &&
    (form.dataset.editorFamily === family ||
      form.dataset.replacesEditor === family)
  );
}

// Prefer the visible editor when a dialog has alternative forms for one resource.
function saveCandidate(
  root: ParentNode,
  changed: HTMLFormElement[],
): HTMLFormElement | undefined {
  if (
    root instanceof HTMLDialogElement &&
    root.hasAttribute("data-editor-navigates-on-close")
  ) {
    return (
      root.querySelector<HTMLFormElement>(
        "form[data-editor-family]:not([hidden])",
      ) ?? undefined
    );
  }
  return changed.length === 1 ? changed[0] : undefined;
}

// Offer saving only when the editor can verify a successful submission.
function canSaveEditor(form: HTMLFormElement, destination?: string): boolean {
  if (form.hasAttribute("data-enhanced-save")) return true;
  return destination === undefined && form.hasAttribute("data-inline-secret");
}

// Ignore modified clicks, downloads, external links and same-page anchors.
function navigationURL(event: MouseEvent): URL | undefined {
  const link =
    event.target instanceof Element ? event.target.closest("a[href]") : null;
  if (!(link instanceof HTMLAnchorElement) || event.button !== 0) return;
  if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
  if ((link.target && link.target !== "_self") || link.hasAttribute("download"))
    return;
  const url = new URL(link.href);
  if (url.origin !== location.origin) return;
  if (
    url.pathname === location.pathname &&
    url.search === location.search &&
    url.hash
  )
    return;
  return url;
}

// Protect editable forms from accidental dialog closure and page navigation.
export function initUnsavedChanges(): void {
  const forms = [
    ...document.querySelectorAll<HTMLFormElement>("[data-unsaved-form]"),
  ];
  if (!forms.length) return;
  for (const form of forms) markPristine(form);
  let leaving = false;
  let confirmation: HTMLDialogElement | undefined;

  // Limit dirty and busy queries to the dialog or page being left.
  const dirty = (root: ParentNode = document) =>
    forms.filter((form) => root.contains(form) && isDirty(form));
  const busy = (root: ParentNode = document) =>
    forms.some(
      (form) =>
        root.contains(form) && form.getAttribute("aria-busy") === "true",
    );

  // Native submits retain their original redirect, validation and one-time token flows.
  for (const form of forms) {
    form.addEventListener("submit", (event) => {
      queueMicrotask(() => {
        if (!event.defaultPrevented) leaving = true;
      });
    });
  }

  window.addEventListener("beforeunload", (event) => {
    if (leaving || (!dirty().length && !busy())) return;
    event.preventDefault();
    event.returnValue = "";
  });
  window.addEventListener("pageshow", () => {
    leaving = false;
  });

  // Offer saving only for forms whose enhanced submission can verify success.
  function confirm(
    root: ParentNode,
    leave: () => void,
    destination?: string,
    otherForms?: HTMLFormElement[],
    resetAction = false,
  ): void {
    if (confirmation || busy(root)) return;
    const changed = otherForms ?? dirty(root);
    if (!changed.length) {
      leave();
      return;
    }
    const navigatesOnClose =
      root instanceof HTMLDialogElement &&
      root.hasAttribute("data-editor-navigates-on-close");
    const active = saveCandidate(root, changed);
    const submit =
      active?.querySelector<HTMLButtonElement>(
        'button[type="submit"].primary-action:not([disabled])',
      ) ??
      active?.querySelector<HTMLButtonElement>(
        'button[type="submit"]:not([disabled])',
      );
    const canSave =
      !otherForms &&
      !resetAction &&
      active &&
      submit &&
      canSaveEditor(active, destination);
    const dialog = document.createElement("dialog");
    confirmation = dialog;
    dialog.className = "compact-dialog unsaved-dialog";
    dialog.setAttribute("aria-label", "Unsaved changes");
    const heading = document.createElement("h2");
    heading.textContent = "Unsaved changes";
    const message = document.createElement("p");
    message.textContent =
      "Leaving this editor will discard your unsaved changes.";
    if (otherForms)
      message.textContent =
        "Continuing will discard unsaved changes in the other editors on this page.";
    if (resetAction)
      message.textContent =
        "Continuing will discard your unsaved changes to this value.";
    if (canSave && changed.some((form) => form !== active)) {
      message.textContent =
        "Only the selected editor can be saved. Changes in other forms will be discarded.";
    }
    const actions = document.createElement("div");
    actions.className = "dialog-actions";
    // Attach a single explicit choice to the confirmation dialog.
    const button = (label: string, style: string, action: () => void) => {
      const node = document.createElement("button");
      node.type = "button";
      node.className = style;
      node.textContent = label;
      node.addEventListener("click", action);
      actions.append(node);
      return node;
    };
    // Release the guard before replaying the chosen action.
    const close = () => {
      confirmation = undefined;
      dialog.close();
    };
    const keep = button("Keep editing", "secondary-action", close);
    keep.autofocus = true;
    button("Discard changes", "danger-action", () => {
      for (const form of changed) {
        // Page navigation destroys the editor; reusable dialogs need their defaults restored.
        if (
          !resetAction &&
          (otherForms ||
            (root instanceof HTMLDialogElement && !navigatesOnClose))
        ) {
          form.reset();
          form.dispatchEvent(new Event("editor-discard"));
        }
        markPristine(form);
      }
      close();
      leave();
    });
    if (canSave)
      button("Save and leave", "primary-action", () => {
        close();
        if (destination !== undefined)
          pendingDestinations.set(active, destination);
        active.requestSubmit(submit);
        if (active.getAttribute("aria-busy") !== "true")
          cancelPendingNavigation(active);
      });
    dialog.append(heading, message, actions);
    dialog.addEventListener("close", () => {
      if (confirmation === dialog) confirmation = undefined;
      dialog.remove();
    });
    document.body.append(dialog);
    dialog.showModal();
    keep.focus();
  }

  // Submitting a different editor can also navigate away from unsaved work.
  document.addEventListener(
    "submit",
    (event) => {
      const form = event.target;
      if (!(form instanceof HTMLFormElement) || event.defaultPrevented) return;
      // Some actions preserve other editors; resource replacements acknowledge their own drafts.
      if (form.hasAttribute("data-preserves-editors")) return;
      const others = dirty().filter(
        (other) => other !== form && !replacesEditor(form, other),
      );
      if (!others.length) return;
      event.preventDefault();
      event.stopImmediatePropagation();
      const submitter = event.submitter;
      confirm(
        document,
        () => form.requestSubmit(submitter ?? undefined),
        undefined,
        others,
      );
    },
    true,
  );

  // Intercept explicit editor close controls before their existing handlers run.
  document.addEventListener(
    "click",
    (event) => {
      if (!(event.target instanceof Element) || event.defaultPrevented) return;
      const reset = event.target.closest<HTMLButtonElement>(
        "[data-editor-reset]",
      );
      if (reset?.form && isDirty(reset.form)) {
        event.preventDefault();
        event.stopImmediatePropagation();
        confirm(reset.form, () => reset.click(), undefined, undefined, true);
        return;
      }
      const closer = event.target.closest(
        "[data-close-dialog], [data-close-receiver]",
      );
      const dialog = closer?.closest("dialog");
      if (dialog && (dirty(dialog).length || busy(dialog))) {
        event.preventDefault();
        event.stopImmediatePropagation();
        confirm(dialog, () => dialog.close());
        return;
      }
      const url = navigationURL(event);
      if (!url) return;
      if (!dirty().length && !busy()) return;
      event.preventDefault();
      event.stopImmediatePropagation();
      const editor = document.querySelector<HTMLDialogElement>(
        "dialog[data-editor-navigates-on-close][open]",
      );
      confirm(
        editor && !dirty().some((form) => !editor.contains(form))
          ? editor
          : document,
        () => {
          leaving = true;
          location.assign(url.href);
        },
        url.href,
      );
    },
    true,
  );

  for (const dialog of new Set(
    forms
      .map((form) => form.closest("dialog"))
      .filter((dialog): dialog is HTMLDialogElement => dialog !== null),
  )) {
    dialog.addEventListener("cancel", (event) => {
      if (event.defaultPrevented || (!dirty(dialog).length && !busy(dialog)))
        return;
      event.preventDefault();
      confirm(dialog, () => dialog.close());
    });
  }
}
