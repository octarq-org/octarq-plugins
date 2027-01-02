---
title: Newsletter
description: Manage email newsletter lists, double opt-in subscriptions, RFC 8058 one-click unsubscribe, and Markdown issue broadcasts.
category: operations
order: 25
routes:
  - /newsletter
---

Octarq Newsletter lets your workspace collect subscribers from external websites, manage double opt-in confirmations and one-click unsubscribes, import existing audiences, and send Markdown-authored email issues through your configured [Mail](/help/mailboxes) sender.

:::note
Sending confirmation emails, test emails, and broadcast issues requires an active outbound mail sender configured under **Operations → Messaging → Mail**. If no mail sender is configured, newsletter dispatches fail closed with HTTP `503 Service Unavailable`.
:::

## Create a Newsletter List

1. Go to **Operations → Messaging → Newsletter** (or press `⌘K` / `Ctrl+K` and search "Newsletter").
2. Click **New List**.
3. Enter a **List Key** (lowercase letters, numbers, hyphens, or underscores, such as `product-updates`), a display **Name**, and an optional **Description**, **From Name**, and **Reply-To** address.
4. Add exact **Allowed Origins** (such as `https://blog.example.com`) for any website that will submit subscriptions to this list. Wildcards like `*` are rejected.
5. Keep **Double Opt-In** enabled to require email confirmation before a subscriber becomes active.
6. Click **Create List**.

## Embed a Public Subscribe Form

Public subscription requests are accepted at:

```text
POST /api/public/newsletter/{orgSlug}/{listKey}/subscribe
```

Send a JSON body with `email` and optional `source` and `referer` fields:

```json
{
  "email": "reader@example.com",
  "source": "footer-form"
}
```

Security and anti-abuse protections apply automatically:

- **Exact-origin CORS**: Browser requests must come from an exact origin listed in **Allowed Origins**. Unlisted origins receive `403 Forbidden`.
- **Rate limits**: Requests are limited to 10 per minute per client IP and 3 per minute per email address per list.
- **Body limit**: Payloads larger than 8 KiB are rejected with `413 Payload Too Large`.
- **Non-enumerating responses**: Active double opt-in lists always return `202 Accepted` with the same confirmation message so callers cannot probe whether an address is already subscribed.

## Double Opt-In and Unsubscribe

- **Confirmation link**: When double opt-in is enabled, subscribers receive a confirmation email containing a single-use link valid for 24 hours. Opening the link activates the subscription immediately.
- **One-click unsubscribe (RFC 8058)**: Every broadcast issue includes a unique unsubscribe link. Subscribers can unsubscribe in a browser (`GET`) or via mail-client one-click unsubscribe (`POST`). Both endpoints set `Cache-Control: no-store` and `Referrer-Policy: no-referrer`.

## Import Subscribers

To migrate an existing audience into a list:

1. Open the list and switch to the **Subscribers** tab.
2. Click **Import Subscribers** and paste up to 1,000 email addresses per batch.
3. Run a **Dry Run** first to preview how many addresses will be inserted, skipped as duplicates, or flagged as invalid.
4. Confirm the import. Imported addresses are added directly as `subscribed` with unique unsubscribe tokens.

## Author and Send Issues

1. Open a list and switch to the **Issues** tab.
2. Click **New Issue**, enter a **Subject**, and write the body in **Markdown** (headings, paragraphs, bold, italic, lists, links, and code blocks). Raw HTML is escaped and unsafe URL schemes are stripped automatically.
3. Click **Send Test** to deliver a preview to your own inbox before broadcasting.
4. Click **Send Issue** to broadcast to all `subscribed` members. Octarq claims the draft atomically to prevent duplicate sends and records per-recipient results under **Deliveries**.

## Related Guides

- [Mailboxes](/help/mailboxes)
- [DNS Management](/help/dns)
- [API Tokens](/help/api-tokens)
