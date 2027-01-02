# Newsletter Plugin Technical Specification

## Overview

`github.com/octarq-org/octarq-plugins/newsletter` (frontend package `@octarq/plugin-newsletter`) provides standard email newsletter lists, subscriber lifecycle management (double opt-in, RFC 8058 one-click unsubscribe, bulk import), Markdown issue authoring, test sending, and per-recipient delivery tracking for Octarq and Octarq Pro.

It adheres strictly to the Octarq Trinity Law (Web UI + OpenAPI REST + MCP tools with `org_id` isolation), Pre-v1.0 Fail-Closed rules, and zero-comment source code discipline.

## Database Schema

All 4 tables are prefixed with `newsletter_`, carry `owner_id` tenant isolation, have no cross-module physical foreign keys, and must be compatible with both SQLite and PostgreSQL (never use integer literals for boolean columns).

### 1. `newsletter_lists`

| Column | Type | Constraints / Notes |
| --- | --- | --- |
| `id` | `uint` | PK autoIncrement |
| `owner_id` | `uint` | NOT NULL, uniqueIndex(`idx_nl_lists_owner_key`, priority 1) |
| `list_key` | `string(64)` | NOT NULL, `^[a-z0-9][a-z0-9_-]{0,63}$`, uniqueIndex(`idx_nl_lists_owner_key`, priority 2) |
| `name` | `string(128)` | NOT NULL |
| `description` | `string(512)` | NOT NULL default `''` |
| `from_name` | `string(128)` | NOT NULL default `''` |
| `reply_to` | `string(320)` | NOT NULL default `''` |
| `allowed_origins` | `text` | JSON string array of exact origins (`http(s)://host[:port]`, no wildcards) |
| `double_opt_in` | `bool` | NOT NULL default `true` |
| `status` | `string(16)` | NOT NULL default `'active'`, enum: `active`, `inactive` |
| `created_at` | `time.Time` | NOT NULL |
| `updated_at` | `time.Time` | NOT NULL |

### 2. `newsletter_subscribers`

| Column | Type | Constraints / Notes |
| --- | --- | --- |
| `id` | `uint` | PK autoIncrement |
| `owner_id` | `uint` | NOT NULL, uniqueIndex(`idx_nl_subs_owner_list_email`, priority 1) |
| `list_id` | `uint` | NOT NULL, uniqueIndex(`idx_nl_subs_owner_list_email`, priority 2) |
| `email` | `string(320)` | NOT NULL, lowercased trimmed, uniqueIndex(`idx_nl_subs_owner_list_email`, priority 3) |
| `status` | `string(16)` | NOT NULL, enum: `pending`, `subscribed`, `unsubscribed`, `bounced` |
| `source` | `string(128)` | NOT NULL default `''` |
| `referer` | `string(1024)` | NOT NULL default `''` |
| `confirm_token_hash` | `string(64)` | SHA-256 hex digest of confirm token, `json:"-"`, indexed |
| `confirm_expires_at` | `*time.Time` | Optional expiry (24h from creation) |
| `unsub_token` | `string(64)` | High-entropy random token (32 bytes base64url) for RFC 8058 unsubscribe link, `json:"-"`, uniqueIndex |
| `subscribed_at` | `*time.Time` | Set when confirmed or subscribed directly |
| `unsubscribed_at` | `*time.Time` | Set on unsubscribe |
| `created_at` | `time.Time` | NOT NULL |
| `updated_at` | `time.Time` | NOT NULL |

### 3. `newsletter_issues`

| Column | Type | Constraints / Notes |
| --- | --- | --- |
| `id` | `uint` | PK autoIncrement |
| `owner_id` | `uint` | NOT NULL, index(`idx_nl_issues_owner_list`, priority 1) |
| `list_id` | `uint` | NOT NULL, index(`idx_nl_issues_owner_list`, priority 2) |
| `subject` | `string(200)` | NOT NULL |
| `body_markdown` | `text` | NOT NULL |
| `body_html` | `text` | NOT NULL (rendered safely from Markdown with raw HTML escaped/stripped) |
| `status` | `string(16)` | NOT NULL default `'draft'`, enum: `draft`, `sending`, `sent`, `failed` |
| `total_count` | `int` | NOT NULL default `0` |
| `sent_count` | `int` | NOT NULL default `0` |
| `failed_count` | `int` | NOT NULL default `0` |
| `sent_at` | `*time.Time` | Set when send completes |
| `created_at` | `time.Time` | NOT NULL |
| `updated_at` | `time.Time` | NOT NULL |

### 4. `newsletter_deliveries`

| Column | Type | Constraints / Notes |
| --- | --- | --- |
| `id` | `uint` | PK autoIncrement |
| `owner_id` | `uint` | NOT NULL, uniqueIndex(`idx_nl_deliv_owner_issue_sub`, priority 1) |
| `issue_id` | `uint` | NOT NULL, uniqueIndex(`idx_nl_deliv_owner_issue_sub`, priority 2) |
| `subscriber_id` | `uint` | NOT NULL, uniqueIndex(`idx_nl_deliv_owner_issue_sub`, priority 3) |
| `email` | `string(320)` | NOT NULL |
| `status` | `string(16)` | NOT NULL, enum: `pending`, `sent`, `failed`, `skipped` |
| `error` | `string(512)` | NOT NULL default `''` |
| `sent_at` | `*time.Time` | Set on successful send |
| `created_at` | `time.Time` | NOT NULL |
| `updated_at` | `time.Time` | NOT NULL |

## Plugin Registration & Dependencies

- `Name()` returns `"newsletter"`.
- `UnscopedPrefixes()` returns `[]string{"/api/public/newsletter/"}`.
- `Describe()`: `Title: "Newsletter"`, `Category: plugin.CategoryMessaging`, `Tags: []string{"newsletter", "subscriptions", "broadcast"}`, `Requires: []string{"mail"}`.
- `Menus()`: `{ID: "newsletter", Label: "Newsletter", Path: "/newsletter", Icon: "send", Category: "Growth & Audience", Area: "operations", Order: 20, RequiredRole: "admin"}`.
- `HelpDocsFS()`: `//go:embed docs` containing `docs/newsletter.md` and `docs/newsletter.zh.md`. Never embed `SPEC.md`.
- Messaging lookup: `plugin.LookupAs[plugin.MessagingHeaderSender](ctx, plugin.ServiceMessagingSendWithHeaders)`. If unavailable during confirm-email dispatch, test send, or issue send, fail closed with HTTP `503 Service Unavailable`. Issue sends attach `List-Unsubscribe: <unsubURL>` and `List-Unsubscribe-Post: List-Unsubscribe=One-Click`.

## Public Endpoints (Unscoped, Strict Fail-Closed)

1. `OPTIONS /api/public/newsletter/{orgSlug}/{listKey}/subscribe`
   - Looks up active org by slug and active list by `(owner_id, list_key)`. Returns `404` if missing or inactive.
   - Requires non-empty `Origin` matching an exact entry in `list.allowed_origins` (case-insensitive, trailing `/` trimmed, no wildcards). Returns `403` otherwise without echoing `Access-Control-Allow-Origin`.
   - Sets CORS headers (`Access-Control-Allow-Origin`, `Vary: Origin`, `Access-Control-Allow-Methods: POST, OPTIONS`, `Access-Control-Allow-Headers: Content-Type`, `Access-Control-Max-Age: 600`) and returns `204`.

2. `POST /api/public/newsletter/{orgSlug}/{listKey}/subscribe`
   - If `Origin` header is present, enforces exact match against `list.allowed_origins` (else `403`).
   - Enforces `8 KiB` body limit (`413` if exceeded).
   - JSON body: `{ "email": "user@example.com", "referer"?: "https://...", "source"?: "footer" }`.
   - Validates email (`422` if invalid).
   - Sliding-window rate limit per client IP (`10/min`) and per `(orgID, listKey, email)` (`3/min`); returns `429` when exceeded.
   - Respects `p.host.TrustProxy()` for `X-Forwarded-For` parsing.
   - **Non-enumerating copy (ASD-STE100)**: Always returns HTTP `202` with `{ "message": "Check your email to confirm your subscription." }` for active lists regardless of whether the email already exists or is unsubscribed (never disclose existence!).
   - If `list.double_opt_in` is `true`:
     - If messaging sender is unavailable, returns `503` (never silently accepts a double-opt-in subscription that cannot send confirmation!).
     - Creates or updates subscriber to `pending` (if not already `subscribed`) with a fresh 32-byte confirm token (only SHA-256 hash stored, 24h TTL) and sends confirmation link `{baseURL}/api/public/newsletter/confirm?token={rawToken}` where `baseURL` is resolved strictly from host/org (fail closed if unavailable).
     - If already `subscribed`, returns `202` with the same message without downgrading status or leaking existence.
   - If `list.double_opt_in` is `false`:
     - Creates or reactivates subscriber directly as `subscribed` with `subscribed_at = now` and returns `202` with `{ "message": "You are subscribed." }`.

3. `GET /api/public/newsletter/confirm?token=...`
   - Hashes `token` with SHA-256 and looks up matching subscriber where `status = 'pending'` and `confirm_expires_at > now`.
   - If missing or expired, renders clean HTML error (`404`, `"This confirmation link is invalid or expired."`) with `Cache-Control: no-store` and `Referrer-Policy: no-referrer`.
   - Atomically sets `status = 'subscribed'`, `subscribed_at = now`, clears `confirm_token_hash` and `confirm_expires_at`.
   - Renders minimal clean HTML confirmation page (`200`, `"Your subscription is confirmed."`).

4. `GET /api/public/newsletter/unsubscribe?token=...` and `POST /api/public/newsletter/unsubscribe?token=...`
   - Supports RFC 8058 One-Click (`POST` with `List-Unsubscribe=One-Click` form body or query token).
   - Looks up subscriber by `unsub_token` (`404` if missing).
   - Sets `status = 'unsubscribed'`, `unsubscribed_at = now`, clears confirm token fields.
   - Sets `Cache-Control: no-store` and `Referrer-Policy: no-referrer`.
   - `GET` returns minimal clean HTML (`200`, `"You are unsubscribed."`); `POST` returns JSON `{ "unsubscribed": true }` (`200`).

## Admin OpenAPI Endpoints

All admin endpoints require authenticated user (`401`), active org context (`403`), and role `admin` via `p.host.Session().RequireRole(r, "admin")` (fail closed if `Session()` or `RequireRole` is nil). All queries are scoped by `owner_id = orgID`.

### DTOs (Exact JSON Contract)

```ts
export type ListStatus = "active" | "inactive";
export type SubscriberStatus = "pending" | "subscribed" | "unsubscribed" | "bounced";
export type IssueStatus = "draft" | "sending" | "sent" | "failed";
export type DeliveryStatus = "pending" | "sent" | "failed" | "skipped";

export interface NewsletterListDTO {
  id: number;
  listKey: string;
  name: string;
  description: string;
  fromName: string;
  replyTo: string;
  allowedOrigins: string[];
  doubleOptIn: boolean;
  status: ListStatus;
  subscriberCount: number;
  createdAt: string;
  updatedAt: string;
}

export interface SubscriberDTO {
  id: number;
  listId: number;
  email: string;
  status: SubscriberStatus;
  source: string;
  referer: string;
  subscribedAt?: string;
  unsubscribedAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface IssueDTO {
  id: number;
  listId: number;
  subject: string;
  bodyMarkdown: string;
  bodyHtml: string;
  status: IssueStatus;
  totalCount: number;
  sentCount: number;
  failedCount: number;
  sentAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface DeliveryDTO {
  id: number;
  issueId: number;
  subscriberId: number;
  email: string;
  status: DeliveryStatus;
  error: string;
  sentAt?: string;
  createdAt: string;
}
```

### Routes

- `GET /api/newsletter/lists` -> `{ lists: NewsletterListDTO[], total: number }`
- `POST /api/newsletter/lists` (body: `{ listKey, name, description?, fromName?, replyTo?, allowedOrigins?, doubleOptIn?, status? }`) -> `201 NewsletterListDTO` (`409` duplicate `listKey`, `422` validation error)
- `PUT /api/newsletter/lists/{id}` (body: `{ name, description?, fromName?, replyTo?, allowedOrigins?, doubleOptIn?, status }`) -> `200 NewsletterListDTO` (`404`, `422`)
- `DELETE /api/newsletter/lists/{id}` -> `200 { deleted: true }` (`404`, `409` if subscribers or issues exist)
- `GET /api/newsletter/lists/{id}/subscribers?status=&q=&limit=&offset=` -> `{ subscribers: SubscriberDTO[], total: number }` (`404` missing list, default `limit=50`, max `limit=200`)
- `POST /api/newsletter/lists/{id}/subscribers/import` (body: `{ emails: string[], source?: string, dryRun?: boolean }`) -> `{ inserted: number, skipped: number, invalid: number }` (max `1000` emails per call, imports as `subscribed` with unique `unsub_token`)
- `DELETE /api/newsletter/lists/{id}/subscribers/{subId}` -> `200 { deleted: true }` (`404`)
- `GET /api/newsletter/lists/{id}/issues?limit=&offset=` -> `{ issues: IssueDTO[], total: number }` (`404`)
- `POST /api/newsletter/lists/{id}/issues` (body: `{ subject, bodyMarkdown }`) -> `201 IssueDTO` (`404`, `422`)
- `PUT /api/newsletter/issues/{id}` (body: `{ subject, bodyMarkdown }`) -> `200 IssueDTO` (`404`, `409` if not `draft`, `422`)
- `DELETE /api/newsletter/issues/{id}` -> `200 { deleted: true }` (`404`, `409` if not `draft`)
- `POST /api/newsletter/issues/{id}/test` (body: `{ email }`) -> `200 { sent: true }` (`404`, `422`, `503` if mail sender unavailable)
- `POST /api/newsletter/issues/{id}/send` -> `200 IssueDTO` (atomic claim `draft -> sending`; `409` if not `draft`; `503` if mail sender unavailable; creates `newsletter_deliveries` rows for each `subscribed` member, appends RFC 8058 unsubscribe footer link using `unsub_token`, updates `sent_count`, `failed_count`, `total_count`, sets final status `sent` when `failed_count == 0` or `failed` when all failed, or `sent` with `failed_count` recorded for partial delivery)
- `GET /api/newsletter/issues/{id}/deliveries?limit=&offset=` -> `{ deliveries: DeliveryDTO[], total: number }` (`404`)

Note: Never expose `confirm_token_hash` or `unsub_token` in any admin JSON response or MCP response.

## MCP Tools (Org-Scoped)

All MCP tools resolve `orgID` from `plugin.OrgIDFromContext(ctx)` and fail closed if missing:
- `newsletter_list_lists` -> `[]NewsletterListDTO`
- `newsletter_list_subscribers` (input: `{ listId: uint, status?: string, limit?: int }`) -> `[]SubscriberDTO`
- `newsletter_list_issues` (input: `{ listId: uint, limit?: int }`) -> `[]IssueDTO`
- `newsletter_create_draft_issue` (input: `{ listId: uint, subject: string, bodyMarkdown: string }`) -> `IssueDTO`

## Role Gate

Every admin route enforces `p.host.Session().UserID(r) != 0` (`401`), `p.host.Session().OrgID(r) != 0` (`403`), and `p.host.Session().RequireRole(r, "admin")` (`403`), failing closed when any host dependency is missing.
