# History and availability

## Explore the timeline

Use the clock in **History** or a signal’s **Activity** tab to filter by time. **All time** searches retained history. Quick ranges are recalculated on refresh, with Today and Yesterday following UTC calendar days. **Load more** keeps the original interval for consistent pagination.

For a fixed range, enter **From** and **To** in UTC and select **Apply**. Copy the page URL to share your filters. **All time** removes only the time range. **Clear filters** restores all defaults.

The History page defaults to significant activity, hiding ordinary pings. Filter by event type, signal or literal search; filters apply automatically and search covers retained history rather than only the visible page. History initially loads 20 entries. Select **Load more** to append the next 20 older entries, using the existing exclusive cursor. Individual signal pages omit the redundant Signal column; the Group column appears only in All groups history. Changing filters or refreshing returns to the newest matching entries. Each notification has one timeline row showing its latest state and an expandable list of the most recent 20 attempts; all completed attempts are retained until the delivery expires. A response accepted by the receiver is not proof that a person read the notification. Only safe diagnostic categories and HTTP status codes are retained, not response bodies or credentials.

Failed deliveries retry with capped exponential backoff. Exhausted deliveries leave the pending queue; a group manager or instance administrator can retry one if its receiver is still assigned, enabled and accessible. A retry uses the original event and current receiver settings, which may no longer reflect the signal's current state. It starts a new budget without resetting lifetime attempt numbers. Test notifications do not enter operational history. Muting or removing an assignment cancels its pending work and preserves delivery history. An already claimed send may still reach its destination; its late acknowledgement is ignored. Interrupted attempts without a committed acknowledgement do not consume the retry budget. Deleting a signal or group also removes its associated history. Receiver information from previous groups is redacted when viewing a moved signal.

Availability coverage begins when monitoring starts and is limited by retained history. If the beginning of an ongoing outage is no longer retained, its displayed duration is a lower bound. See [Maintenance](../administration/maintenance.md) for retention settings.

![Notification history with delivery-attempt details expanded](/assets/screenshots/history.png)

## Availability

Hover over a bar or focus it with the keyboard to inspect the UTC interval, measured coverage, downtime, longest outage and paused time. Echo loads successful ping, explicit failure and missed ping deadline counts on demand. A missed deadline is a recorded transition, not an estimate of lost network requests. Counts show **Unavailable** when retention prevents a reliable total.

Select a bar to open **Activity** with all event types for that exact interval. The start is inclusive and the end is exclusive. Search, event filters and pagination preserve the interval. Select **All time** in the time picker to keep the other filters and search across retained history.

Open a signal overview to see up to 30 days of measured availability. The daily bars represent rolling 24-hour intervals: green indicates no recorded downtime in the measured portion, red indicates downtime, and gray indicates no coverage. Time before monitoring starts or outside retained history is excluded. See [Signals](signal.md#signal-overview-and-history) for the overview and [Operations](../administration/operations.md) for delivery retry policy.

## Resource tables

Echo filters and sorts the authorized list on the server before rendering a page of signals, groups, memberships, users, linked identities, pending sign-ins, receivers, linked signals, secrets or API tokens. The page number and filters are part of the URL. Clearing a filter or changing the page size returns to the first page. When records disappear, Echo shows the last available page.

Choose 10, 25, 50 or 100 rows per page. Echo starts with 25 and remembers the selection in a browser cookie. Controls appear when more than ten rows match. Without JavaScript, use **Previous page** and **Next page**. Execution and metric tables page through the selected window without changing chart data. History and delivery activity use their own server-side cursors.

On **Users**, select **New user** to create a local account when local login is enabled. The **Authentication** section below the list shows the sign-in method and local login policy. Linked identities and pending sign-ins have independent page controls.
