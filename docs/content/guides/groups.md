# Groups and permissions

Every signal belongs to one group. Instance administrators create groups and assign users the Viewer, Member or Manager role. Roles are cumulative within a group; administrators have instance-wide access. New users are not administrators and have no group memberships unless explicitly assigned.

![Group administration with Infrastructure and Applications](/assets/screenshots/groups.png)

## Group icons

Choose the icon beside **Name** when creating a group or editing it in **Settings**. Managers and instance administrators can choose one of 12 group symbols, change its color or upload an SVG (up to 256 KiB), PNG, JPEG or WebP (up to 1 MiB). Choose **Folder** to restore the default symbol. **Use theme color** resets the symbol color. Receiver logos are available only in the receiver picker. Save to apply the change for everyone in the group.

![Infrastructure settings with manager and viewer memberships](/assets/screenshots/group-settings.png)

## Permission matrix

| Browser operation                                    | Viewer | Member | Manager | Instance admin |
| ---------------------------------------------------- | :----: | :----: | :-----: | :------------: |
| View signals, history and receiver metadata          |  Yes   |  Yes   |   Yes   |      Yes       |
| Create, edit and delete signals                      |   —    |  Yes   |   Yes   |      Yes       |
| Manage signal ping credentials and receiver muting   |   —    |  Yes   |   Yes   |      Yes       |
| Manage and test group receivers                      |   —    |  Yes   |   Yes   |      Yes       |
| Manage group secrets                                 |   —    |  Yes   |   Yes   |      Yes       |
| Retry exhausted notifications                        |   —    |   —    |   Yes   |      Yes       |
| Rename group and manage memberships                  |   —    |   —    |   Yes   |      Yes       |
| Move signals between groups managed by the user      |   —    |   —    |   Yes   |      Yes       |
| Issue group API tokens                               |   —    |   —    |   Yes   |      Yes       |
| Issue personal API tokens                            |  Yes   |  Yes   |   Yes   |      Yes       |
| Create/delete groups and manage users                |   —    |   —    |    —    |      Yes       |
| Manage global receivers, secrets and instance tokens |   —    |   —    |    —    |      Yes       |
| Run maintenance                                      |   —    |   —    |    —    |      Yes       |

Personal tokens cannot exceed the owner's current access or token scope. External identity-provider groups only control admission to Echo; they do not map to the permissions in this table. See [Authentication](../administration/authentication.md).

## Group URLs

Each group has an immutable UUID, an editable display name and a unique automatically generated slug. Browser links use readable names such as `/groups/hq/signals`; REST API group paths also accept either the slug or the UUID, without redirecting. Group responses include both identifiers. Slugs are lowercase ASCII letters, digits and hyphens, with numeric suffixes for collisions. Renaming a group does not change its slug. Use the immutable UUID in integrations that must survive any future slug change. Existing UUID-based browser bookmarks redirect after authorization. Signal and receiver browser slugs are generated in their own group (global receivers have a separate namespace). A signal move preserves its browser slug when available, otherwise a suffix is assigned. Ping aliases and UUIDs remain independent of browser URLs.

### How identifiers are resolved

The same signal can be reached through three independent interfaces. Signal browser slugs are scoped to their group, REST API group identifiers can be slugs or UUIDs while signal identifiers remain UUIDs, and the ping alias is globally unique.

```mermaid
flowchart TB
    Browser["Browser: /groups/hq/signals/snapraid"] --> BrowserAuth["Browser session and group access"]
    BrowserAuth --> Slug["Resolve group and signal slugs"]
    API["REST API: group slug or UUID, signal UUID"] --> APIAuth["API principal and scope checks"]
    APIAuth --> ID["Resolve group, look up signal UUID"]
    Ping["Ping: UUID or ping alias"] --> PingAuth["Resolve signal and verify its ping credential if required"]
    Slug --> DB[("PostgreSQL: immutable resource IDs")]
    ID --> DB
    PingAuth --> DB
```

Browser group and signal links and receiver editor links use canonical slugs. Browser paths are not API paths, and the browser slug need not match the ping alias. Moving or renaming a signal does not invalidate its permanent ping UUID.

## Group dashboards and signal transfers

The **All groups** dashboard shows only accessible groups. Group-specific URLs identify the scope independently of browser session preferences. Permanent ping identifiers are generated as random UUIDs and cannot be changed. Use **Move** in the signal editor to choose another group you manage and select its receivers in a dialog. Move is disabled when no other eligible group exists. Unsaved editor changes must be explicitly discarded before moving. A transfer preserves the ping URL, token, schedule, state and history; keeps global receivers; and detaches old group receivers and their pending deliveries. Already claimed deliveries to detached receivers may still reach their destinations after the transfer commits; their acknowledgements cannot overwrite cancellation history. Rotate the ping token after transfer if former members must no longer be able to authenticate pings.

## Receiver access

Global receivers are created by instance administrators. Every group can attach them but can only see their name, description and type. Receiver settings, URLs, templates, credentials and signing keys are never returned to other users. Group-owned receivers can be configured by Members and Managers in their own group. Only delegate receiver editing to trusted users; restrict Echo’s network egress if arbitrary internal webhook or SMTP destinations are not permitted. Assignments outside a signal's group are rejected unless the receiver is global.

## API access

Viewers may create personal read-only or read/write tokens, but the token cannot exceed their current permissions. Group managers and instance administrators can issue group-owned tokens. Only instance administrators can issue instance tokens. See [API tokens](api-tokens.md).

## Secret isolation

A group's receivers can use only that group's secrets. Global secrets belong to global receivers and are not visible to group users. Global receivers expose their functionality without exposing their credentials.
