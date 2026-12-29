# API tokens

Echo supports three ownership models for opaque bearer credentials:

| Owner    | Management location                  | Access                                                                                       |
| -------- | ------------------------------------ | -------------------------------------------------------------------------------------------- |
| Personal | Account → API tokens                 | Selected groups or all accessible groups; current account status and memberships still apply |
| Group    | Group settings → API tokens          | One group; created and revoked by group managers or instance administrators                  |
| Instance | Administration → Instance API tokens | All groups and global resources; created by instance administrators                          |

Each token can be read-only or read/write and can expire after one day, seven days, 30 days, 90 days, one year, or never. The default UI permission is read-only with a 90-day expiration. Personal tokens cannot access instance administration. Group tokens have at most member-level resource permissions and survive the creator leaving the group. Deleting a group or account deletes tokens owned by it. Administrators can see and revoke all token metadata in the instance administration page.

![Instance API tokens with permissions, last use and expiration](/assets/screenshots/api-tokens.png)

A token is generated from 32 random bytes encoded as 43 unpadded Base64url characters, prefixed with `echo_` (48 ASCII characters in total), and shown once. Echo issues these tokens; clients must use the complete value including the prefix, not generate their own or truncate it. Only its SHA-256 digest is stored. Revocation is effective for new requests immediately; in-flight operations may finish. Last-use timestamps are updated at most once every five minutes. Disabling a personal token's owner or removing a membership prevents access immediately. Re-enabling the account or restoring its membership restores applicable permissions for still-valid tokens.

## Create and revoke

Open the appropriate API tokens page, choose a name, permission and expiration, and copy the token when it is displayed. Personal tokens also let you choose their group scope. Keep the token in a secure credential store. It cannot be retrieved after creation.

Group tokens are independent machine identities, not user accounts. Their access is limited to group resource operations. Instance tokens can manage global and group resources, but cannot change user permissions or issue replacement tokens.

Revoke unused or compromised tokens through the same management page. Use a read-only token for monitoring and prefer group tokens over personal tokens for unattended group automation.

Every token management page links to the interactive API reference (`/api/docs`) and the downloadable OpenAPI contract. The example curl command uses the configured public URL and route prefix. Enter the token manually in the reference; Echo never inserts a newly issued credential into an example. See [REST API](../reference/api.md) for request examples and operation details. Ping authentication is configured independently on each signal.
