# Sharing and public status pages

Use the **Sharing** tab on a signal to publish its health without giving visitors an Echo account. If the tab is missing, check that you can manage the group and that an administrator has [configured the status listener and public URL](../administration/deployment.md#public-status-and-badges).

## Choose visibility

Select a visibility level, enter a **Public label** for a shared signal and select **Save visibility**. Choose a label that visitors can understand without revealing internal names. Echo never substitutes the internal signal name.

| Visibility        | Signal page and badges | Group page |
| ----------------- | ---------------------- | ---------- |
| Private (default) | Unavailable            | Hidden     |
| Unlisted          | Anyone with the link   | Hidden     |
| Public            | Anyone with the link   | Listed     |

Treat unlisted links as secrets. Anyone who receives one can share it.

## Share a signal page

Open **Signal page** to check the public label, current state and availability. Copy the signal URL to share this view.

![Public Database backup page with its state and 30-day availability](/assets/screenshots/status-page.png)

## Share a group page

Choose **Group page** on a public signal to see all public signals in that group. Visitors can open each signal for details. The group has its own URL, which returns 404 when the last public signal leaves the page.

![Service status page listing three public signals in one group](/assets/screenshots/status-group.png)

## Embed a badge

Under **Badges**, choose the status badge for the current state or the availability badge for the configured window (30 days by default). Availability excludes pauses and shows **N/A** when there is no measured coverage.

Use **Copy Markdown** for a README, **Copy HTML** for a website or copy the SVG URL directly.

![Sharing controls with status and availability badge previews](/assets/screenshots/signal-badges.png)

## Replace or revoke links

The signal page and both badges share a key. **Replace signal links** rotates it. Switching from Public to Unlisted also rotates it. Update any embedded badges and shared links afterward.

Choose **Remove sharing** to stop publication. Making a signal private, moving it to another group or deleting it also revokes publication. Successful responses allow 15 seconds of caching. Third-party image proxies may keep copies longer.
