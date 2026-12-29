# User management

Open **Administration → Users** as an instance administrator. Search by display name, username or email. The Status column shows whether the account is enabled. Authentication shows which credentials are attached to it. Check the **Authentication** section below the table to see which sign-in methods the instance accepts.

![Users with their roles, account status and sign-in methods](/assets/screenshots/users.png)

## Create a local user

1. With local login enabled, select **New user**.
2. Enter a username and an initial password, then select **Create user**.
3. Open the target group and select **Settings → Add member**. Enter the username, choose a [group role](../guides/groups.md#permission-matrix) and select **Assign role**.

![New local user dialog with username and initial password fields](/assets/screenshots/new-user.png)

New users start without group memberships or administrator access. To let someone manage a single group, assign the Manager role in that group.

## Approve an external sign-in

When [automatic registration](authentication.md#registration-and-permissions) is disabled, eligible people who sign in through OIDC or a trusted proxy for the first time appear under **Pending sign-ins**. Verify the identity with your provider before granting access. A matching display name alone is insufficient.

![Pending OIDC sign-in with options to create a new account or link an existing one](/assets/screenshots/pending-sign-ins.png)

- **New account** — Enter a username and select **Approve sign-in** to create a passwordless account. Assign group roles separately.
- **Existing account** — Select an enabled local account and choose **Link account**. The external identity gains that account's existing permissions.

Review the mapping in **OIDC identities** or **Trusted proxy identities**. To remove a mapping, select **Unlink** on its row. This ends sessions associated with that identity.

![OIDC subject linked to the local account alex](/assets/screenshots/oidc-identities.png)

## Change account access

Use the actions on the user's row. The initial administrator and your own account are protected from these changes.

- **Disable** ends the user's sessions and prevents sign-in. **Enable** restores access.
- **Make administrator** grants an enabled account instance-wide access, including all groups and global resources.
- **Revoke administrator** removes instance-wide privileges. Review the user's group memberships to confirm what they can still access.
