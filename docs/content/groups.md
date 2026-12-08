# Groups and permissions

Every signal belongs to one group. Instance administrators create groups and assign users the Viewer, Member or Manager role. Roles are cumulative within a group; administrators have instance-wide access. New users are not administrators and have no group memberships unless explicitly assigned.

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

Personal tokens cannot exceed the owner's current access or token scope. External identity-provider groups only control admission to Echo; they do not map to the permissions in this table. See [Authentication](authentication.md).

## Group URLs

Each group has an immutable UUID, an editable display name and a globally unique URL slug. Browser links use readable slugs such as `/groups/hq/signals`; REST API requests continue to use the UUID. Creating a group suggests a slug from its name. Leave the slug empty to generate it automatically, with numeric suffixes for collisions. Explicit slugs must contain 1–32 lowercase ASCII letters, digits or hyphens and start and end with a letter or digit.

Group managers can change the slug in **Settings → Group URL** independently of the display name. Renaming a group does not change its slug. Existing UUID-based browser bookmarks redirect to the current slug after authorization. Previous slug-based links are not preserved after an explicit slug change, and the released slug may be reused; update those bookmarks. Permanent ping UUIDs and custom ping aliases remain independent of groups and never change when a group name or slug changes or a signal is moved.

## Group dashboards and signal transfers

The **All groups** dashboard shows only accessible groups. Group-specific URLs identify the scope independently of browser session preferences. Signal ping slugs are generated as random UUIDs and cannot be changed. Use **Move** in the signal editor to choose another group you manage and select its receivers in a dialog. Move is disabled when no other eligible group exists. Unsaved editor changes must be explicitly discarded before moving. A transfer preserves the ping URL, token, schedule, state and history; keeps global receivers; and detaches old group receivers and their pending deliveries. Deliveries already in flight may complete before the transfer commits. Rotate the ping token after transfer if former members must no longer be able to authenticate pings.

## Receiver access

Global receivers are created by instance administrators. Every group can attach them but can only see their name, description and type. Receiver settings, URLs, templates, credentials and signing keys are never returned to other users. Group-owned receivers can be configured by Members and Managers in their own group. Only delegate receiver editing to trusted users; restrict Echo’s network egress if arbitrary internal webhook or SMTP destinations are not permitted. Assignments outside a signal's group are rejected unless the receiver is global.

## API access

Viewers may create personal read-only or read/write tokens, but the token cannot exceed their current permissions. Group managers and instance administrators can issue group-owned tokens. Only instance administrators can issue instance tokens. See [API tokens](api-tokens.md).

## Secret isolation

A group's receivers can use only that group's secrets. Global secrets belong to global receivers and are not visible to group users. Global receivers expose their functionality without exposing their credentials.
