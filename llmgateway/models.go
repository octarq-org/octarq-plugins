package llmgateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type Provider struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	OrgID        uint      `gorm:"column:org_id;index:idx_llm_gateway_provider_org;uniqueIndex:idx_llm_gw_org_slug;not null" json:"orgId"`
	Slug         string    `gorm:"size:64;not null;uniqueIndex:idx_llm_gw_org_slug" json:"slug"`
	Name         string    `gorm:"size:128;not null" json:"name"`
	Backend      string    `gorm:"size:32;not null" json:"backend"`
	VaultItemID  uint      `gorm:"column:vault_item_id;default:0" json:"-"`
	ChatURL      string    `gorm:"size:256" json:"chatUrl"`
	ResponsesURL string    `gorm:"size:256" json:"responsesUrl"`
	AnthropicURL string    `gorm:"size:256" json:"anthropicUrl"`
	GeminiURL    string    `gorm:"size:256" json:"geminiUrl"`
	HeadersJSON  string    `gorm:"type:text" json:"headersJson"`
	Model        string    `gorm:"size:128" json:"model"`
	CheapModel   string    `gorm:"size:128" json:"cheapModel"`
	IsDefault    bool      `gorm:"default:false" json:"isDefault"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

func (Provider) TableName() string { return "llm_gateway_providers" }

func (p Provider) EndpointFor(proto Protocol) string {
	switch proto {
	case ProtocolChat:
		return strings.TrimRight(strings.TrimSpace(p.ChatURL), "/")
	case ProtocolResponses:
		return strings.TrimRight(strings.TrimSpace(p.ResponsesURL), "/")
	case ProtocolAnthropic:
		return strings.TrimRight(strings.TrimSpace(p.AnthropicURL), "/")
	case ProtocolGemini:
		return strings.TrimRight(strings.TrimSpace(p.GeminiURL), "/")
	default:
		return ""
	}
}

func (p Provider) ParsedHeaders() (map[string]string, error) {
	raw := strings.TrimSpace(p.HeadersJSON)
	if raw == "" {
		return nil, nil
	}
	var out map[string]string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("%w: headersJson must be a JSON object of string values", ErrInvalidProvider)
	}
	return out, nil
}
