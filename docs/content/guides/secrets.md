# Secrets

Secrets let you reuse credentials and rotate them without editing receivers. Literal receiver settings are also supported.

Create reusable credentials under a group's **Secrets** page or **Administration → Global secrets**. Use `${slack-token}` or `Bearer ${slack-token}` in webhook URLs, HTTP header values, SMTP usernames/passwords, custom webhook signing keys and receiver template variable values. The receiver editor offers inline secret chips, a key-button picker and autocomplete when typing `${`. Password and signing-key inputs keep native masked editing for literal values. Notification body and subject templates do not expand `${name}` directly; use a named variable containing the reference and access it through `.Vars`. Preview uses synthetic values; actual sends and receiver tests use resolved values. Select **Create secret** in a receiver field’s picker to create and insert a reference without saving or leaving the receiver. The new secret is saved immediately in the receiver’s own scope, even if the receiver is later discarded. **Manage secrets** opens a separate tab; the picker refreshes its metadata when you return.

![Infrastructure secrets and their receiver references](/assets/screenshots/group-secrets.png)

Secrets belong to exactly one scope: group-owned receivers can reference only their own group's secrets; global receivers can reference only global secrets. Group members and managers can create, reveal, edit and delete encrypted credentials within their group. Only instance administrators can configure, reveal or change deployment bindings. A receiver editor can send a referenced credential to an arbitrary destination, so only delegate this permission to trusted users. Global receivers remain centrally managed and do not expose their settings or secrets to other groups.

![Global secrets used by instance-managed receivers](/assets/screenshots/global-secrets.png)

Encrypted values and deployment binding names are stored with authenticated encryption using the instance receiver encryption key and separate associated data. The UI lists names, copyable references, sources and usage counts. Select a nonzero usage count to see and open the referencing receivers within the same scope. Use Edit and Show current value to explicitly reveal and edit a saved encrypted credential. Administrators can reveal and edit the binding name for environment and file sources, not the external credential itself. The reveal response is not cached, and the editor clears its value when closed. Secret values are resolved at delivery time, including retries, and are not interpolated recursively. Missing references are rejected when saving a receiver; missing external values fail delivery and retry. Rotation replaces a value without changing its name or source; remove receiver references before deleting a secret. An already in-flight notification may use the previous value.

Supported sources:

- **Encrypted value**: provide the credential directly; authorized editors can reveal or replace it later.
- **Environment variable**: provision a variable on every replica, for example `SLACK_TOKEN` or `ECHO__SECRET_SLACK_TOKEN`, and register its complete name as the binding. Restart replicas when changing environment variables.
- **Mounted file**: mount a dedicated read-only directory at `/run/echo-secrets` and register a filename (not an arbitrary path), for example `slack-token`. Files are read for each delivery, with trailing CR/LF removed; symlinks cannot escape the mount. Do not mount other application credentials in this directory.

Environment names may contain ASCII letters (upper- or lowercase), digits and underscores, and must not start with a digit. `ECHO__*` is reserved for application settings, except for `ECHO__SECRET_*` with a nonempty suffix (for example, `ECHO__SECRET_SLACK_TOKEN` and `ECHO__SECRET__SLACK_TOKEN` are both allowed). `PATH`, `HOME`, `USER`, `LOGNAME`, `SHELL`, `PWD` and `HOSTNAME` are also blocked. These restrictions are case-insensitive; actual lookup uses the supplied name unchanged. Only instance administrators may register external bindings. The denylist protects Echo settings and common system variables, not every unrelated credential in the process environment: provision only credentials that trusted administrators may use.

Example Kubernetes configuration (inside the Echo container):

```yaml
env:
  - name: ECHO__SECRET_SLACK_TOKEN
    valueFrom:
      secretKeyRef:
        name: echo-notifications
        key: slack-token
volumeMounts:
  - name: notification-secrets
    mountPath: /run/echo-secrets
    readOnly: true
```

Add the corresponding pod volume:

```yaml
volumes:
  - name: notification-secrets
    secret:
      secretName: echo-notifications
```

Register the binding as `slack-token`, then set the receiver's `Authorization` header to `Bearer ${slack-token}`. Direct `${env:...}` and `${file:...}` references are not accepted in receiver fields. Literal values remain supported; `${...}` in supported fields is reserved for named secret references. When introducing secrets, replace previously saved raw credentials with references and rotate them if they were exposed elsewhere. Resolved webhook signing keys must satisfy the same 32–256 URL-safe character policy as literal keys.

Groups can use a global receiver without seeing its credentials. Global secrets stay hidden in group secret lists and pickers.

Administrator secret editors load the environment binding policy once per page and validate names immediately, including when creating a secret from a receiver editor. The policy is the same one used by the server for configuration, mutations and delivery-time resolution. If it cannot be loaded, saving still uses authoritative backend validation. The policy response contains only rules, not environment variable values or information about which variables are set.

When upgrading from a version that treated variable values as literal strings, review any existing variable containing `${...}`. These values now represent secret references. Re-save affected browser/API-managed receivers so Echo records their dependencies, or increment the declarative configuration revision and reconcile a changed receiver definition. Missing dependencies fail delivery rather than sending an unresolved reference.
