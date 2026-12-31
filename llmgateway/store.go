package llmgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/octarq-org/octarq-plugins/contracts"
	"github.com/octarq-org/octarq/server/plugin"
	"gorm.io/gorm"
)

var (
	ErrNotFound = errors.New("llm gateway: provider not found")

	ErrNotConfigured = errors.New("llm gateway: no LLM provider is configured for this workspace")

	ErrInvalidProvider = errors.New("llm gateway: invalid provider")

	slugValidRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	slugCleanRegex = regexp.MustCompile(`[^a-z0-9_-]+`)
)

type ProviderInput struct {
	Slug         string
	Name         string
	Backend      string
	APIKey       string
	ChatURL      string
	ResponsesURL string
	AnthropicURL string
	GeminiURL    string
	HeadersJSON  string
	Model        string
	CheapModel   string
}

type Store struct {
	db *gorm.DB
}

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }

func (s *Store) tenant(orgID uint) (*plugin.TenantDB, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("%w: database unavailable", ErrInvalidProvider)
	}
	tdb, err := plugin.NewTenantDB(s.db, orgID, plugin.WithTenantColumn("org_id"))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidProvider, err)
	}
	return tdb, nil
}

func (s *Store) ListProviders(ctx context.Context, orgID uint) ([]Provider, error) {
	tdb, err := s.tenant(orgID)
	if err != nil {
		return nil, err
	}
	var rows []Provider
	err = tdb.Scoped(&Provider{}).WithContext(ctx).
		Order("is_default desc, id asc").Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("llm gateway: list providers: %w", err)
	}
	return rows, nil
}

func (s *Store) GetProvider(ctx context.Context, orgID, id uint) (*Provider, error) {
	tdb, err := s.tenant(orgID)
	if err != nil {
		return nil, err
	}
	var row Provider
	err = tdb.Scoped(&Provider{}).WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("llm gateway: get provider: %w", err)
	}
	return &row, nil
}

func (s *Store) ResolveByID(ctx context.Context, orgID, id uint) (*Provider, error) {
	return s.GetProvider(ctx, orgID, id)
}

func (s *Store) ResolveBySlug(ctx context.Context, orgID uint, slug string) (*Provider, error) {
	normalized := strings.ToLower(strings.TrimSpace(slug))
	if normalized == "" {
		return nil, ErrNotFound
	}
	tdb, err := s.tenant(orgID)
	if err != nil {
		return nil, err
	}
	var row Provider
	err = tdb.Scoped(&Provider{}).WithContext(ctx).Where("slug = ?", normalized).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("llm gateway: resolve provider by slug: %w", err)
	}
	return &row, nil
}

func (s *Store) CreateProvider(ctx context.Context, orgID uint, in ProviderInput, vs plugin.VaultService) (*Provider, error) {
	normalized, err := validateInput(in, true)
	if err != nil {
		return nil, err
	}
	tdb, err := s.tenant(orgID)
	if err != nil {
		return nil, err
	}
	var vaultItemID uint
	if key := strings.TrimSpace(normalized.APIKey); key != "" {
		if vs == nil {
			return nil, fmt.Errorf("%w: secret storage is unavailable", ErrInvalidProvider)
		}
		meta, err := vs.PutSecret(ctx, llmVaultPutRequest(orgID, normalized, key))
		if err != nil {
			return nil, fmt.Errorf("%w: seal API key: %v", ErrInvalidProvider, err)
		}
		vaultItemID = meta.ID
	}
	count, err := s.count(ctx, orgID)
	if err != nil {
		if vaultItemID > 0 && vs != nil {
			_ = vs.DeleteSecret(ctx, orgID, vaultItemID)
		}
		return nil, err
	}
	row := Provider{
		OrgID:        orgID,
		Slug:         normalized.Slug,
		Name:         normalized.Name,
		Backend:      normalized.Backend,
		VaultItemID:  vaultItemID,
		ChatURL:      normalized.ChatURL,
		ResponsesURL: normalized.ResponsesURL,
		AnthropicURL: normalized.AnthropicURL,
		GeminiURL:    normalized.GeminiURL,
		HeadersJSON:  normalized.HeadersJSON,
		Model:        normalized.Model,
		CheapModel:   normalized.CheapModel,
		IsDefault:    count == 0,
	}
	if err := tdb.Scoped(&Provider{}).WithContext(ctx).Create(&row).Error; err != nil {
		if vaultItemID > 0 && vs != nil {
			_ = vs.DeleteSecret(ctx, orgID, vaultItemID)
		}
		return nil, fmt.Errorf("llm gateway: create provider: %w", err)
	}
	if count == 0 {
		if err := s.SetDefault(ctx, orgID, row.ID); err != nil {
			return nil, err
		}
	}
	return &row, nil
}

func (s *Store) UpdateProvider(ctx context.Context, orgID, id uint, in ProviderInput, vs plugin.VaultService) (*Provider, error) {
	row, err := s.GetProvider(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Slug) == "" {
		in.Slug = row.Slug
	}
	normalized, err := validateInput(in, false)
	if err != nil {
		return nil, err
	}
	tdb, err := s.tenant(orgID)
	if err != nil {
		return nil, err
	}
	name := normalized.Name
	updates := map[string]any{
		"slug":          normalized.Slug,
		"name":          name,
		"backend":       normalized.Backend,
		"chat_url":      normalized.ChatURL,
		"responses_url": normalized.ResponsesURL,
		"anthropic_url": normalized.AnthropicURL,
		"gemini_url":    normalized.GeminiURL,
		"headers_json":  normalized.HeadersJSON,
		"model":         normalized.Model,
		"cheap_model":   normalized.CheapModel,
	}
	if key := strings.TrimSpace(normalized.APIKey); key != "" {
		if vs == nil {
			return nil, fmt.Errorf("%w: secret storage is unavailable", ErrInvalidProvider)
		}
		payload := llmVaultPayload(normalized, key)
		if row.VaultItemID > 0 {
			_, err := vs.UpdateSecret(ctx, orgID, row.VaultItemID, &name, nil, payload, nil, "llmgateway provider updated", 0)
			if errors.Is(err, plugin.ErrSecretNotFound) {
				meta, putErr := vs.PutSecret(ctx, llmVaultPutRequest(orgID, normalized, key))
				if putErr != nil {
					return nil, fmt.Errorf("%w: seal API key: %v", ErrInvalidProvider, putErr)
				}
				updates["vault_item_id"] = meta.ID
			} else if err != nil {
				return nil, fmt.Errorf("%w: seal API key: %v", ErrInvalidProvider, err)
			}
		} else {
			meta, err := vs.PutSecret(ctx, llmVaultPutRequest(orgID, normalized, key))
			if err != nil {
				return nil, fmt.Errorf("%w: seal API key: %v", ErrInvalidProvider, err)
			}
			updates["vault_item_id"] = meta.ID
		}
	}
	if err := tdb.Scoped(&Provider{}).WithContext(ctx).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
		return nil, fmt.Errorf("llm gateway: update provider: %w", err)
	}
	return s.GetProvider(ctx, orgID, id)
}

func (s *Store) DeleteProvider(ctx context.Context, orgID, id uint, vs plugin.VaultService) error {
	row, err := s.GetProvider(ctx, orgID, id)
	if err != nil {
		return err
	}
	tdb, err := s.tenant(orgID)
	if err != nil {
		return err
	}
	if err := tdb.Scoped(&Provider{}).WithContext(ctx).Where("id = ?", row.ID).Delete(&Provider{}).Error; err != nil {
		return fmt.Errorf("llm gateway: delete provider: %w", err)
	}
	if row.VaultItemID > 0 && vs != nil {
		if err := vs.DeleteSecret(ctx, orgID, row.VaultItemID); err != nil && !errors.Is(err, plugin.ErrSecretNotFound) {
			return fmt.Errorf("llm gateway: delete provider secret: %w", err)
		}
	}
	return nil
}

func (s *Store) SetDefault(ctx context.Context, orgID, id uint) error {
	if _, err := s.GetProvider(ctx, orgID, id); err != nil {
		return err
	}
	if _, err := s.tenant(orgID); err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&Provider{}).Where("org_id = ?", orgID).
			Update("is_default", false).Error; err != nil {
			return err
		}
		res := tx.Model(&Provider{}).Where("org_id = ? AND id = ?", orgID, id).
			Update("is_default", true)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Store) ActiveProvider(ctx context.Context, orgID uint) (*Provider, error) {
	rows, err := s.ListProviders(ctx, orgID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotConfigured
	}
	for i := range rows {
		if rows[i].IsDefault {
			return &rows[i], nil
		}
	}
	if len(rows) == 1 {
		return &rows[0], nil
	}
	return nil, fmt.Errorf("%w: choose a default provider", ErrNotConfigured)
}

func (s *Store) Price(ctx context.Context, orgID uint, model string) (contracts.ModelPrice, error) {
	c := loadCatalog()
	if c == nil {
		return contracts.ModelPrice{}, contracts.ErrPricingUnavailable
	}

	price, err := s.priceInternal(ctx, c, orgID, model)
	if errors.Is(err, contracts.ErrModelUnpriced) {
		triggerUnpricedRefresh()
	}
	return price, err
}

func (s *Store) priceInternal(ctx context.Context, c *Catalog, orgID uint, model string) (contracts.ModelPrice, error) {
	tdb, err := s.tenant(orgID)
	if err != nil {
		return contracts.ModelPrice{}, err
	}
	var rows []Provider
	if err := tdb.Scoped(&Provider{}).WithContext(ctx).Where("model = ? OR cheap_model = ?", model, model).Find(&rows).Error; err != nil {
		return contracts.ModelPrice{}, fmt.Errorf("llm gateway: query provider for model: %w", err)
	}

	if len(rows) == 0 {
		_, _, price, err := c.ResolveBare(model)
		if errors.Is(err, contracts.ErrModelAmbiguous) {
			if providerID, pidErr := s.activeProviderIDFor(ctx, orgID); pidErr == nil {
				if priced, priceErr := c.PriceFor(providerID, model); priceErr == nil {
					return priced, nil
				}
			}
		}
		return price, err
	}

	pids := make(map[string]bool)
	for _, row := range rows {
		pid, err := ProviderIDFor(row)
		if err != nil {
			return contracts.ModelPrice{}, err
		}
		pids[pid] = true
	}

	if len(pids) > 1 {
		return contracts.ModelPrice{}, contracts.ErrModelAmbiguous
	}

	var singlePID string
	for pid := range pids {
		singlePID = pid
	}
	return c.PriceFor(singlePID, model)
}

func (s *Store) activeProviderIDFor(ctx context.Context, orgID uint) (string, error) {
	row, err := s.ActiveProvider(ctx, orgID)
	if err != nil {
		return "", err
	}
	return ProviderIDFor(*row)
}

func (s *Store) count(ctx context.Context, orgID uint) (int64, error) {
	tdb, err := s.tenant(orgID)
	if err != nil {
		return 0, err
	}
	var n int64
	if err := tdb.Scoped(&Provider{}).WithContext(ctx).Count(&n).Error; err != nil {
		return 0, fmt.Errorf("llm gateway: count providers: %w", err)
	}
	return n, nil
}

func normalizeSlug(raw, fallbackName, fallbackBackend string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed != "" {
		if !slugValidRegex.MatchString(trimmed) {
			return "", fmt.Errorf("%w: slug must start with an alphanumeric character and use only lowercase letters, digits, hyphens, or underscores", ErrInvalidProvider)
		}
		return trimmed, nil
	}
	derived := deriveSlug(fallbackName)
	if derived == "" {
		derived = deriveSlug(fallbackBackend)
	}
	if derived == "" {
		return "", fmt.Errorf("%w: slug is required", ErrInvalidProvider)
	}
	return derived, nil
}

func deriveSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugCleanRegex.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-_")
	if len(s) > 64 {
		s = strings.TrimRight(s[:64], "-_")
	}
	if !slugValidRegex.MatchString(s) {
		return ""
	}
	return s
}

func validateInput(in ProviderInput, applyPreset bool) (ProviderInput, error) {
	out := ProviderInput{
		Name:         strings.TrimSpace(in.Name),
		Backend:      strings.ToLower(strings.TrimSpace(in.Backend)),
		APIKey:       strings.TrimSpace(in.APIKey),
		ChatURL:      strings.TrimRight(strings.TrimSpace(in.ChatURL), "/"),
		ResponsesURL: strings.TrimRight(strings.TrimSpace(in.ResponsesURL), "/"),
		AnthropicURL: strings.TrimRight(strings.TrimSpace(in.AnthropicURL), "/"),
		GeminiURL:    strings.TrimRight(strings.TrimSpace(in.GeminiURL), "/"),
		HeadersJSON:  strings.TrimSpace(in.HeadersJSON),
		Model:        strings.TrimSpace(in.Model),
		CheapModel:   strings.TrimSpace(in.CheapModel),
	}
	if out.Name == "" {
		return out, fmt.Errorf("%w: name is required", ErrInvalidProvider)
	}
	if out.Backend == "" {
		return out, fmt.Errorf("%w: backend is required", ErrInvalidProvider)
	}
	slug, err := normalizeSlug(in.Slug, out.Name, out.Backend)
	if err != nil {
		return out, err
	}
	out.Slug = slug

	noEndpoints := out.ChatURL == "" && out.ResponsesURL == "" && out.AnthropicURL == "" && out.GeminiURL == ""
	if applyPreset && noEndpoints {
		if preset, ok := FindPreset(out.Backend); ok && preset.ID != "custom" {
			out.ChatURL = preset.ChatURL
			out.ResponsesURL = preset.ResponsesURL
			out.AnthropicURL = preset.AnthropicURL
			out.GeminiURL = preset.GeminiURL
			noEndpoints = false
		}
	}
	if out.Backend == "custom" && noEndpoints {
		return out, fmt.Errorf("%w: custom backend requires at least one protocol URL", ErrInvalidProvider)
	}
	if out.HeadersJSON != "" {
		var hdrs map[string]string
		if err := json.Unmarshal([]byte(out.HeadersJSON), &hdrs); err != nil {
			return out, fmt.Errorf("%w: headersJson must be a JSON object of string values", ErrInvalidProvider)
		}
	}
	return out, nil
}

func llmVaultPayload(in ProviderInput, key string) map[string]any {
	payload := map[string]any{
		"apiKey": strings.TrimSpace(key),
	}
	if u := strings.TrimSpace(in.ChatURL); u != "" {
		payload["chatUrl"] = u
	}
	if u := strings.TrimSpace(in.ResponsesURL); u != "" {
		payload["responsesUrl"] = u
	}
	if u := strings.TrimSpace(in.AnthropicURL); u != "" {
		payload["anthropicUrl"] = u
	}
	if u := strings.TrimSpace(in.GeminiURL); u != "" {
		payload["geminiUrl"] = u
	}
	if m := strings.TrimSpace(in.Model); m != "" {
		payload["model"] = m
	}
	if cm := strings.TrimSpace(in.CheapModel); cm != "" {
		payload["cheapModel"] = cm
	}
	return payload
}

func llmVaultPutRequest(orgID uint, in ProviderInput, key string) plugin.PutSecretRequest {
	return plugin.PutSecretRequest{
		OrgID:          orgID,
		Scope:          plugin.VaultScopeOrg,
		CollectionSlug: "integrations",
		ItemType:       "integration",
		ProviderType:   "llm",
		Provider:       strings.ToLower(strings.TrimSpace(in.Backend)),
		Name:           strings.TrimSpace(in.Name),
		Payload:        llmVaultPayload(in, key),
	}
}
