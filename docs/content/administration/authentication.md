# Authentication

Echo supports three browser authentication modes. Every human identity maps to a local Echo account; authorization is managed separately through instance roles and group memberships.

| Mode              | Identity source                               | When to use it                  |
| ----------------- | --------------------------------------------- | ------------------------------- |
| `local` (default) | Echo username and password                    | Standalone installations        |
| `oidc`            | OpenID Connect provider, such as Keycloak     | Centralized single sign-on      |
| `proxy`           | Verified headers from a trusted reverse proxy | Existing authentication gateway |

Machine clients use [API tokens](../guides/api-tokens.md); signal reports use their own optional bearer credentials. Neither requires an interactive identity-provider login.

## First administrator and local recovery

1. Generate a setup token with `openssl rand -hex 32` (64 hexadecimal characters) and set `ECHO__SETUP_TOKEN` before startup. Echo requires at least 32 bytes until the initial administrator exists; see [Setup token](configuration.md#setup-token).
2. For OIDC or proxy mode, set `ECHO__LOCAL_LOGIN=true`. A fresh database in external mode requires this setting.
3. Open `/setup` (under your route prefix, if configured) and create the initial administrator.
4. Echo automatically signs you in as the initial local administrator and opens the dashboard, including in OIDC and proxy modes. For subsequent local sign-ins, use `/auth/local`.
5. Sign in through the external provider in a separate browser session. Approve or link the verified external identity in **Administration → Users**. Ensure that the external identity is linked to an administrator account or explicitly promote the intended account.
6. Verify administrator access through the external provider before optionally disabling local recovery.

The setup endpoint is disabled after the first administrator is created. The initial session uses the same lifetime, cookie protection and revocation rules as regular local sessions. Disabling local recovery in external mode also prevents the initial session from authenticating. Keep recovery credentials secure. With local recovery enabled, OIDC discovery is deferred until external login is requested, so a provider outage does not prevent local administration.

## Account preferences

Open **Preferences** from the account menu to change the theme, table density or display name. Users with a local password can also change it here.

![Account preferences for a local user](/assets/screenshots/preferences.png)

## OIDC

Register a confidential OpenID Connect client with your provider. Echo uses the authorization-code flow with PKCE and signed authorization state. Configure an exact callback URL, for example `https://echo.example.com/auth/callback`.

Set these environment variables on the Echo process or container (in Compose, under `services.echo.environment`; in Kubernetes, use environment variables and Secret references):

```yaml
ECHO__AUTH_MODE: oidc
ECHO__PUBLIC_URL: https://echo.example.com
ECHO__LOCAL_LOGIN: "true"
ECHO__ALLOW_USER_REGISTRATION: "false"
ECHO__OIDC_ISSUER: https://keycloak.example.com/realms/hq
ECHO__OIDC_CLIENT_ID: echo
ECHO__OIDC_CLIENT_SECRET: CHANGE_ME
ECHO__OIDC_SESSION_SECRET: CHANGE_ME
ECHO__OIDC_GROUP_CLAIM: groups
ECHO__ALLOWED_GROUPS: echo-users
```

Replace the client secret with the provider-issued credential and generate the session secret with `openssl rand -hex 32` (64 hexadecimal characters from 32 random bytes). This is the recommended generated length, rather than an Echo-specific validation rule. Use the same session secret and authentication configuration on every replica. Do not commit either secret. The session secret protects OIDC authorization state; it is separate from the receiver encryption key.

The issuer must be reachable from Echo and the browser. The callback must match the public URL used by Echo, including any configured mount path. For a prefixed deployment, use a matching public URL such as `https://example.com/echo`, route prefix `/echo` and registered callback `https://example.com/echo/auth/callback`.

### Keycloak example

In the intended realm:

1. Create an OpenID Connect client named `echo`. Enable client authentication and Standard flow; leave Direct access grants disabled.
2. Set Valid redirect URIs to the exact Echo callback URL. Copy the client secret from Credentials.
3. Create a realm group named `echo-users` and assign the users who may sign in.
4. In the client's dedicated client scope, add a Group Membership mapper. Set Token Claim Name to `groups`, disable Full group path for this example, and enable Add to ID token. A group claim of `echo-users` must match the Echo allowlist exactly; `/echo-users` is a different value.
5. Configure the environment shown above, complete initial setup and verify sign-in with an allowed user and a user outside the group.

If login fails, check the issuer, exact redirect URI, credentials and group claim. Do not relax issuer or redirect validation to work around deployment errors.

Echo creates its own server-side browser session after a successful callback. Signing out invalidates that Echo session; it does not necessarily sign the user out of the identity provider.

## Trusted proxy

Use this mode when an authentication gateway already verifies users. Echo accepts identity headers only from configured trusted peers. The gateway must remove or overwrite all configured identity headers before forwarding authenticated requests.

```yaml
ECHO__AUTH_MODE: proxy
ECHO__PUBLIC_URL: https://echo.example.com
ECHO__LOCAL_LOGIN: "true"
ECHO__ALLOW_USER_REGISTRATION: "false"
ECHO__TRUSTED_PROXY_CIDRS: 10.42.0.10/32
ECHO__TRUSTED_USERNAME_HEADERS: X-Auth-Request-User
ECHO__TRUSTED_GROUP_HEADERS: X-Auth-Request-Groups
ECHO__ALLOWED_GROUPS: echo-users
```

The CIDR and headers are examples; replace them with the actual immediate proxy peer addresses and verified header names. Use the narrowest practical CIDRs. Never trust forwarded identity headers from arbitrary clients or expose an alternate route that bypasses the authentication boundary. Restrict direct access with firewall rules or Kubernetes NetworkPolicy. A proxy should forward the public host and preserve the application route prefix.

The gateway may need separate routing rules for `/ping/...` and bearer-authenticated API clients: these endpoints have their own authentication semantics and should not require interactive sign-in. Keep identity headers stripped on unauthenticated routes. Restrict local recovery access to authorized operators. If the gateway requires an external login on every browser route, it will also require that login before forwarding setup and local recovery requests; Echo cannot bypass that gateway policy.

## Registration and permissions

`--allowed-groups` is an optional external sign-in gate. Any exact matching group permits the identity to proceed to account resolution. A configured allowlist rejects missing or nonmatching groups; an empty allowlist disables this gate. It does not grant Echo group membership or administrator privileges.

Automatic registration is disabled by default. Administrators must [approve or link a verified identity](users.md#approve-an-external-sign-in) before an eligible new user can sign in. With automatic registration enabled, eligible identities receive ordinary accounts without group memberships or instance administrator access. Echo scopes OIDC identities by issuer and subject and proxy identities by the trusted proxy identity namespace.

See [User management](users.md) for account access, [Groups and permissions](../guides/groups.md) for group roles and [Configuration](configuration.md#authentication) for flags.

### Stable trusted-proxy subjects

Set `--trusted-subject-headers` (`ECHO__TRUSTED_SUBJECT_HEADERS`) to `X-Auth-Request-Subject` to use the verified provider subject instead of the legacy username/email. This is opt-in; when configured, a missing subject rejects authentication. Keep the previous header configuration until an administrator has explicitly linked existing accounts to their new subjects. Disable automatic registration during migration to avoid duplicate accounts; use the local recovery login to manage identity links. Never adopt an account merely because its email or username matches. The ingress must sanitize all accepted headers.

Account preferences include an optional display name override. Verified nonblank provider email and display-name claims are synchronized after successful external authorization; absent claims retain the last known values. The override takes precedence over the provider name and username, and an empty override resets it. Display names and email metadata never grant access or change identity links.

During rollout, keep the existing username/email header priority unchanged while adding new gateway claims. Otherwise adding a username header can change a legacy subject even before stable subject headers are enabled. When ready, disable registration, enable stable subjects and authenticate through the gateway to record the pending verified subject. Use the local recovery account to assign that subject to the existing account, verify access, and retire obsolete mappings. Keep the same issuer namespace.
