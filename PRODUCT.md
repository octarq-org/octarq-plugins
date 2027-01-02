# Product — Octarq Plugins

Octarq Plugins provides the official feature plugins (`dns`, `links`, `llmgateway`, `mail`, `twofa`, `pt`) and framework reference plugins (`maillink`, `notes`, `_template`) for [Octarq](https://github.com/octarq-org/octarq) and Octarq Pro. Each plugin pairs an independent Go module (built with `GOWORK=off` against a pinned `octarq/server` version) with an `@octarq/plugin-sdk` React package composed at build time without forking.

## Target Personas

1. **Workspace Owner / Admin**: Connects DNS providers, manages domain routing, creates workspace short links, configures mailboxes and SMTP senders, reviews abuse reports, and grants workspace access.
2. **Workspace Member**: Reads shared domain, link, mail, and shared 2FA TOTP views within assigned workspace permissions without changing workspace-wide credentials.
3. **Personal Account Owner**: Stores and manages personal 2FA TOTP credentials and private-tracker (`pt`) accounts inside a user-scoped personal space, and opts in to sharing selected 2FA entries with a workspace.
4. **AI Agent (MCP)**: Connects through Octarq's MCP endpoint using a workspace or personal token to list domains/links/mailboxes/mail links, compute shared 2FA codes, check tracker status, and run approved actions without exposing raw secrets.

## Official Plugin User Stories & End-to-End Paths

### 1. DNS & Domain Management (`dns` — `/admin/domains`)

- **Who**: Workspace Owner / Admin (manage providers, domains, records, email DNS blueprints, and DDNS tokens), Workspace Member (read domains), and AI Agent (`octarq_network__list_domains`, `octarq_network__set_dns_record`).
- **Path**:
  1. Sign in as a Workspace Owner or Admin and open `/admin/domains`.
  2. Connect a Cloudflare or DNSPod provider account in Settings, then click **Sync Cloudflare** or **Add Domain** to import zones.
  3. Toggle **Link** and **Mail** routing per domain, manage records under **DNS Records**, run **Verify DNS Setup** or **One-Click Auto-Fix**, and issue **Dynamic DNS** tokens as needed.

- **Entry criteria**: An authenticated Workspace Owner or Admin loads `/admin/domains` with the `dns` plugin mounted and active.
- **Success state**: Domains sync or save into the workspace list, routing toggles and DNS records persist on the provider, and verification reports healthy SPF, DKIM, DMARC, and link-host resolution.
- **Failure state**: When no DNS provider is connected, the empty state displays `"DNS changes run through a provider account — none is connected yet. Connect one to import or manage zones."` (zh: `"DNS 变更需要经过服务商账号 —— 当前尚未连接任何账号。先连接一个，才能导入或管理域名。"`). When verification or auto-fix fails, the UI displays `"Could not verify DNS setup. Check your network connection and try again."` (zh: `"无法校验 DNS 配置。请检查网络后重试。"`) or `"Could not apply DNS records automatically. Configure them manually or try again."` (zh: `"无法自动写入 DNS 解析记录。请手动配置或重试。"`).
- **Exit criteria**: The created or synced domain, DNS records, and DDNS tokens remain visible after reload and match provider state.
- **Evidence**: `cd dns && GOWORK=off go test ./... -race`, root `pnpm test`, `octarq-pro` `pnpm e2e:local e2e/dns-empty-state.spec.ts`, and a rendered screenshot of `/admin/domains`.

### 2. Short Links & Click Analytics (`links` — `/admin/links`, `/admin/links/abuse`)

- **Who**: Workspace Owner / Admin (create/edit/archive/delete links, manage reserved slugs, review abuse reports), Workspace Member (view links and analytics), and AI Agent (`octarq_network__list_links`, `octarq_network__create_link`, `octarq_network__get_link_analytics`).
- **Path**:
  1. Sign in to a workspace with at least one link-enabled domain and open `/admin/links`.
  2. Click **New link**, enter a destination URL, select a routing host domain, configure optional slug, password, expiry, or geo/device routing rules, and save.
  3. Inspect click metrics, QR codes, or CSV exports in `/admin/links`, and review reported links under `/admin/links/abuse`.

- **Entry criteria**: An authenticated workspace member or admin opens `/admin/links` (or an admin opens `/admin/links/abuse`) with `links` and its required `dns` dependency mounted.
- **Success state**: The short link saves, resolves on its configured host, records click analytics, and supports archive, export, and abuse-report triage.
- **Failure state**: Submitting a link without a host in multi-tenant mode shows `"Host is required: pick a link host for this short link (this instance is multi-tenant)"` (zh: `"必须选择域名：本实例为多租户，短链必须选择一个域名"`). Mutation failures show `"Action failed. Try again."` (zh: `"操作失败，请重试。"`), missing GeoIP shows `"Geo data unavailable."` (zh: `"地理数据暂不可用。"`), and failed reserved-slug saves show `"Could not save settings; retry the request"` (EN-only fallback in `links/web/pages/index.tsx`).
- **Exit criteria**: Saved links persist across reloads, redirect traffic to the target URL, and abuse reports transition cleanly between open, reviewed, and dismissed states.
- **Evidence**: `cd links && GOWORK=off go test ./... -race`, root `pnpm test`, `octarq-pro` `pnpm e2e:local e2e/links-crud.spec.ts`, and a rendered screenshot of `/admin/links`.

### 3. Domain Mailboxes & Outbound SMTP (`mail` — `/admin/mail`)

- **Who**: Workspace Owner / Admin (create mailboxes, configure inbound webhooks, SMTP senders, and suppression lists), Workspace Member (read inbox, compose, reply), and AI Agent (`octarq_network__list_mailboxes`, `octarq_network__list_emails`, `octarq_identity__get_latest_otp`).
- **Path**:
  1. Sign in to a workspace with a mail-enabled domain and open `/admin/mail`.
  2. Click **New mailbox**, choose a prefix and mail domain, and save to receive an inbound address and webhook URL.
  3. Read received messages, extract OTP codes or AI summaries, or click **Compose** to send through a configured SMTP sender.

- **Entry criteria**: An authenticated workspace user opens `/admin/mail` with `mail`, `dns`, and `links` mounted.
- **Success state**: Mailboxes save and receive inbound email, outbound mail dispatches via SMTP, and AI summaries or OTP codes render in the reading pane.
- **Failure state**: Opening mailbox creation without a mail-enabled domain shows `"No mail-enabled hosts. Configure your custom domain first."` (zh: `"没有已启用邮件的主机。请先配置你的自定义域名。"`). Submitting without required fields shows `"Prefix and domain are required"` (zh: `"前缀和域名为必填项"`), and failed AI summarization shows `"Could not generate AI summary. Try again."` (zh: `"无法生成 AI 摘要，请重试。"`).
- **Exit criteria**: Mailboxes, inbound messages, notes, drafts, and suppression entries persist across reloads without exposing raw credentials.
- **Evidence**: `cd mail && GOWORK=off go test ./... -race`, root `pnpm test`, `octarq-pro` `pnpm e2e:local e2e/mail-empty-state.spec.ts`, and a rendered screenshot of `/admin/mail`.

### 4. 2FA / TOTP Authenticator Vault (`twofa` — `/admin/personal/twofa`)

- **Who**: Personal Account Owner (create, edit, pin, import/export, reveal, delete, and share TOTP entries), Workspace Member (read live codes for workspace-shared entries), and AI Agent (`get_2fa_code`, `list_2fa_accounts`, `verify_2fa_code` for workspace-shared entries only).
- **Path**:
  1. Sign in and open `/admin/personal/twofa`.
  2. Click **Add Account**, enter a title and Base32 secret (or paste an `otpauth://totp/` URI), and save; or use **Import / Export** for batch `otpauth://` lines.
  3. Copy live 6-digit codes, pin frequent entries, reveal QR codes with audit logging, or toggle **Shared with workspace** to expose codes to workspace members and MCP agents.

- **Entry criteria**: An authenticated user opens `/admin/personal/twofa` with `twofa` and Core `VaultService` active.
- **Success state**: TOTP secrets seal in the vault, live countdown codes compute accurately every 30 seconds, and shared entries appear to workspace members and MCP tools.
- **Failure state**: Missing fields show `"Account name is required"` (zh: `"凭证名称不能为空"`) or `"Secret is required"` (zh: `"密钥种子不能为空"`). Invalid provisioning URIs show `"URI must start with otpauth://totp/"` (zh: `"链接格式错误：必须以 otpauth://totp/ 开头"`) or `"No valid otpauth:// lines found."` (zh: `"未发现有效的 otpauth:// 链接。"`), and failed sharing toggles show `"Could not update sharing."` (zh: `"共享状态更新失败。"`).
- **Exit criteria**: Added or imported accounts persist encrypted in the vault, shared flags synchronize across sessions, and unshared personal entries remain hidden from workspace MCP calls.
- **Evidence**: `cd twofa && GOWORK=off go test ./... -race`, root `pnpm test`, `octarq-pro` `pnpm e2e:local e2e/twofa-crud.spec.ts`, and a rendered screenshot of `/admin/personal/twofa`.

### 5. Private-Tracker Account Manager (`pt` — `/admin/personal/pt`)

- **Who**: Personal Account Owner (add sites, verify logins, run daily sign-in, refresh traffic statistics) and AI Agent (`pt_list_trackers`, `pt_tracker_status`, `pt_tracker_history`, `pt_signin`, `pt_refresh_stats`).
- **Path**:
  1. Sign in and open `/admin/personal/pt`.
  2. Click **Add site**, enter the site address, run **Check address**, select the site type, provide credentials or browser cookies, and save.
  3. Trigger **Sign in now**, **Refresh data**, **Sign in all**, or **Refresh all stats**, and inspect traffic and sign-in history tabs.

- **Entry criteria**: An authenticated user with a provisioned personal space opens `/admin/personal/pt` with `pt` and Core `VaultService` active.
- **Success state**: Tracker credentials seal in the vault, daily sign-ins record outcomes, and upload, download, ratio, and bonus snapshots update in the overview and history tables.
- **Failure state**: Missing site type shows `"Choose the site type."` (zh: `"请选择站点类型。"`), and list-load failures show `"The accounts could not be loaded."` (zh: `"无法加载账号列表。"`). Site detection issues show `"The site shows an anti-bot challenge. Save the site, then paste a cookie."` (zh: `"站点有反爬挑战。请先保存站点，再粘贴 Cookie。"`) or `"The site did not answer. Check the address and the network."` (zh: `"站点没有响应。请检查地址和网络。"`). Unsupported sign-in shows `"This site has no public sign-in endpoint."` (zh: `"该站点没有公开的签到接口。"`), and disabled scheduling shows `"The scheduler is unavailable on this instance."` (zh: `"当前实例未启用定时任务。"`).
- **Exit criteria**: Tracker sites, encrypted cookies, and sign-in/traffic snapshots persist across reloads, and deleting a site destroys its saved credentials and history.
- **Evidence**: `cd pt && GOWORK=off go test ./... -race`, root `pnpm test`, `octarq-pro` `pnpm e2e:local e2e/pt-crud.spec.ts`, and a rendered screenshot of `/admin/personal/pt`.

### 6. Model Gateway & Pricing (`llmgateway` — `/settings/gateway`)

- **Who**: Workspace Owner / Admin (connect model providers, configure protocol endpoints, set defaults, test connectivity, inspect read-only `models.dev` prices), Workspace Member / Coding Agent (call `/v1/chat/completions`, `/v1/responses`, `/v1/messages`, `/v1beta/models/{model}:generateContent`, `/v1/opencode/config` with a workspace token or virtual key).
- **Path**:
  1. Sign in as a Workspace Owner or Admin and open `/settings/gateway`.
  2. Click **Add provider**, pick a backend preset (`openai`, `anthropic`, `gemini`, `deepseek`, `openrouter`, `groq`, `ollama`, or `custom`), enter a routing slug and API key, review protocol URLs, load models, and save.
  3. Click **Test** or **Make default**, inspect the read-only **Model prices** table, and point coding agents at the displayed `/v1` and `/v1beta` endpoints using bare model names or `<slug>/<model>` prefixes.

- **Entry criteria**: An authenticated Workspace Owner or Admin loads `/settings/gateway` with `llmgateway` mounted and active.
- **Success state**: Provider credentials seal in `VaultService`, native streaming passthrough serves configured protocols (with Chat translation fallback when only `Chat URL` is set), virtual keys enforce pre-flight `SpendLedger.AuthorizeTurn` and post-stream spend recording, and `contracts.ServiceModelPricing` answers billable rates.
- **Failure state**: When no provider is configured, the empty state displays `"No provider yet. Add one to start."` (zh: `"还没有提供商。添加一个即可开始。"`). Model discovery failures show `"The provider did not list its models. Check the preset, endpoint URLs, and API key."` (zh: `"提供商没有返回模型列表。请检查后端预设、接口地址和 API 密钥。"`), and initial load errors render the SDK `LoadFailure` card with retry recovery.
- **Exit criteria**: Providers, slugs, protocol URLs, and default selection persist across reloads without exposing raw keys, and agent requests route strictly within the caller's workspace.
- **Evidence**: `cd llmgateway && GOWORK=off go test ./... -race`, root `pnpm check-types && pnpm lint:ui && pnpm test`.

### 7. Framework Reference Plugins (`maillink`, `notes`, `_template`)

- **Who**: Workspace Owner / Admin, AI Agent (`list_email_links` in `maillink`; ontology MCP tools for `notes`), and Community Plugin Authors (`_template`).
- **Path**:
  1. `maillink` (`/admin/maillink`): Subscribes to inbound email via `OnEmail` (`mail.inbound` event), shortens the first detected URL through `links.create` (`linkscontract.ServiceCreate`), stores `MailLink` records, and exposes `list_email_links` over MCP.
  2. `notes` (`/admin/data/notes`): Declares a `Note` entity (`title`, `body`, `pinned`) against the `ontology` seam (`Requires: []string{"ontology"}`), automatically serving `/api/data/notes`, `/admin/data/notes`, menu items, and MCP tools.
  3. `_template` (`/admin/myplugin`): Provides a starter `plugin.Plugin` (`GET /api/myplugin/ping`) and `UIPlugin` layout for custom build-time composition.

- **Entry criteria**: Each reference plugin builds independently with `GOWORK=off` and mounts into a host satisfying its declared `Requires` seams (`links` for `maillink`, `ontology` for `notes`).
- **Success state**: `maillink` auto-creates short links on inbound emails and lists them at `/admin/maillink`; `notes` serves full CRUD at `/admin/data/notes`; `_template` renders its ping card at `/admin/myplugin`.
- **Failure state**: On empty inboxes, `maillink` renders `"No links yet. They appear here when an email containing a URL arrives."` (zh: `"还没有短链。当收到含 URL 的邮件时会出现在这里。"`), and request failures render SDK `TableError` `"Failed to load data"` (zh: `"数据加载失败"`; `maillink/web/i18n.ts` has no plugin-specific error keys). When `notes` is undeclared or unreadable, `ontology` renders `"This page is not available."` / `"The entity is not declared, or you cannot read it."` (zh: `"此页面不可用。"` / `"该实体未声明，或你无权读取。"`), and failed saves render `"The record was not saved."` (zh: `"记录未保存。"`). On gated states, `_template` renders the SDK `LoadFailure` card with `"This is a Pro feature."` / `"这是 Pro 功能。"`, `"Access denied"` / `"无权访问"`, and `"Not part of this build"` / `"此版本未包含"`, while `maillink` backend validation rejects missing host SPI with `"maillink: host SPI is required"` (`[backend-only EN]`).
- **Exit criteria**: Disabling or unmounting any reference plugin removes its menu and route surface cleanly without breaking host startup.
- **Evidence**: `cd maillink && GOWORK=off go build ./... && GOWORK=off go test ./... -race`, `cd notes && GOWORK=off go build ./... && GOWORK=off go test ./... -race`, `cd _template && GOWORK=off go build ./...`, and root `pnpm check-types && pnpm test`.

### 8. WebAuthn Passkeys (`passkey` — `/admin/personal/passkeys`)

- **Who**: Personal Account Owner (register, list, and delete personal WebAuthn passkeys, and sign in from the login page with a passkey).
- **Path**:
  1. Sign in and open `/admin/personal/passkeys`.
  2. Enter a passkey name (1 to 80 characters), click **Add passkey**, and complete the browser WebAuthn registration prompt.
  3. On the login page, click **Sign in with passkey** to sign in without a password (or advance to TOTP verification when two-factor authentication is enabled).
  4. Delete a passkey from `/admin/personal/passkeys` after confirming in the confirmation dialog.

- **Entry criteria**: An authenticated user opens `/admin/personal/passkeys` (or an unauthenticated user opens the login page) with `passkey` mounted and `ctx.Cache` / `ctx.LoginVerified` wired.
- **Success state**: Registered passkeys persist under the user account, discoverable sign-in updates sign count and last-used time and issues a session or TOTP challenge cookie via Core `LoginVerified`, and deleted passkeys disappear immediately.
- **Failure state**: Failed passkey sign-in displays `"Passkey sign-in failed. Try again."` (zh: `"通行密钥登录失败，请重试。"`), invalid passkey names display `"Enter a passkey name between 1 and 80 characters."` (zh: `"请输入 1 到 80 个字符的名称。"`), duplicate credentials display `"This passkey is already registered."` (zh: `"此通行密钥已经注册。"`), and unsupported browsers display `"This browser does not support passkeys."` (zh: `"当前浏览器不支持通行密钥。"`).
- **Exit criteria**: Registered passkeys remain usable across sessions until deleted, replayed challenges are rejected, and deleting another user's credential fails without mutating their data.
- **Evidence**: `cd passkey && GOWORK=off go test ./... -race`, root `pnpm check-types && pnpm lint:ui && pnpm test`.

### 9. Newsletter & Email Subscriptions (`newsletter` — `/admin/newsletter`)

- **Who**: Workspace Owner / Admin (manage lists, allowed origins, double opt-in, subscribers, bulk imports, Markdown issues, test sends, broadcasts, and delivery logs), External Visitors (subscribe via public endpoint, confirm double opt-in, and unsubscribe via RFC 8058 one-click links), and AI Agent (`newsletter_list_lists`, `newsletter_list_subscribers`, `newsletter_list_issues`, `newsletter_create_draft_issue`).
- **Path**:
  1. Sign in as a Workspace Admin and open `/admin/newsletter`.
  2. Create a newsletter list with exact `allowedOrigins` and optional double opt-in, then import existing subscribers (dry-run preview and apply) or collect signups through `POST /api/public/newsletter/{orgSlug}/{listKey}/subscribe`.
  3. Draft a Markdown issue, send a test email, confirm broadcast delivery via the confirmation dialog, and inspect per-recipient delivery status.

- **Entry criteria**: An authenticated Workspace Admin loads `/admin/newsletter` with `newsletter` and `mail` (`messaging.send.headers`) mounted and active.
- **Success state**: Lists, subscribers, draft issues, and per-recipient delivery rows persist across reloads, public subscriptions follow non-enumerating double opt-in or direct opt-in, and RFC 8058 unsubscribe links mark subscribers unsubscribed without exposing tokens in admin JSON or MCP output.
- **Failure state**: When no lists exist, the empty state displays `"No newsletter lists yet. Create one to start collecting subscribers."` (zh: `"还没有通讯列表。创建一个以开始收集订阅者。"`). Empty subscriber and issue views display `"No subscribers found."` (zh: `"未找到订阅者。"`) and `"No issues yet. Draft one to send to your subscribers."` (zh: `"还没有期刊。先创建一份草稿。"`). List load errors display `"Could not load newsletter lists."` (zh: `"无法加载通讯列表。"`), invalid list keys display `"Enter a valid list key (lowercase letters, numbers, hyphens, underscores)."` (zh: `"请输入有效的列表标识（小写字母、数字、短横线、下划线）。"`), and missing mail sender returns `"Mail sending is not configured in this workspace."` (zh: `"当前工作区未配置邮件发送服务。"`).
- **Exit criteria**: Subscribers and issues persist scoped to `owner_id`, duplicate sends and edits to sent issues are rejected, and unsubscribe tokens remain omitted from admin and MCP responses.
- **Evidence**: `cd newsletter && GOWORK=off go test ./... -race`, root `pnpm check-types && pnpm lint:ui && pnpm test`.

## Acceptance Anchor Policy

Plugin routes follow the four route gate states specified in `octarq/packages/plugin-sdk/SPEC.md` (D-02): `unlicensed`, `denied`, `unavailable`, and `disabled`. Every plugin page must handle those gate states through `@octarq/plugin-sdk` primitives rather than rendering raw transport errors or blank screens.

The host shell renders canonical gate titles for `disabled` (`"Plugin disabled"` / `"插件已停用"`), `unavailable` (`"Not part of this build"` / `"此版本未包含"`), and `denied` (`"Access denied"` / `"无权访问"`), tracked in `octarq-org/octarq#993` and `octarq-org/octarq-pro#903`.

## Merge Enforcement

`octarq` blocks merges that fail `CI` or `Acceptance guard` through its active ruleset. `octarq-plugins` blocks merges through its active ruleset on `main`, which requires its status checks and an up-to-date branch. `octarq-pro` runs the same `CI` and `Acceptance guard` checks, but GitHub does not offer rulesets for this private repository on the current plan. The Owner reviews the checks and merges by hand; this is the recorded Owner decision from 2026-12-30. The three repositories keep the same `scripts/acceptance-guard.mjs` and `docs/ACCEPTANCE-GUARD.md` bytes.
