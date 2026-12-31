---
title: Model gateway
description: Connect model providers, route protocols natively, and inspect model prices.
category: settings
order: 70
routes:
  - /settings/gateway
---

The model gateway connects a workspace to one or more upstream model providers. AI features and coding agents call the gateway instead of holding provider keys.

A workspace with no provider has no AI. The platform never falls back to instance credentials.

## Add a provider

Open **Settings › Model Gateway** and select **Add provider**.

1. Enter a name that your team recognizes.
2. Choose a backend preset (`openai`, `anthropic`, `gemini`, `deepseek`, `openrouter`, `groq`, `ollama`, or `custom`).
3. Optional: set a routing slug (for example, `deepseek` or `claude`). The gateway generates one from the name if left empty.
4. Enter the API key. Local backends such as Ollama need no key.
5. Review or override the protocol endpoint URLs (`Chat URL`, `Responses URL`, `Anthropic URL`, `Gemini URL`). Built-in presets fill their default endpoints when all URL fields are empty; `custom` requires at least one explicit URL.
6. Optional: add extra upstream HTTP headers as a JSON object (`Headers JSON`).
7. Load the model list from the provider, pick a default model and optional cheap model, and select **Save**.

The first provider in a workspace becomes the default provider.

## Route across multiple providers

A workspace can connect multiple providers at once and route per request:

- **Default provider**: Requests with a bare model name (`gpt-4o`) use the workspace default provider.
- **Slug prefix (`provider/model`)**: Prefix the model name with a provider slug (for example, `deepseek/deepseek-chat` or `anthropic/claude-sonnet-4-6`). The gateway resolves the slug within the caller's workspace, strips the prefix, and forwards the upstream model name.
- **Explicit selector**: Pass `?provider=<id>` on any agent route to target a specific provider row directly.

For Gemini routes, prefix the model segment as `/v1beta/models/<slug>/<model>:generateContent` or `:streamGenerateContent?alt=sse`.

## Native passthrough and translation fallback

Each agent protocol runs on a native streaming passthrough fast path when the resolved provider has a matching protocol URL configured:

- `POST /v1/chat/completions` → `Chat URL`
- `POST /v1/responses` → `Responses URL` (falls back to Chat translation if only `Chat URL` is set)
- `POST /v1/messages` → `Anthropic URL` (falls back to Chat translation if only `Chat URL` is set)
- `POST /v1beta/models/{model}:generateContent` and `:streamGenerateContent` → `Gemini URL` (falls back to Chat translation if only `Chat URL` is set)

Native passthrough streams bytes directly without buffering or mutating vendor-specific fields such as `thinking`, `reasoning`, `cache_control`, or `thinkingConfig`. If a provider has neither a matching native URL nor a `Chat URL`, the gateway fails closed with HTTP 400.

## Test and manage providers

Select **Test** beside a provider to send a short health check request.

- **OK**: The key, endpoint, and model work together.
- **Error**: The upstream error message shows the cause.

Select **Make default** to switch the workspace default provider. Assign another default before deleting the current default provider.

## Model prices

**Model prices** lists the read-only token rates per one million tokens from the `models.dev` dataset (`https://models.dev/api.json`).

- The gateway refreshes the dataset every 24 hours and uses an embedded seed when offline.
- Prices are scoped per provider. Reasoning tokens bill at the output rate.
- Models without a published token price are refused when billing is active.

## Virtual keys and spend metering

Agent endpoints accept both workspace tokens and virtual keys (`sk-octarq-...`) via `Authorization: Bearer`, `x-api-key`, `x-goog-api-key`, or `?key=`.

- Virtual keys are checked against the spend ledger before any upstream call. Paused accounts or exhausted budgets return HTTP 402; disallowed models return HTTP 403.
- Virtual key credentials are stripped before forwarding upstream; the provider receives only the workspace's sealed API key.
- After a 2xx response completes, the gateway records normalized token usage (input, output, cache read, cache write, reasoning) from the response body or SSE stream.

## Coding agents

### OpenAI-compatible agents (Cline, aider, OpenAI SDK)

1. Set **Base URL** to `<workspace address>/v1`.
2. Set **API key** to a workspace token or virtual key.
3. Let the agent query `GET /v1/models` and send turns to `POST /v1/chat/completions`.

### Codex

Codex uses the OpenAI Responses API at `/v1/responses`. Edit `~/.codex/config.toml`:

```toml
model = "<model or slug/model>"
model_provider = "octarq"

[model_providers.octarq]
name = "octarq"
base_url = "<workspace address>/v1"
env_key = "OCTARQ_TOKEN"
wire_api = "responses"
```

Export `OCTARQ_TOKEN` before starting Codex.

### Claude Code

Claude Code uses the Anthropic Messages API at `/v1/messages`. Set:

1. `ANTHROPIC_BASE_URL`: `<workspace address>`
2. `ANTHROPIC_AUTH_TOKEN`: a workspace token or virtual key
3. `ANTHROPIC_MODEL`: a model or `<slug>/<model>` served by the workspace

### opencode

Run `opencode auth login <workspace address>` (or export `OCTARQ_TOKEN` first). opencode reads `/.well-known/opencode` and loads `/v1/opencode/config` automatically. Run `opencode reload` after adding new models.

### Gemini CLI

Add `{ "security": { "auth": { "selectedType": "gemini-api-key" } } }` to `~/.gemini/settings.json`, then set:

1. `GOOGLE_GEMINI_BASE_URL`: `<workspace address>`
2. `GEMINI_API_KEY`: a workspace token or virtual key

Test with `gemini -p "hello"`.

## Access permissions

The Model Gateway settings page requires the workspace admin role. Members cannot view or modify provider credentials.
