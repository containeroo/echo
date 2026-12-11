import { object } from "../lib/api";
import { optional } from "../lib/dom";

// EnvironmentPolicy is the static binding policy supplied by Echo.
export interface EnvironmentPolicy {
  initial_characters: string;
  characters: string;
  max_length: number;
  reserved_names: string[];
  reserved_prefixes: string[];
  allowed_prefixes: string[];
  reserved_prefix_message: string;
}

// Share one request between every secret editor on the current page.
let policyRequest: Promise<EnvironmentPolicy | undefined> | undefined;

// Check the element types of a policy list.
function strings(value: unknown): value is string[] {
  return (
    Array.isArray(value) && value.every((item) => typeof item === "string")
  );
}

// Reject unexpected policy responses rather than guessing the server's rules.
function decodePolicy(value: unknown): EnvironmentPolicy | undefined {
  const policy = object(value);
  if (!policy) return undefined;
  if (
    typeof policy.initial_characters !== "string" ||
    typeof policy.characters !== "string"
  )
    return undefined;
  if (
    typeof policy.max_length !== "number" ||
    !Number.isSafeInteger(policy.max_length) ||
    policy.max_length <= 0
  )
    return undefined;
  if (
    !strings(policy.reserved_names) ||
    !strings(policy.reserved_prefixes) ||
    !strings(policy.allowed_prefixes)
  )
    return undefined;

  if (
    typeof policy.reserved_prefix_message !== "string" ||
    !policy.reserved_prefix_message
  )
    return undefined;

  return {
    initial_characters: policy.initial_characters,
    characters: policy.characters,
    max_length: policy.max_length,
    reserved_names: policy.reserved_names,
    reserved_prefixes: policy.reserved_prefixes,
    allowed_prefixes: policy.allowed_prefixes,
    reserved_prefix_message: policy.reserved_prefix_message,
  };
}

// Load the policy once without sending any binding name or credential.
function loadPolicy(url: string): Promise<EnvironmentPolicy | undefined> {
  policyRequest ??= (async () => {
    try {
      const response = await fetch(url, {
        headers: { Accept: "application/json" },
        cache: "no-store",
        redirect: "error",
      });
      if (!response.ok) return undefined;
      return decodePolicy(await response.json());
    } catch {
      return undefined;
    }
  })();

  return policyRequest;
}

// Evaluate the supplied ASCII name and namespace rules without hardcoded restrictions.
export function environmentBindingError(
  policy: EnvironmentPolicy,
  name: string,
): string {
  if (!validName(policy, name))
    return "Enter a valid environment variable name.";

  const normalized = name.toUpperCase();
  if (policy.reserved_names.includes(normalized))
    return "This environment variable is reserved.";
  if (policy.allowed_prefixes.includes(normalized))
    return "Enter a name after the allowed prefix.";
  if (policy.allowed_prefixes.some((prefix) => normalized.startsWith(prefix)))
    return "";
  if (policy.reserved_prefixes.some((prefix) => normalized.startsWith(prefix)))
    return policy.reserved_prefix_message;

  return "";
}

// Check the name against the supplied character sets and length limit.
function validName(policy: EnvironmentPolicy, name: string): boolean {
  const first = name[0];
  if (!first || name.length > policy.max_length) return false;
  if (!policy.initial_characters.includes(first)) return false;

  return Array.from(name).every((character) =>
    policy.characters.includes(character),
  );
}

// Bind native form validation and immediate feedback to the shared policy.
export function bindEnvironmentPolicy(
  form: HTMLFormElement,
  field: HTMLInputElement | HTMLTextAreaElement,
  url: string | undefined,
  isEnvironment: () => boolean,
): () => void {
  const feedback = optional(form, "[data-environment-error]", HTMLElement);
  if (!url || !feedback) return () => {};

  let policy: EnvironmentPolicy | undefined;
  let loaded = false;
  let markedInvalid = false;

  const refresh = () => {
    const active = isEnvironment() && !field.disabled && field.value !== "";
    let error = "";
    let message = "";
    if (active) {
      if (policy) {
        error = environmentBindingError(policy, field.value);
        message = error;
      } else if (!loaded) {
        error = "Loading environment binding rules…";
        message = error;
      } else {
        message =
          "Unable to load binding rules. Echo will validate the binding when saving.";
      }
    }

    field.setCustomValidity(error);
    if (error) {
      field.setAttribute("aria-invalid", "true");
      markedInvalid = true;
    } else if (markedInvalid) {
      field.removeAttribute("aria-invalid");
      markedInvalid = false;
    }
    feedback.textContent = message;
    feedback.hidden = message === "";
  };

  field.addEventListener("input", refresh);
  form.addEventListener("editor-discard", refresh);
  void loadPolicy(url).then((result) => {
    policy = result;
    loaded = true;
    refresh();
  });
  refresh();

  return refresh;
}
