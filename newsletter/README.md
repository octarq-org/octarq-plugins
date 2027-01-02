# octarq-plugin-newsletter

An open-source **Email Newsletter & Subscriber Broadcast plugin** for [Octarq](https://github.com/octarq-org/octarq).

It provides multi-tenant newsletter lists, fail-closed public subscription forms with exact-origin CORS and double opt-in, RFC 8058 one-click unsubscribe, bulk subscriber import, safe Markdown issue authoring, per-recipient delivery tracking, and org-scoped MCP tools.

---

## Features

- **Newsletter Lists & Exact-Origin CORS**: Multi-tenant lists with strict `allowed_origins` enforcement (no wildcards, CRLF-safe) and sliding-window rate limits.
- **Double Opt-In & Non-Enumerating Subscribe**: High-entropy SHA-256 hashed confirmation tokens with 24-hour expiry and non-enumerating public responses.
- **RFC 8058 One-Click Unsubscribe**: Supports both `GET` browser links and `POST` one-click unsubscribe requests with `Cache-Control: no-store` and `Referrer-Policy: no-referrer`.
- **Markdown Issue Authoring & Broadcasts**: Safe Markdown-to-HTML rendering (escapes raw HTML, blocks unsafe URL schemes), test email sending, atomic `draft -> sending` claim, and per-recipient delivery logs.
- **Agent-Native MCP Tools**: Exposes `newsletter_list_lists`, `newsletter_list_subscribers`, `newsletter_list_issues`, and `newsletter_create_draft_issue` with strict `org_id` isolation.
- **Messaging Seam**: Dispatches emails through `plugin.ServiceMessagingSendWithHeaders` (`mail` plugin) with RFC 8058 `List-Unsubscribe` and `List-Unsubscribe-Post` headers on issue sends, and fails closed with HTTP `503` when unavailable.

---

## Architecture & Documentation

Following the Octarq Three-Tier Documentation Architecture:
- **Tier 1: User / Admin Help Docs**: Bilingual guides in [`docs/newsletter.md`](docs/newsletter.md) and [`docs/newsletter.zh.md`](docs/newsletter.zh.md) embedded directly into the Go binary (`plugin.HelpDocsFS`).
- **Tier 2: Engineering Specification**: Technical specification in [`SPEC.md`](SPEC.md) documenting database schemas, fail-closed guards, and API contracts (unembedded).
- **Tier 3: Executable Go Backend & Tests**: Real SQLite and `httptest` coverage across public flows, admin CRUD, cross-org isolation, and MCP tools.

---

## License

[MIT](LICENSE).
