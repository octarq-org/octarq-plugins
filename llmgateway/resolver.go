package llmgateway

import (
	"context"
	"fmt"
	"strings"

	"github.com/octarq-org/octarq-plugins/contracts"
	"github.com/octarq-org/octarq/server/llmprovider"
	"github.com/octarq-org/octarq/server/plugin"
)

type pricingService struct {
	plugin *Plugin
}

var _ contracts.ModelPricing = pricingService{}

func (s pricingService) Price(ctx context.Context, orgID uint, model string) (contracts.ModelPrice, error) {
	if s.plugin == nil || s.plugin.store == nil {
		return contracts.ModelPrice{}, contracts.ErrPricingUnavailable
	}
	return s.plugin.store.Price(ctx, orgID, model)
}

type gatewayService struct {
	plugin *Plugin
}

var _ plugin.LLMGateway = gatewayService{}

func (s gatewayService) Provider(ctx context.Context, orgID uint) (llmprovider.Provider, error) {
	if s.plugin == nil {
		return nil, plugin.ErrLLMGatewayUnavailable
	}
	return s.plugin.Resolve(ctx, orgID)
}

func (p *Plugin) Resolve(ctx context.Context, orgID uint) (llmprovider.Provider, error) {
	if p == nil || p.store == nil {
		return nil, ErrNotConfigured
	}
	row, err := p.store.ActiveProvider(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return p.providerFrom(ctx, row)
}

func (p *Plugin) providerFrom(ctx context.Context, row *Provider) (llmprovider.Provider, error) {
	key, err := p.resolveAPIKey(ctx, row)
	if err != nil {
		return nil, err
	}
	backend, baseURL := resolveLLMProviderTarget(row)
	prov, err := llmprovider.New(llmprovider.Options{
		Provider:   backend,
		APIKey:     key,
		BaseURL:    baseURL,
		Model:      row.Model,
		CheapModel: row.CheapModel,
		HTTPClient: p.client(),
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidProvider, err)
	}
	return prov, nil
}

func resolveLLMProviderTarget(row *Provider) (string, string) {
	backend := strings.ToLower(strings.TrimSpace(row.Backend))
	switch backend {
	case "anthropic", "claude":
		return "claude", row.AnthropicURL
	case "gemini":
		if row.GeminiURL != "" {
			return "gemini", row.GeminiURL
		}
		if row.ChatURL != "" {
			return "openai", row.ChatURL
		}
		return "gemini", ""
	case "ollama":
		return "ollama", row.ChatURL
	case "openai", "deepseek", "openrouter", "groq", "custom":
		if row.ChatURL != "" {
			return "openai", row.ChatURL
		}
		if row.AnthropicURL != "" {
			return "claude", row.AnthropicURL
		}
		if row.GeminiURL != "" {
			return "gemini", row.GeminiURL
		}
		return "openai", ""
	default:
		for _, u := range []string{row.ChatURL, row.ResponsesURL, row.AnthropicURL, row.GeminiURL} {
			if strings.TrimSpace(u) != "" {
				return backend, strings.TrimSpace(u)
			}
		}
		return backend, ""
	}
}

func (p *Plugin) vaultService() plugin.VaultService {
	if p == nil || p.pctx == nil {
		return nil
	}
	vs, ok := plugin.LookupAs[plugin.VaultService](p.pctx, plugin.ServiceVault)
	if !ok {
		return nil
	}
	return vs
}

func (p *Plugin) resolveAPIKey(ctx context.Context, row *Provider) (string, error) {
	if row == nil || row.VaultItemID == 0 {
		return "", nil
	}
	vs := p.vaultService()
	if vs == nil {
		return "", fmt.Errorf("%w: secret storage is unavailable", ErrInvalidProvider)
	}
	sec, err := vs.GetSecret(ctx, row.OrgID, row.VaultItemID)
	if err != nil {
		return "", fmt.Errorf("%w: unseal API key: %v", ErrInvalidProvider, err)
	}
	if k, ok := sec.Payload["apiKey"].(string); ok {
		return strings.TrimSpace(k), nil
	}
	return "", nil
}
