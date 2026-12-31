package llmgateway

import "strings"

type Protocol string

const (
	ProtocolChat      Protocol = "chat"
	ProtocolResponses Protocol = "responses"
	ProtocolAnthropic Protocol = "anthropic"
	ProtocolGemini    Protocol = "gemini"
)

type BackendPreset struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ChatURL      string `json:"chatUrl,omitempty"`
	ResponsesURL string `json:"responsesUrl,omitempty"`
	AnthropicURL string `json:"anthropicUrl,omitempty"`
	GeminiURL    string `json:"geminiUrl,omitempty"`
}

var BuiltinPresets = []BackendPreset{
	{
		ID:           "openai",
		Name:         "OpenAI",
		ChatURL:      "https://api.openai.com/v1",
		ResponsesURL: "https://api.openai.com/v1",
	},
	{
		ID:           "anthropic",
		Name:         "Anthropic",
		AnthropicURL: "https://api.anthropic.com",
	},
	{
		ID:        "gemini",
		Name:      "Google Gemini",
		ChatURL:   "https://generativelanguage.googleapis.com/v1beta/openai",
		GeminiURL: "https://generativelanguage.googleapis.com/v1beta",
	},
	{
		ID:           "deepseek",
		Name:         "DeepSeek",
		ChatURL:      "https://api.deepseek.com/v1",
		ResponsesURL: "https://api.deepseek.com/v1",
		AnthropicURL: "https://api.deepseek.com/anthropic",
	},
	{
		ID:           "openrouter",
		Name:         "OpenRouter",
		ChatURL:      "https://openrouter.ai/api/v1",
		AnthropicURL: "https://openrouter.ai/api",
	},
	{
		ID:           "groq",
		Name:         "Groq",
		ChatURL:      "https://api.groq.com/openai/v1",
		ResponsesURL: "https://api.groq.com/openai/v1",
	},
	{
		ID:      "ollama",
		Name:    "Ollama",
		ChatURL: "http://localhost:11434/v1",
	},
	{
		ID:   "custom",
		Name: "Custom",
	},
}

func FindPreset(id string) (BackendPreset, bool) {
	want := strings.ToLower(strings.TrimSpace(id))
	for _, p := range BuiltinPresets {
		if p.ID == want {
			return p, true
		}
	}
	return BackendPreset{}, false
}

func PresetNames() []string {
	out := make([]string, 0, len(BuiltinPresets))
	for _, p := range BuiltinPresets {
		out = append(out, p.ID)
	}
	return out
}
