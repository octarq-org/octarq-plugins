package llmgateway

import (
	"net/url"
	"strings"

	"github.com/octarq-org/octarq-plugins/contracts"
)

type hostMapping struct {
	suffix     string
	providerID string
}

var hostMappings = []hostMapping{
	{"generativelanguage.googleapis.com", "google"},
	{"dashscope.aliyuncs.com", "alibaba"},
	{"api.minimax.chat", "minimax"},
	{"api.minimaxi.com", "minimax"},
	{"api.siliconflow.cn", "siliconflow"},
	{"api.siliconflow.com", "siliconflow"},
	{"api.anthropic.com", "anthropic"},
	{"api.perplexity.ai", "perplexity"},
	{"api.deepinfra.com", "deepinfra"},
	{"api.fireworks.ai", "fireworks-ai"},
	{"api.together.xyz", "togetherai"},
	{"api.moonshot.cn", "moonshotai"},
	{"api.moonshot.ai", "moonshotai"},
	{"open.bigmodel.cn", "zhipuai"},
	{"api.cerebras.ai", "cerebras"},
	{"api.deepseek.com", "deepseek"},
	{"api.novita.ai", "novita-ai"},
	{"api.mistral.ai", "mistral"},
	{"openrouter.ai", "openrouter"},
	{"api.openai.com", "openai"},
	{"api.groq.com", "groq"},
	{"api.x.ai", "xai"},
	{"api.z.ai", "zai"},
}

func ProviderIDFor(row Provider) (string, error) {
	for _, raw := range []string{row.ChatURL, row.ResponsesURL, row.AnthropicURL, row.GeminiURL} {
		host := extractHost(raw)
		if host == "" {
			continue
		}
		for _, m := range hostMappings {
			if host == m.suffix || strings.HasSuffix(host, "."+m.suffix) {
				return m.providerID, nil
			}
		}
	}

	switch strings.ToLower(strings.TrimSpace(row.Backend)) {
	case "anthropic", "claude":
		return "anthropic", nil
	case "gemini":
		return "google", nil
	case "deepseek":
		return "deepseek", nil
	case "openrouter":
		return "openrouter", nil
	case "groq":
		return "groq", nil
	case "openai":
		if row.ChatURL == "" && row.ResponsesURL == "" && row.AnthropicURL == "" && row.GeminiURL == "" {
			return "openai", nil
		}
	}

	return "", contracts.ErrModelUnpriced
}

func extractHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}
