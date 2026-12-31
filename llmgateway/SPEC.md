# Module Specification: LLM Gateway (`octarq-plugins/llmgateway`)

## 1. Scope & System Role

`llmgateway` is an independent Go module (`github.com/octarq-org/octarq-plugins/llmgateway`)
and React plugin package (`@octarq/plugin-llmgateway`) in `octarq-plugins`. It owns
workspace model provider configuration, multi-protocol native streaming passthrough
(fused with `magpie-lite` transport, SSE usage sniffing, and `provider/model` routing),
protocol translation fallback, and model pricing.

- **Module identifier**: `llmgateway`
- **Plugin kind**: Optional (`Core: false`, composable at build time)
- **API prefixes (`plugin.APIPrefixProvider`)**: `[]string{"/v1/", "/v1beta/", "/.well-known/"}`
- **Services provided**:
  - `plugin.ServiceLLMProvider` (`"llmgateway.provider"`) implementing `plugin.LLMGateway`
  - `contracts.ServiceModelPricing` (`"llmgateway.pricing"`) implementing `contracts.ModelPricing`
- **Services consumed**:
  - `plugin.ServiceVault` (optional secret sealing/unsealing for provider API keys)
  - `contracts.ServiceSpendLedger` (optional virtual key auth, pre-flight turn authorization, and post-turn spend recording)

## 2. Data Model

| Table | Key | Columns |
|---|---|---|
| `llm_gateway_providers` | `id` | `org_id`, `name`, `slug` (unique per `org_id` via `idx_llm_gw_org_slug`), `backend`, `vault_item_id`, `chat_url`, `responses_url`, `anthropic_url`, `gemini_url`, `headers_json`, `model`, `cheap_model`, `is_default`, timestamps |

- Every query is scoped via `tenantsql.NewTenantDB(db, orgID, tenantsql.WithTenantColumn("org_id"))`; org 0 fails closed.
- `slug` is normalized to lowercase alphanumeric characters, underscores, and hyphens; duplicate slugs within an org return `ErrInvalidProvider`.
- Provider API keys are stored in `VaultService` (`vault_item_id`) and never serialized in API responses (`hasKey` boolean is returned instead).
- Legacy `base_url` is removed (pre-v1.0 fail-closed rule). Protocol endpoints are explicit per protocol: `chat_url`, `responses_url`, `anthropic_url`, `gemini_url`.

## 3. Built-in Presets & Endpoint Resolution

`presets.go` defines built-in presets: `openai`, `anthropic`, `gemini`, `deepseek`, `openrouter`, `groq`, `ollama`, `custom`.

- On create, if a non-`custom` preset is selected and all four protocol URLs are empty, the preset fills its default protocol URLs automatically.
- `custom` has no default URLs and fails closed unless at least one protocol URL is explicitly provided.
- `headers_json`, when non-empty, must be a valid JSON object of `string -> string`.

## 4. Provider Resolution & Routing Rules

1. **Workspace LLM (`plugin.LLMGateway.Provider(ctx, orgID)`)**: Resolves the active provider (default row, or sole row if only one exists; otherwise `ErrNotConfigured`), unseals its API key, maps the preset backend to the Core `llmprovider` driver (`anthropic` → `claude`, `deepseek`/`openrouter`/`groq`/`custom` → `openai`, etc.), and builds an `llmprovider.Provider`.
2. **Gateway Request Routing (`resolveGatewayProvider`)**:
   - `?provider=<id>` selects an explicit provider row inside the caller's `orgID`.
   - Otherwise, if the requested model contains `<slug>/<model>`, `ResolveBySlug(orgID, slug)` resolves the tenant-scoped provider and strips `<slug>/` before forwarding upstream.
   - Otherwise, `ActiveProvider(orgID)` selects the workspace default (or sole) provider.
   - Cross-tenant slugs never resolve across org boundaries.

## 5. Multi-Protocol Native Passthrough & Translation Fallback

All agent routes run behind `virtualKeyMiddleware` (accepting `Authorization: Bearer`, `x-api-key`, `x-goog-api-key`, or `?key=`):

| Method | Path | Fast Path (Native) | Fallback (Translation) |
|---|---|---|---|
| GET | `/v1/models` | Provider `/models` discovery | — |
| POST | `/v1/chat/completions` | `ChatURL` native streaming passthrough | — (400 if unset) |
| POST | `/v1/responses` | `ResponsesURL` native streaming passthrough | Chat translation if `ChatURL` set; else 400 |
| POST | `/v1/messages` | `AnthropicURL` native streaming passthrough | Chat translation if `ChatURL` set; else 400 |
| POST | `/v1/messages/count_tokens` | Token estimate | — |
| POST | `/v1beta/models/{model...}` (`:generateContent`, `:streamGenerateContent`) | `GeminiURL` native streaming passthrough | Chat translation if `ChatURL` set; else 400 |
| POST | `/v1beta/models/{model...}` (`:countTokens`) | Token estimate | — |
| GET | `/v1beta/models` & `/v1beta/models/{model...}` | Provider model list | — |
| GET | `/.well-known/opencode` | Public opencode discovery | — |
| GET | `/v1/opencode/config` | Workspace opencode config | — |

### Native Transport & SSE Usage Sniffer (`proxy_native.go`, `sse_sniffer.go`)

- Dedicated tuned `*http.Client` (`ForceAttemptHTTP2: true`, `MaxIdleConns: 1024`, `MaxIdleConnsPerHost: 256`, `IdleConnTimeout: 90s`, `TLSHandshakeTimeout: 10s`, `ResponseHeaderTimeout: 0`). Never uses `http.DefaultClient`.
- 32 KiB `sync.Pool` copy buffers with immediate `http.Flusher.Flush()` per chunk.
- `rewriteTopLevelJSON` modifies only top-level `model` (when stripping `<slug>/`) and `stream_options.include_usage` (for virtual-key streaming Chat requests), preserving all nested vendor fields byte-for-byte.
- Inbound client auth headers (`Authorization`, `x-api-key`, `x-goog-api-key`) and query parameters (`key`, `provider`) are stripped before forwarding; protocol-appropriate upstream auth (`Bearer`, `x-api-key` + `anthropic-version`, `x-goog-api-key`) and `HeadersJSON` are applied.
- `sseUsageSniffer` inspects SSE `data:` lines inline with a 256 KiB line cap and `skipLine` guard, extracting normalized usage across OpenAI Chat (`prompt_tokens`, `prompt_tokens_details.cached_tokens`, `completion_tokens_details.reasoning_tokens`), DeepSeek (`prompt_cache_hit_tokens`), OpenAI Responses (`response.usage`), Anthropic (`message_start` + `message_delta`), and Gemini (`usageMetadata`).

## 6. Virtual Key Billing & Spend Metering

- Before calling upstream, virtual-key requests enforce `AllowedModels` (403 on mismatch) and `contracts.SpendLedger.AuthorizeTurn(ctx, orgID, accountID, model)` (400 unpriced, 402 paused/exhausted, 404 unknown account). Upstream is never called on refusal.
- After a 2xx response finishes streaming, `recordSpend` records normalized `contracts.TurnSpend` using `context.WithoutCancel(parent)` with a 10 s timeout so client disconnects never drop billing writes.

## 7. Model Pricing Catalog (`contracts.ModelPricing`)

- Embedded `bundled/models.json.gz` generated by `cmd/pricinggen` from `https://models.dev/api.json`.
- Refreshes every 24 h into `<os.UserCacheDir()>/octarq/models.json.gz` (`OCTARQ_PRICING_REFRESH=off` disables refresh).
- `Validate` parses the embedded catalog at boot and fails closed if corrupt.
- `Price(ctx, orgID, model)` resolves provider-scoped prices via `ProviderIDFor` (backend + endpoint host mapping), returning `contracts.ErrModelUnpriced`, `contracts.ErrModelAmbiguous`, or `contracts.ErrPricingUnavailable`.

## 8. Admin HTTP Routes

| Method | Path | Effect |
|---|---|---|
| GET | `/api/llm-gateway/providers` | List providers (default first) |
| POST | `/api/llm-gateway/providers` | Create provider (auto-fills preset URLs; first becomes default) |
| PUT | `/api/llm-gateway/providers/{id}` | Update provider (empty `apiKey` preserves stored key) |
| DELETE | `/api/llm-gateway/providers/{id}` | Delete provider |
| POST | `/api/llm-gateway/providers/{id}/default` | Set default provider atomically |
| POST | `/api/llm-gateway/providers/{id}/test` | Health check completion (15 s timeout) |
| POST | `/api/llm-gateway/models` | Discover upstream models for a saved or draft provider |
| GET | `/api/llm-gateway/backends` | List supported backends and preset definitions |
| GET | `/api/llm-gateway/prices` | List read-only billable catalog prices |

All `/api/llm-gateway/*` routes require workspace admin role.
