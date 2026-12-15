// Disposable test ingress only. The synthetic credentials are not production secrets.
import { createServer, request } from "node:http";

const users = new Map([
  ["proxy-member", "echo-users"],
  ["proxy-denied", "echo-users-extra"],
  ["proxy-no-group", ""],
  ["proxy-pending", "echo-users"],
  ["admin", "echo-users"],
]);

createServer((incoming, outgoing) => {
  const headers = { ...incoming.headers };
  // Never forward caller-supplied identity assertions, even for anonymous requests.
  delete headers["x-e2e-verified-user"];
  delete headers["x-e2e-verified-groups"];
  delete headers["x-forwarded-for"];
  delete headers.forwarded;
  const authorization = headers.authorization;
  if (authorization?.startsWith("Basic ")) {
    delete headers.authorization;
    const decoded = Buffer.from(authorization.slice(6), "base64").toString(
      "utf8",
    );
    const separator = decoded.indexOf(":");
    const username = decoded.slice(0, separator);
    const password = decoded.slice(separator + 1);
    if (
      separator < 0 ||
      !users.has(username) ||
      password !== "e2e-password-123"
    ) {
      outgoing.writeHead(401, { "WWW-Authenticate": 'Basic realm="Echo E2E"' });
      outgoing.end();
      return;
    }
    headers["x-e2e-verified-user"] = username;
    const group = users.get(username);
    if (group) headers["x-e2e-verified-groups"] = group;
  }
  // Anonymous requests can reach the explicit local recovery and setup routes.
  const upstream = request(
    {
      hostname: "127.0.0.1",
      port: 8080,
      path: incoming.url,
      method: incoming.method,
      headers,
    },
    (response) => {
      outgoing.writeHead(response.statusCode ?? 502, response.headers);
      response.pipe(outgoing);
    },
  );
  upstream.on("error", () => {
    if (!outgoing.headersSent) outgoing.writeHead(502);
    outgoing.end();
  });
  incoming.on("aborted", () => upstream.destroy());
  incoming.pipe(upstream);
}).listen(8082, "0.0.0.0");
