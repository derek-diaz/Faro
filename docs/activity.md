# Explore DNS activity

[All guides](README.md) · Related: [Devices](devices.md) · [Fix a broken site](fix-a-site.md)

Use **Overview** to check Faro and **Activity** to investigate requests.

## Check your network

1. Open **Overview**.
2. Select **DNS requests**, **Blocked** or **Active devices** to open today’s matching activity or devices.
3. Expand **DNS providers** to check upstream status, response times and cache performance.
4. Select a domain or device to inspect it.

![Dashboard with example data](screenshots/dashboard.svg)

## Find a request

1. Open **Activity**.
2. Choose a time range above the timeline.
3. Enter a domain, device, or event in the search box and choose **Search**.
4. Select **Blocked**, **Cache**, **Upstream**, or another filter.
5. Select a domain in the table to inspect its current decision and recent requests.
6. Clear the search and return to **All** for the wider view.

On a phone, the chart collapses after a search or filter so you can see the results sooner. Use **Show chart** to expand it. After opening a device from a result, use your browser’s Back button to restore your search, filter, time range and page.

## Review a rule from Activity

1. Select **Allow** or **Block** beside the request. Opening the review makes no changes.
2. Check the current protection and policy. The device may have changed protections since the request. If Faro cannot verify the device, choose a protection explicitly.
3. Open **View affected devices** to check the known devices sharing this protection. An exact-domain change affects them all. Home also covers future devices without another assignment.
4. To troubleshoot a blocked domain on a standalone server, choose **Test for 10 minutes** when available. You can [undo the test from Overview](fix-a-site.md).
5. To make a permanent change, review any conflicting rule before confirming. **Replace and allow** or **Replace and block** removes the conflicting permanent rule. An active temporary exception must end before you can block the domain.
6. Check the reported current policy and retry the lookup. Earlier requests keep their original results.

The domain details panel has separate **Allow in Home** and **Block in Home** actions. Those explicitly review the default protection.

![Activity with example data](screenshots/activity.svg)

## Read the results

| Result | Meaning |
| --- | --- |
| Allowed | Faro did not block the request. This does not prove the website loaded. |
| Blocked | Faro applied a blocking decision. Inspect the domain for the reason. |
| Cache | Faro answered using a cached response. |
| Upstream | The request went to an upstream DNS service. |
| A / AAAA | A lookup for an IPv4 / IPv6 address. |
| System | A Faro event rather than an ordinary DNS request. |

Historical requests describe what happened at the time. The inspector's current decision describes the rules now. They may differ after protection changes.

Observed upstream requests keep their original result even when rules change before history is saved. New raw logs record when each response reaches Faro's logger, so a delayed history import preserves that time. Older logs without timestamps use their import time. Local and cache classifications still depend on inferred rule provenance; the raw DNS log does not include the full response.

DNS activity shows name lookups, not page contents, full browsing URLs, or proof that a device connected to a service. Only requests sent through Faro appear. Totals and the timeline can briefly lag the newest rows while refreshing.

**You are done when:** you can identify the device, result, and source of the request. If blocking broke a site, use [Fix a broken site](fix-a-site.md).

## Search across Faro

1. Choose **Search Faro** in the top bar.
2. Enter a device, domain, event, rule, local DNS record, or blocklist name.
3. Select a result to open it. Close the search panel to return to your page.

This searches more than the Activity table. Use Activity's own filters when you want requests from a specific period.

## Review network updates

1. Choose the notification bell in the top bar to open **Network updates**.
2. Review **Needs attention** and **Recent changes**.
3. Open an item's available action to investigate, or dismiss it after reviewing it.

Dismissing a notice does not fix its underlying cause. Check the relevant page after making a change.
