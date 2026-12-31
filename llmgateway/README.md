# llmgateway

Multi-protocol LLM gateway and pricing plugin for [Octarq](https://github.com/octarq-org/octarq).

## What it provides

- **Workspace model providers**: Per-tenant provider configuration with Vault-sealed API keys, built-in backend presets (`openai`, `anthropic`, `gemini`, `deepseek`, `openrouter`, `groq`, `ollama`, `custom`), protocol-specific endpoint URLs (`chatUrl`, `responsesUrl`, `anthropicUrl`, `geminiUrl`), custom upstream headers, and routing slugs.
- **Native streaming passthrough + fallback**: Zero-buffer streaming passthrough with immediate flush and inline SSE usage sniffing for OpenAI Chat (`/v1/chat/completions`), OpenAI Responses (`/v1/responses`), Anthropic Messages (`/v1/messages`), and Google Gemini (`/v1beta/models/{model}:generateContent` / `:streamGenerateContent`), with automatic Chat translation fallback when only a Chat endpoint is configured.
- **Tenant-scoped `provider/model` routing**: Route across multiple providers in one workspace via `<slug>/<model>` prefixes or `?provider=<id>`.
- **Virtual key billing**: Pre-flight `contracts.SpendLedger.AuthorizeTurn` enforcement and post-stream normalized token metering (`contracts.TurnSpend`).
- **Model pricing catalog**: Embedded `models.dev` dataset exposed via `contracts.ServiceModelPricing` (`llmgateway.pricing`) with 24-hour background refresh.
- **Core LLM seam**: Exposes `plugin.ServiceLLMProvider` (`llmgateway.provider`) for workspace AI features.
- **Plugin UI**: `@octarq/plugin-llmgateway` mounting `/settings/gateway`.

## Build & test

```bash
GOWORK=off go build ./...
GOWORK=off go vet ./...
GOWORK=off go test ./... -race
```

Web package checks (from repo root):

```bash
pnpm check-types
pnpm lint:ui
pnpm test
```
