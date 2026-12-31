package llmgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
	"time"

	"github.com/octarq-org/octarq-plugins/contracts"
	"github.com/octarq-org/octarq/server/plugin"
)

const (
	AgentModelsPath   = "/v1/models"
	AgentChatPath     = "/v1/chat/completions"
	agentMaxBody      = 32 << 20
	agentListTimeout  = 15 * time.Second
	spendSourceProxy  = "gateway_api"
	spendWriteTimeout = 10 * time.Second
	maxTurnIDLength   = 64
)

func extractAgentToken(r *http.Request) (string, bool) {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) >= 7 && strings.EqualFold(auth[:7], "bearer ") {
		if token := strings.TrimSpace(auth[7:]); token != "" {
			return token, true
		}
	}
	for _, name := range []string{"x-api-key", "x-goog-api-key"} {
		if token := strings.TrimSpace(r.Header.Get(name)); token != "" {
			return token, true
		}
	}
	if token := strings.TrimSpace(r.URL.Query().Get("key")); token != "" {
		return token, true
	}
	return "", false
}

func (p *Plugin) virtualKeyMiddleware(guard func(http.Handler) http.Handler, next http.Handler) http.Handler {
	guarded := guard(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := extractAgentToken(r)
		ledger := p.spendLedger()
		if !ok || ledger == nil {
			guarded.ServeHTTP(w, r)
			return
		}
		if !ledger.IsVirtualKey(token) {
			guarded.ServeHTTP(w, r)
			return
		}
		acct, err := ledger.ResolveVirtualKey(r.Context(), token)
		if errors.Is(err, contracts.ErrSpendAccountPaused) || errors.Is(err, contracts.ErrSpendBudgetExhausted) {
			writeAgentError(w, http.StatusPaymentRequired, "billing_error", "The spend account is paused or has exhausted its budget.")
			return
		}
		if err != nil || acct == nil || acct.OrgID == 0 {
			writeAgentError(w, http.StatusUnauthorized, "authentication_error", "The virtual key is invalid.")
			return
		}
		if strings.EqualFold(acct.Status, "paused") || (acct.BudgetLimit > 0 && acct.BudgetUsed >= acct.BudgetLimit) {
			writeAgentError(w, http.StatusPaymentRequired, "billing_error", "The spend account is paused or has exhausted its budget.")
			return
		}
		next.ServeHTTP(w, r.WithContext(withSpendAccount(r.Context(), acct)))
	})
}

func (p *Plugin) registerAgentRoutes(mux plugin.Mux, ctx *plugin.Context) {
	if mux == nil || ctx == nil || ctx.Guard == nil {
		return
	}
	mux.Handle("GET "+AgentModelsPath, p.virtualKeyMiddleware(ctx.Guard, http.HandlerFunc(p.handleAgentModels)))
	mux.Handle("POST "+AgentChatPath, p.virtualKeyMiddleware(ctx.Guard, http.HandlerFunc(p.handleAgentChat)))
	mux.Handle("POST "+AgentResponsesPath, p.virtualKeyMiddleware(ctx.Guard, http.HandlerFunc(p.handleAgentResponses)))
	mux.Handle("POST "+AgentMessagesPath, p.virtualKeyMiddleware(ctx.Guard, http.HandlerFunc(p.handleAgentMessages)))
	mux.Handle("POST "+AgentCountTokensPath, p.virtualKeyMiddleware(ctx.Guard, http.HandlerFunc(p.handleAgentCountTokens)))
	mux.Handle("GET "+AgentWellKnownPath, http.HandlerFunc(p.handleOpencodeManifest))
	mux.Handle("GET "+AgentOpencodeConfigPath, p.virtualKeyMiddleware(ctx.Guard, http.HandlerFunc(p.handleOpencodeConfig)))
	mux.Handle("GET "+AgentGeminiModelsPath, p.virtualKeyMiddleware(ctx.Guard, http.HandlerFunc(p.handleGeminiModels)))
	mux.Handle("GET "+agentGeminiPrefix+"{model...}", p.virtualKeyMiddleware(ctx.Guard, http.HandlerFunc(p.handleGeminiModel)))
	mux.Handle("POST "+agentGeminiPrefix+"{model...}", p.virtualKeyMiddleware(ctx.Guard, http.HandlerFunc(p.handleGeminiAction)))
}

type agentProvider struct {
	BaseURL   string
	APIKey    string
	Backend   string
	Model     string
	Anthropic bool
	Headers   map[string]string
}

func openAIBase(row *Provider) (string, error) {
	if base := row.EndpointFor(ProtocolChat); base != "" {
		return base, nil
	}
	return "", fmt.Errorf("the %s provider has no chat endpoint configured", row.Backend)
}

func (p *Plugin) agentProviderFor(ctx context.Context, orgID uint, id uint) (agentProvider, error) {
	if p.store == nil {
		return agentProvider{}, ErrNotConfigured
	}
	var row *Provider
	var err error
	if id == 0 {
		row, err = p.store.ActiveProvider(ctx, orgID)
	} else {
		row, err = p.store.GetProvider(ctx, orgID, id)
	}
	if err != nil {
		return agentProvider{}, err
	}
	return p.agentProviderFromRow(ctx, row, "")
}

func (p *Plugin) agentProviderFromRow(ctx context.Context, row *Provider, keyOverride string) (agentProvider, error) {
	base, err := openAIBase(row)
	if err != nil {
		return agentProvider{}, fmt.Errorf("%w: %v", ErrInvalidProvider, err)
	}
	key, err := p.unsealKey(ctx, row, keyOverride)
	if err != nil {
		return agentProvider{}, err
	}
	hdrs, err := row.ParsedHeaders()
	if err != nil {
		return agentProvider{}, err
	}
	return agentProvider{
		BaseURL: base,
		APIKey:  key,
		Backend: strings.ToLower(strings.TrimSpace(row.Backend)),
		Model:   strings.TrimSpace(row.Model),
		Headers: hdrs,
	}, nil
}

func (p *Plugin) discoveryProviderFromRow(ctx context.Context, row *Provider, keyOverride string) (agentProvider, error) {
	chatBase := row.EndpointFor(ProtocolChat)
	anthBase := row.EndpointFor(ProtocolAnthropic)
	base := ""
	anthropic := false
	switch {
	case chatBase != "" && isAnthropicHost(chatBase):
		base, anthropic = strings.TrimSuffix(chatBase, "/v1"), true
	case chatBase != "":
		base = chatBase
	case anthBase != "":
		base, anthropic = strings.TrimSuffix(anthBase, "/v1"), true
	default:
		return agentProvider{}, fmt.Errorf("%w: the %s provider has no chat or anthropic endpoint configured", ErrInvalidProvider, row.Backend)
	}
	key, err := p.unsealKey(ctx, row, keyOverride)
	if err != nil {
		return agentProvider{}, err
	}
	hdrs, err := row.ParsedHeaders()
	if err != nil {
		return agentProvider{}, err
	}
	return agentProvider{
		BaseURL:   base,
		APIKey:    key,
		Backend:   strings.ToLower(strings.TrimSpace(row.Backend)),
		Model:     strings.TrimSpace(row.Model),
		Anthropic: anthropic,
		Headers:   hdrs,
	}, nil
}

func isAnthropicHost(base string) bool {
	u, err := neturl.Parse(base)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Hostname(), "api.anthropic.com")
}

func (p *Plugin) unsealKey(ctx context.Context, row *Provider, keyOverride string) (string, error) {
	if key := strings.TrimSpace(keyOverride); key != "" {
		return key, nil
	}
	return p.resolveAPIKey(ctx, row)
}

func (a agentProvider) sign(req *http.Request) {
	if a.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+a.APIKey)
	}
	for k, v := range a.Headers {
		req.Header.Set(k, v)
	}
}

const anthropicVersion = "2023-06-01"

const (
	anthropicListPage  = 1000
	anthropicListPages = 10
)

func upstreamMessage(status int, raw []byte) string {
	text := strings.TrimSpace(string(raw))
	if len(text) > 300 {
		text = text[:300]
	}
	if text == "" {
		return fmt.Sprintf("HTTP %d", status)
	}
	return fmt.Sprintf("HTTP %d: %s", status, text)
}

func writeAgentError(w http.ResponseWriter, status int, kind, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{"message": message, "type": kind},
	})
}

func (p *Plugin) handleAgentModels(w http.ResponseWriter, r *http.Request) {
	orgID, ok := p.agentOrg(w, r)
	if !ok {
		return
	}
	id, ok := agentProviderID(w, r)
	if !ok {
		return
	}
	ap, err := p.agentProviderFor(r.Context(), orgID, id)
	if err != nil {
		writeAgentError(w, http.StatusServiceUnavailable, "invalid_request_error", agentErrorText(err))
		return
	}
	models, err := p.discoveredModels(r.Context(), ap)
	if err != nil {
		writeAgentError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(modelList{Object: "list", Data: models})
}

func isModelAllowed(model string, allowed []string) bool {
	if model == "" {
		return false
	}
	for _, a := range allowed {
		trimmed := strings.TrimSpace(a)
		if trimmed == "*" || strings.EqualFold(trimmed, model) {
			return true
		}
	}
	return false
}

func (p *Plugin) handleAgentChat(w http.ResponseWriter, r *http.Request) {
	orgID, ok := p.agentOrg(w, r)
	if !ok {
		return
	}
	id, ok := agentProviderID(w, r)
	if !ok {
		return
	}
	body := http.MaxBytesReader(w, r.Body, agentMaxBody)
	defer body.Close()
	rawBody, err := io.ReadAll(body)
	if err != nil {
		writeAgentError(w, http.StatusBadRequest, "invalid_request_error", "The request body cannot be read.")
		return
	}

	var meta struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	_ = json.Unmarshal(rawBody, &meta)

	row, upstreamModel, err := p.resolveGatewayProvider(r.Context(), orgID, id, meta.Model)
	if err != nil {
		writeAgentError(w, http.StatusServiceUnavailable, "invalid_request_error", agentErrorText(err))
		return
	}
	chatURL := row.EndpointFor(ProtocolChat)
	if chatURL == "" {
		writeAgentError(w, http.StatusBadRequest, "invalid_request_error",
			fmt.Sprintf("The %s provider has no chat endpoint configured.", row.Name))
		return
	}
	reqModel := strings.TrimSpace(upstreamModel)
	if reqModel == "" {
		reqModel = strings.TrimSpace(row.Model)
	}

	acct := spendAccountFromContext(r.Context())
	if acct != nil {
		if modelRefused(acct, reqModel) {
			writeAgentError(w, http.StatusForbidden, "permission_error", "The requested model is not allowed for this spend account.")
			return
		}
		ledger := p.spendLedger()
		if ledger == nil {
			writeAgentError(w, http.StatusConflict, "billing_error", "This build has no spend ledger.")
			return
		}
		if err := ledger.AuthorizeTurn(r.Context(), orgID, acct.AccountID, reqModel); err != nil {
			refusal := billingRefusalFor(err)
			writeAgentError(w, refusal.status, billingErrorType(refusal.status), refusal.message)
			return
		}
	}

	apiKey, err := p.resolveAPIKey(r.Context(), row)
	if err != nil {
		writeAgentError(w, http.StatusServiceUnavailable, "invalid_request_error", agentErrorText(err))
		return
	}
	hdrs, err := row.ParsedHeaders()
	if err != nil {
		writeAgentError(w, http.StatusServiceUnavailable, "invalid_request_error", agentErrorText(err))
		return
	}

	outBody := rawBody
	needRewriteModel := upstreamModel != "" && upstreamModel != strings.TrimSpace(meta.Model)
	needStreamUsage := acct != nil && meta.Stream
	if needRewriteModel || needStreamUsage {
		rewritten, rwErr := rewriteTopLevelJSON(rawBody, upstreamModel, needRewriteModel, needStreamUsage)
		if rwErr != nil {
			writeAgentError(w, http.StatusBadRequest, "invalid_request_error", "The request body cannot be read.")
			return
		}
		outBody = rewritten
	}

	targetURL := chatURL + "/chat/completions"
	if q := sanitizeUpstreamQuery(r.URL.RawQuery); q != "" {
		targetURL += "?" + q
	}

	p.proxyNative(w, r, nativeProxyArgs{
		orgID:         orgID,
		proto:         ProtocolChat,
		provider:      row,
		apiKey:        apiKey,
		headers:       hdrs,
		targetURL:     targetURL,
		upstreamModel: reqModel,
		stream:        meta.Stream,
		body:          outBody,
		acct:          acct,
		errWriter:     writeAgentError,
	})
}

func (p *Plugin) agentOrg(w http.ResponseWriter, r *http.Request) (uint, bool) {
	if acct := spendAccountFromContext(r.Context()); acct != nil && acct.OrgID != 0 {
		return acct.OrgID, true
	}
	if p.pctx == nil || p.pctx.Host == nil || p.pctx.Host.Session() == nil {
		writeAgentError(w, http.StatusInternalServerError, "server_error", "The workspace cannot be read.")
		return 0, false
	}
	orgID := p.pctx.Host.Session().OrgID(r)
	if orgID == 0 {
		writeAgentError(w, http.StatusForbidden, "invalid_request_error", "The token names no workspace.")
		return 0, false
	}
	return orgID, true
}

func agentProviderID(w http.ResponseWriter, r *http.Request) (uint, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("provider"))
	if raw == "" {
		return 0, true
	}
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || n == 0 {
		writeAgentError(w, http.StatusBadRequest, "invalid_request_error", "The provider id is not a number.")
		return 0, false
	}
	return uint(n), true
}

func agentErrorText(err error) string {
	switch {
	case errors.Is(err, ErrNotConfigured):
		return "This workspace has no model provider. Add one in the console."
	case errors.Is(err, ErrNotFound):
		return "The provider does not exist in this workspace."
	default:
		return err.Error()
	}
}
