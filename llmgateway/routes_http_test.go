package llmgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/glebarez/sqlite"
	"github.com/octarq-org/octarq-plugins/contracts"
	"github.com/octarq-org/octarq/server/llmprovider"
	"github.com/octarq-org/octarq/server/plugin"
	"gorm.io/gorm"
)

const (
	testBackend = "llmgatewaytest"
	failBackend = "llmgatewayfail"
)

type stubProvider struct {
	name string
	err  error
}

func (p stubProvider) Name() string         { return p.name }
func (p stubProvider) DefaultModel() string { return "stub-model" }
func (p stubProvider) CheapModel() string   { return "stub-cheap" }
func (p stubProvider) Complete(context.Context, llmprovider.Request) (llmprovider.Response, error) {
	if p.err != nil {
		return llmprovider.Response{}, p.err
	}
	return llmprovider.Response{Text: "OK", Model: "stub-answering"}, nil
}

func init() {
	llmprovider.Register(testBackend, func(llmprovider.Options) (llmprovider.Provider, error) {
		return stubProvider{name: testBackend}, nil
	})
	llmprovider.Register(failBackend, func(llmprovider.Options) (llmprovider.Provider, error) {
		return stubProvider{name: failBackend, err: errors.New("upstream refused")}, nil
	})
}

type httpFixture struct {
	plugin   *Plugin
	server   *httptest.Server
	provided map[string]any
	db       *gorm.DB
}

type memVaultItem struct {
	orgID   uint
	meta    plugin.VaultItemMeta
	payload map[string]any
}

type memVaultService struct {
	mu     sync.Mutex
	nextID uint
	items  map[uint]*memVaultItem
}

func newTestVaultService(_ *testing.T, _ *gorm.DB) plugin.VaultService {
	return &memVaultService{items: map[uint]*memVaultItem{}}
}

func clonePayload(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (m *memVaultService) PutSecret(_ context.Context, req plugin.PutSecretRequest) (*plugin.VaultItemMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	id := m.nextID
	meta := plugin.VaultItemMeta{
		ID:       id,
		OrgID:    req.OrgID,
		Name:     req.Name,
		ItemType: req.ItemType,
		Provider: req.Provider,
	}
	m.items[id] = &memVaultItem{orgID: req.OrgID, meta: meta, payload: clonePayload(req.Payload)}
	copied := meta
	return &copied, nil
}

func (m *memVaultService) UpdateSecret(_ context.Context, orgID, itemID uint, name *string, _ map[string]any, payload map[string]any, _ *bool, _ string, _ uint) (*plugin.VaultItemMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.items[itemID]
	if !ok || item.orgID != orgID {
		return nil, plugin.ErrSecretNotFound
	}
	if name != nil {
		item.meta.Name = *name
	}
	if payload != nil {
		item.payload = clonePayload(payload)
	}
	copied := item.meta
	return &copied, nil
}

func (m *memVaultService) GetMeta(_ context.Context, orgID, itemID uint) (*plugin.VaultItemMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.items[itemID]
	if !ok || item.orgID != orgID {
		return nil, plugin.ErrSecretNotFound
	}
	copied := item.meta
	return &copied, nil
}

func (m *memVaultService) GetSecret(_ context.Context, orgID, itemID uint) (*plugin.VaultSecret, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.items[itemID]
	if !ok || item.orgID != orgID {
		return nil, plugin.ErrSecretNotFound
	}
	return &plugin.VaultSecret{
		Meta:    item.meta,
		Payload: clonePayload(item.payload),
	}, nil
}

func (m *memVaultService) ResolveByRef(context.Context, uint, string) (*plugin.VaultSecret, error) {
	return nil, plugin.ErrSecretNotFound
}

func (m *memVaultService) ResolveInstanceSecret(context.Context, string) (*plugin.VaultSecret, error) {
	return nil, plugin.ErrSecretNotFound
}

func (m *memVaultService) PutInstanceSecret(context.Context, plugin.PutSecretRequest) (*plugin.VaultItemMeta, error) {
	return nil, errors.New("unsupported")
}

func (m *memVaultService) DeleteInstanceSecret(context.Context, string) error { return nil }

func (m *memVaultService) ListItems(_ context.Context, orgID uint, _ plugin.VaultFilter) ([]plugin.VaultItemMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []plugin.VaultItemMeta
	for _, item := range m.items {
		if item.orgID == orgID {
			out = append(out, item.meta)
		}
	}
	return out, nil
}

func (m *memVaultService) DeleteSecret(_ context.Context, orgID, itemID uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.items[itemID]
	if !ok || item.orgID != orgID {
		return plugin.ErrSecretNotFound
	}
	delete(m.items, itemID)
	return nil
}

func (m *memVaultService) ComputeTOTP(context.Context, uint, uint) (string, int, error) {
	return "", 0, errors.New("unsupported")
}

type stubVaultService struct {
	getSecretFn func(ctx context.Context, orgID, itemID uint) (*plugin.VaultSecret, error)
}

func (s *stubVaultService) PutSecret(context.Context, plugin.PutSecretRequest) (*plugin.VaultItemMeta, error) {
	return nil, errors.New("stub")
}
func (s *stubVaultService) UpdateSecret(context.Context, uint, uint, *string, map[string]any, map[string]any, *bool, string, uint) (*plugin.VaultItemMeta, error) {
	return nil, errors.New("stub")
}
func (s *stubVaultService) GetMeta(context.Context, uint, uint) (*plugin.VaultItemMeta, error) {
	return nil, errors.New("stub")
}
func (s *stubVaultService) GetSecret(ctx context.Context, orgID, itemID uint) (*plugin.VaultSecret, error) {
	if s.getSecretFn != nil {
		return s.getSecretFn(ctx, orgID, itemID)
	}
	return nil, errors.New("stub")
}
func (s *stubVaultService) ResolveByRef(context.Context, uint, string) (*plugin.VaultSecret, error) {
	return nil, errors.New("stub")
}
func (s *stubVaultService) ResolveInstanceSecret(context.Context, string) (*plugin.VaultSecret, error) {
	return nil, errors.New("stub")
}
func (s *stubVaultService) PutInstanceSecret(context.Context, plugin.PutSecretRequest) (*plugin.VaultItemMeta, error) {
	return nil, errors.New("stub")
}
func (s *stubVaultService) DeleteInstanceSecret(context.Context, string) error { return nil }
func (s *stubVaultService) ListItems(context.Context, uint, plugin.VaultFilter) ([]plugin.VaultItemMeta, error) {
	return nil, nil
}
func (s *stubVaultService) DeleteSecret(context.Context, uint, uint) error { return nil }
func (s *stubVaultService) ComputeTOTP(context.Context, uint, uint) (string, int, error) {
	return "", 0, errors.New("stub")
}

func newHTTPFixture(t *testing.T, userID, orgID uint, role string) *httpFixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&Provider{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("Test", "1.0"))
	api.UseMiddleware(func(c huma.Context, next func(huma.Context)) {
		next(huma.WithContext(c, context.Background()))
	})

	f := &httpFixture{provided: map[string]any{}, db: db}
	vs := newTestVaultService(t, db)
	f.provided[plugin.ServiceVault] = vs

	session := &plugin.TestSession{
		UserIDFn:      func(*http.Request) uint { return userID },
		OrgIDFn:       func(*http.Request) uint { return orgID },
		RequireRoleFn: func(_ *http.Request, want string) bool { return role == want },
	}
	p := New()
	p.Mount(mux, &plugin.Context{
		Huma:  api,
		DB:    db,
		Host:  &plugin.TestHost{SessionMock: session},
		Guard: func(next http.Handler) http.Handler { return next },
		Provide: func(name string, svc any) {
			f.provided[name] = svc
		},
		Lookup: func(name string) (any, bool) {
			v, ok := f.provided[name]
			return v, ok
		},
	})
	f.plugin = p

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	f.server = srv
	return f
}

func (f *httpFixture) do(t *testing.T, method, path, body string) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, f.server.URL+path, reader)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func TestProviderBodyAcceptsLongModelIDs(t *testing.T) {
	f := newHTTPFixture(t, 1, 1, "admin")
	model := strings.Repeat("m", 67)
	status, body := f.do(t, http.MethodPost, "/api/llm-gateway/providers",
		fmt.Sprintf(`{"name":"long","backend":%q,"model":%q}`, testBackend, model))
	if status != http.StatusCreated {
		t.Fatalf("create with a 67-character model = %d %v, want 201", status, body)
	}
	provider, _ := body["provider"].(map[string]any)
	if provider["model"] != model {
		t.Fatalf("model = %v, want the long id kept", provider["model"])
	}

	tooLong := strings.Repeat("m", 129)
	status, _ = f.do(t, http.MethodPost, "/api/llm-gateway/providers",
		fmt.Sprintf(`{"name":"long","backend":%q,"model":%q}`, testBackend, tooLong))
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("create with a 129-character model = %d, want 422", status)
	}
}

func TestHTTPProviderLifecycle(t *testing.T) {
	f := newHTTPFixture(t, 1, 1, "admin")

	status, list := f.do(t, http.MethodGet, "/api/llm-gateway/providers", "")
	if status != http.StatusOK {
		t.Fatalf("list = %d %v", status, list)
	}
	if got, _ := list["providers"].([]any); len(got) != 0 {
		t.Fatalf("providers = %v, want an empty list", list["providers"])
	}

	status, created := f.do(t, http.MethodPost, "/api/llm-gateway/providers",
		`{"name":"Claude","slug":"claude-main","backend":"`+testBackend+`","apiKey":"secret","model":"stub"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d %v", status, created)
	}
	provider, _ := created["provider"].(map[string]any)
	if provider["isDefault"] != true {
		t.Fatalf("created = %v, want the first provider to be the default", provider)
	}
	if provider["hasKey"] != true {
		t.Fatalf("created = %v, want hasKey", provider)
	}
	if provider["slug"] != "claude-main" {
		t.Fatalf("created = %v, want slug claude-main", provider)
	}
	if _, leaked := provider["apiKey"]; leaked {
		t.Fatalf("created = %v, want the key withheld", provider)
	}
	id := uint(provider["id"].(float64))

	status, updated := f.do(t, http.MethodPut, "/api/llm-gateway/providers/1",
		`{"name":"Claude renamed","backend":"`+testBackend+`"}`)
	if status != http.StatusOK {
		t.Fatalf("update = %d %v", status, updated)
	}
	if got, _ := updated["provider"].(map[string]any); got["name"] != "Claude renamed" {
		t.Fatalf("update = %v, want the new name", updated)
	}

	status, tested := f.do(t, http.MethodPost, "/api/llm-gateway/providers/1/test", "")
	if status != http.StatusOK {
		t.Fatalf("test = %d %v", status, tested)
	}
	if tested["ok"] != true || tested["model"] != "stub-answering" {
		t.Fatalf("test = %v, want the answering model", tested)
	}

	status, ok := f.do(t, http.MethodPost, "/api/llm-gateway/providers/1/default", "")
	if status != http.StatusOK || ok["ok"] != true {
		t.Fatalf("default = %d %v", status, ok)
	}

	gw, _ := f.provided[plugin.ServiceLLMProvider].(plugin.LLMGateway)
	if gw == nil {
		t.Fatal("Mount did not provide ServiceLLMProvider")
	}
	prov, err := gw.Provider(context.Background(), 1)
	if err != nil {
		t.Fatalf("gateway provider: %v", err)
	}
	if prov.Name() != testBackend {
		t.Fatalf("gateway backend = %q, want %q", prov.Name(), testBackend)
	}

	status, deleted := f.do(t, http.MethodDelete, "/api/llm-gateway/providers/"+strconv.FormatUint(uint64(id), 10), "")
	if status != http.StatusOK || deleted["ok"] != true {
		t.Fatalf("delete = %d %v", status, deleted)
	}
	status, list = f.do(t, http.MethodGet, "/api/llm-gateway/providers", "")
	if status != http.StatusOK {
		t.Fatalf("list after delete = %d %v", status, list)
	}
	if got, _ := list["providers"].([]any); len(got) != 0 {
		t.Fatalf("providers = %v, want none", list["providers"])
	}
}

func TestHTTPPricesAreReadOnly(t *testing.T) {
	f := newHTTPFixture(t, 1, 1, "admin")

	status, listed := f.do(t, http.MethodGet, "/api/llm-gateway/prices", "")
	if status != http.StatusOK {
		t.Fatalf("list prices = %d %v", status, listed)
	}
	prices, _ := listed["prices"].([]any)
	if len(prices) == 0 {
		t.Fatalf("prices = %v, want the bundled catalog", listed["prices"])
	}
	found := false
	for _, raw := range prices {
		row, _ := raw.(map[string]any)
		deprecatedKey := "cached" + "Input"
		if _, ok := row[deprecatedKey]; ok {
			t.Fatalf("row holds %s: %v", deprecatedKey, row)
		}
		if row["model"] != "claude-opus-4-8" || row["providerId"] != "anthropic" {
			continue
		}
		found = true
		if row["input"].(float64) != 5 || row["output"].(float64) != 25 {
			t.Fatalf("row = %v, want input 5 and output 25", row)
		}
		if row["cacheRead"].(float64) != 0.5 {
			t.Fatalf("row = %v, want cacheRead 0.5", row)
		}
		if row["cacheWrite"].(float64) != 6.25 {
			t.Fatalf("row = %v, want cacheWrite 6.25", row)
		}
		if row["displayName"] != "Claude Opus 4.8" {
			t.Fatalf("row = %v, want displayName Claude Opus 4.8", row)
		}
	}
	if !found {
		t.Fatalf("prices = %v, want claude-opus-4-8", listed["prices"])
	}

	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		if status, body := f.do(t, method, "/api/llm-gateway/prices", `{"model":"m","input":1}`); status == http.StatusOK {
			t.Fatalf("%s prices = %d %v, want no write route", method, status, body)
		}
	}

	if _, err := f.plugin.store.Price(context.Background(), 1, "stub-model"); !errors.Is(err, contracts.ErrModelUnpriced) {
		t.Fatalf("unknown model price = %v, want ErrModelUnpriced", err)
	}
}

func TestHTTPBackendsIncludePresetsAndFactories(t *testing.T) {
	f := newHTTPFixture(t, 1, 1, "admin")

	status, out := f.do(t, http.MethodGet, "/api/llm-gateway/backends", "")
	if status != http.StatusOK {
		t.Fatalf("backends = %d %v", status, out)
	}
	names, _ := out["backends"].([]any)
	found := false
	for _, name := range names {
		if name == testBackend {
			found = true
		}
	}
	if !found {
		t.Fatalf("backends = %v, want %q", names, testBackend)
	}
	presets, _ := out["presets"].([]any)
	if len(presets) < len(BuiltinPresets) {
		t.Fatalf("presets = %v, want at least %d presets", presets, len(BuiltinPresets))
	}
}

func TestHTTPRefusals(t *testing.T) {
	t.Run("signed out", func(t *testing.T) {
		f := newHTTPFixture(t, 0, 1, "admin")
		if status, body := f.do(t, http.MethodGet, "/api/llm-gateway/providers", ""); status != http.StatusUnauthorized {
			t.Fatalf("list = %d %v, want 401", status, body)
		}
	})

	t.Run("not an admin", func(t *testing.T) {
		f := newHTTPFixture(t, 1, 1, "member")
		if status, body := f.do(t, http.MethodGet, "/api/llm-gateway/providers", ""); status != http.StatusForbidden {
			t.Fatalf("list = %d %v, want 403", status, body)
		}
	})

	t.Run("no workspace", func(t *testing.T) {
		f := newHTTPFixture(t, 1, 0, "admin")
		if status, body := f.do(t, http.MethodGet, "/api/llm-gateway/providers", ""); status != http.StatusBadRequest {
			t.Fatalf("list = %d %v, want 400", status, body)
		}
	})

	t.Run("unknown backend", func(t *testing.T) {
		f := newHTTPFixture(t, 1, 1, "admin")
		status, body := f.do(t, http.MethodPost, "/api/llm-gateway/providers",
			`{"name":"x","backend":"no-such-backend"}`)
		if status != http.StatusBadRequest {
			t.Fatalf("create = %d %v, want 400", status, body)
		}
	})

	t.Run("custom without endpoints", func(t *testing.T) {
		f := newHTTPFixture(t, 1, 1, "admin")
		status, body := f.do(t, http.MethodPost, "/api/llm-gateway/providers",
			`{"name":"Custom","backend":"custom"}`)
		if status != http.StatusBadRequest {
			t.Fatalf("create custom without endpoints = %d %v, want 400", status, body)
		}
	})

	t.Run("missing provider", func(t *testing.T) {
		f := newHTTPFixture(t, 1, 1, "admin")
		for _, tc := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodPut, "/api/llm-gateway/providers/99", `{"name":"x","backend":"` + testBackend + `"}`},
			{http.MethodDelete, "/api/llm-gateway/providers/99", ""},
			{http.MethodPost, "/api/llm-gateway/providers/99/default", ""},
			{http.MethodPost, "/api/llm-gateway/providers/99/test", ""},
		} {
			if status, body := f.do(t, tc.method, tc.path, tc.body); status != http.StatusNotFound {
				t.Fatalf("%s %s = %d %v, want 404", tc.method, tc.path, status, body)
			}
		}
	})

	t.Run("another workspace's provider", func(t *testing.T) {
		f := newHTTPFixture(t, 1, 1, "admin")
		if status, body := f.do(t, http.MethodPost, "/api/llm-gateway/providers",
			`{"name":"x","backend":"`+testBackend+`"}`); status != http.StatusCreated {
			t.Fatalf("create = %d %v", status, body)
		}

		other := newHTTPFixture(t, 1, 2, "admin")
		if status, body := other.do(t, http.MethodPut, "/api/llm-gateway/providers/1",
			`{"name":"x","backend":"`+testBackend+`"}`); status != http.StatusNotFound {
			t.Fatalf("cross-workspace update = %d %v, want 404", status, body)
		}
	})
}

func TestHTTPTestRouteReportsTheVendorRefusal(t *testing.T) {
	f := newHTTPFixture(t, 1, 1, "admin")
	status, created := f.do(t, http.MethodPost, "/api/llm-gateway/providers",
		`{"name":"broken","backend":"`+failBackend+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d %v", status, created)
	}
	status, body := f.do(t, http.MethodPost, "/api/llm-gateway/providers/1/test", "")
	if status != http.StatusBadGateway {
		t.Fatalf("test = %d %v, want 502", status, body)
	}
}

func TestMountProvidesBothServices(t *testing.T) {
	f := newHTTPFixture(t, 1, 1, "admin")

	pricing, ok := f.provided[contracts.ServiceModelPricing]
	if !ok {
		t.Fatalf("services = %v, want %q", keys(f.provided), contracts.ServiceModelPricing)
	}
	gateway, ok := f.provided[plugin.ServiceLLMProvider]
	if !ok {
		t.Fatalf("services = %v, want %q", keys(f.provided), plugin.ServiceLLMProvider)
	}
	if _, ok := pricing.(contracts.ModelPricing); !ok {
		t.Fatalf("pricing service is %T, want contracts.ModelPricing", pricing)
	}
	if _, ok := gateway.(plugin.LLMGateway); !ok {
		t.Fatalf("gateway service is %T, want plugin.LLMGateway", gateway)
	}
}

func TestMountWithoutAHostStillProvidesServices(t *testing.T) {
	provided := map[string]any{}
	p := New()
	p.Mount(nil, &plugin.Context{Provide: func(name string, svc any) { provided[name] = svc }})

	pricing, _ := provided[contracts.ServiceModelPricing].(contracts.ModelPricing)
	if _, err := pricing.Price(context.Background(), 1, "m"); !errors.Is(err, contracts.ErrPricingUnavailable) {
		t.Fatalf("price without a store = %v, want ErrPricingUnavailable", err)
	}
	gw, _ := provided[plugin.ServiceLLMProvider].(plugin.LLMGateway)
	if _, err := gw.Provider(context.Background(), 1); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("provider without a store = %v, want ErrNotConfigured", err)
	}
}

func TestServiceAdaptersFailClosed(t *testing.T) {
	if _, err := (pricingService{}).Price(context.Background(), 1, "m"); !errors.Is(err, contracts.ErrPricingUnavailable) {
		t.Fatalf("pricing = %v, want ErrPricingUnavailable", err)
	}
	if _, err := (pricingService{plugin: &Plugin{}}).Price(context.Background(), 1, "m"); !errors.Is(err, contracts.ErrPricingUnavailable) {
		t.Fatalf("pricing without a store = %v, want ErrPricingUnavailable", err)
	}
	if _, err := (gatewayService{}).Provider(context.Background(), 1); !errors.Is(err, plugin.ErrLLMGatewayUnavailable) {
		t.Fatalf("gateway = %v, want ErrLLMGatewayUnavailable", err)
	}
	if _, err := (&Plugin{}).Resolve(context.Background(), 1); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("resolve without a store = %v, want ErrNotConfigured", err)
	}
}

func TestProviderFromRefusesWhatItCannotBuild(t *testing.T) {
	ctx := context.Background()

	bare := &Plugin{}
	if _, err := bare.providerFrom(ctx, &Provider{OrgID: 1, Backend: testBackend, VaultItemID: 1}); !errors.Is(err, ErrInvalidProvider) {
		t.Fatalf("no vault = %v, want ErrInvalidProvider", err)
	}

	refusing := &Plugin{pctx: &plugin.Context{
		Lookup: func(name string) (any, bool) {
			if name == plugin.ServiceVault {
				return &stubVaultService{getSecretFn: func(context.Context, uint, uint) (*plugin.VaultSecret, error) {
					return nil, errors.New("wrong key")
				}}, true
			}
			return nil, false
		},
	}}
	if _, err := refusing.providerFrom(ctx, &Provider{OrgID: 1, Backend: testBackend, VaultItemID: 1}); !errors.Is(err, ErrInvalidProvider) {
		t.Fatalf("unseal failure = %v, want ErrInvalidProvider", err)
	}

	ok := &Plugin{}
	if _, err := ok.providerFrom(ctx, &Provider{Backend: "no-such-backend"}); !errors.Is(err, ErrInvalidProvider) {
		t.Fatalf("unknown backend = %v, want ErrInvalidProvider", err)
	}

	if _, err := ok.providerFrom(ctx, &Provider{Backend: testBackend}); err != nil {
		t.Fatalf("keyless provider: %v", err)
	}
}

func TestSealRefusesWithoutAVault(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&Provider{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	s := NewStore(db)
	if _, err := s.CreateProvider(context.Background(), 1, ProviderInput{Name: "A", Backend: testBackend, APIKey: "k"}, nil); !errors.Is(err, ErrInvalidProvider) {
		t.Fatalf("create without vault = %v, want ErrInvalidProvider", err)
	}
	vs := newTestVaultService(t, db)
	row, err := s.CreateProvider(context.Background(), 1, ProviderInput{Name: "A", Backend: testBackend, APIKey: "k"}, vs)
	if err != nil {
		t.Fatalf("create with vault: %v", err)
	}
	if row.VaultItemID == 0 {
		t.Fatal("expected VaultItemID > 0")
	}
}

func TestDescribePrefixesAndEmbeddedDocs(t *testing.T) {
	p := New()
	if p.Name() != "llmgateway" {
		t.Fatalf("name = %q", p.Name())
	}
	info := p.Describe()
	if info.Core || !info.EnabledByDefault {
		t.Fatalf("info = %+v, want non-core and enabled", info)
	}
	if info.Category != plugin.CategoryAI {
		t.Fatalf("category = %q, want %q", info.Category, plugin.CategoryAI)
	}
	prefixes := p.APIPrefixes()
	if strings.Join(prefixes, ",") != "/v1/,/v1beta/,/.well-known/" {
		t.Fatalf("prefixes = %v", prefixes)
	}
	if got := p.Models(); len(got) != 1 {
		t.Fatalf("models = %v, want the provider table", got)
	}
	if err := p.Validate(context.Background(), nil); err != nil {
		t.Fatalf("validate = %v, want the embedded catalog to parse", err)
	}
	if _, err := p.HelpDocsFS().Open("docs"); err != nil {
		t.Fatalf("docs are not embedded: %v", err)
	}
	menus := p.Menus()
	if len(menus) != 1 || menus[0].Path != "/settings/gateway" || menus[0].Category != "AI" || menus[0].Area != "operations" || menus[0].Order != 10 || menus[0].RequiredRole != "admin" {
		t.Fatalf("menus = %+v, want the admin Model Gateway settings entry", menus)
	}
}

func TestHTTPRoutesReportAFailedQueryAs500(t *testing.T) {
	f := newHTTPFixture(t, 1, 1, "admin")
	sqlDB, err := f.plugin.store.db.DB()
	if err != nil {
		t.Fatalf("raw db: %v", err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/llm-gateway/providers", ""},
		{http.MethodPost, "/api/llm-gateway/providers", `{"name":"x","backend":"` + testBackend + `"}`},
		{http.MethodPut, "/api/llm-gateway/providers/1", `{"name":"x","backend":"` + testBackend + `"}`},
		{http.MethodDelete, "/api/llm-gateway/providers/1", ""},
		{http.MethodPost, "/api/llm-gateway/providers/1/default", ""},
		{http.MethodPost, "/api/llm-gateway/providers/1/test", ""},
	} {
		status, body := f.do(t, tc.method, tc.path, tc.body)
		if status != http.StatusInternalServerError {
			t.Fatalf("%s %s on a closed db = %d %v, want 500", tc.method, tc.path, status, body)
		}
		if msg, _ := body["message"].(string); strings.Contains(msg, "sql") || strings.Contains(msg, "closed") {
			t.Fatalf("%s %s message = %q, want the generic text, not the driver's", tc.method, tc.path, msg)
		}
	}
}

func TestMountWithoutAContextIsANoOp(t *testing.T) {
	p := New()
	p.Mount(nil, nil)
	if p.store != nil {
		t.Fatal("mount with no context built a store")
	}
	if p.Name() != "llmgateway" {
		t.Fatalf("name = %q", p.Name())
	}
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
