// The standalone Scalar browser bundle exposes this minimal interface.
interface ReferenceConfiguration {
  url: string;
  servers: { url: string }[];
  persistAuth: boolean;
  telemetry: boolean;
  withDefaultFonts: boolean;
  hideClientButton: boolean;
  customFetch: typeof fetch;
}

interface ScalarBrowser {
  createApiReference(selector: string, config: ReferenceConfiguration): unknown;
}

// Limit live requests to the current instance and require an explicit API token.
function referenceFetch(spec: URL, api: URL): typeof fetch {
  return async (input, init) => {
    const request = new Request(input, init);
    const url = new URL(request.url);
    if (url.href === spec.href && request.method === "GET") {
      return fetch(spec, { credentials: "same-origin", redirect: "error" });
    }
    if (
      url.origin !== api.origin ||
      !url.pathname.startsWith(`${api.pathname}/`)
    ) {
      throw new Error(
        "Requests must target this Echo instance's versioned API.",
      );
    }
    if (!/^Bearer\s+\S+$/i.test(request.headers.get("Authorization") ?? "")) {
      throw new Error(
        "Enter an API token in Authentication before sending requests.",
      );
    }
    return fetch(request, { credentials: "omit", redirect: "error" });
  };
}

// Mount the reference independently from Echo's normal frontend bundle.
function initReference(): void {
  const root = document.querySelector<HTMLElement>("#api-reference");
  if (!root) return;
  const scalar = (window as Window & { Scalar?: ScalarBrowser }).Scalar;
  const { specUrl, apiBase } = root.dataset;
  if (!scalar || !specUrl || !apiBase) {
    root.textContent =
      "API reference unavailable. Download the OpenAPI YAML above.";
    return;
  }
  const spec = new URL(specUrl, location.origin);
  const api = new URL(apiBase, location.origin);
  root.replaceChildren();
  scalar.createApiReference("#api-reference", {
    url: spec.href,
    servers: [{ url: api.href }],
    persistAuth: false,
    telemetry: false,
    withDefaultFonts: false,
    hideClientButton: true,
    customFetch: referenceFetch(spec, api),
  });
}

initReference();
