package llmgateway

import (
	"context"
	"embed"
	"io/fs"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/octarq-org/octarq-plugins/contracts"
	"github.com/octarq-org/octarq/server/plugin"
)

//go:embed docs
var docs embed.FS

type Plugin struct {
	store      *Store
	pctx       *plugin.Context
	clientOnce sync.Once
	httpClient *http.Client
}

var (
	_ plugin.Plugin            = (*Plugin)(nil)
	_ plugin.Describer         = (*Plugin)(nil)
	_ plugin.HelpDocsFS        = (*Plugin)(nil)
	_ plugin.Validator         = (*Plugin)(nil)
	_ plugin.Starter           = (*Plugin)(nil)
	_ plugin.APIPrefixProvider = (*Plugin)(nil)
	_ plugin.MenuProvider      = (*Plugin)(nil)
)

func New() *Plugin {
	return &Plugin{httpClient: newTunedHTTPClient()}
}

func newTunedHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          1024,
		MaxIdleConnsPerHost:   256,
		MaxConnsPerHost:       0,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 0,
	}
	return &http.Client{Transport: transport}
}

func (p *Plugin) client() *http.Client {
	if p != nil && p.httpClient != nil {
		return p.httpClient
	}
	if p != nil {
		p.clientOnce.Do(func() {
			p.httpClient = newTunedHTTPClient()
		})
		return p.httpClient
	}
	return newTunedHTTPClient()
}

func (p *Plugin) Name() string { return "llmgateway" }

func (p *Plugin) Describe() plugin.Info {
	return plugin.Info{
		Title:            "LLM Gateway",
		Description:      "Configure the model backends of the workspace. Model prices come from the bundled pricing dataset.",
		Category:         plugin.CategoryAI,
		Icon:             "brain",
		Core:             false,
		EnabledByDefault: true,
	}
}

func (p *Plugin) APIPrefixes() []string {
	return []string{"/v1/", "/v1beta/", "/.well-known/"}
}

func (p *Plugin) Models() []any {
	return []any{&Provider{}}
}

func (p *Plugin) Validate(ctx context.Context, host plugin.Host) error {
	seed, err := initSeedCatalog()
	if err != nil {
		return err
	}
	replaceCatalog(seed)
	return nil
}

func (p *Plugin) Start(ctx context.Context) {
	startPricingRefresher(ctx)
}

func (p *Plugin) Mount(mux plugin.Mux, ctx *plugin.Context) {
	if ctx == nil {
		return
	}
	p.pctx = ctx
	if p.httpClient == nil {
		p.httpClient = newTunedHTTPClient()
	}
	if ctx.DB != nil {
		p.store = NewStore(ctx.DB)
	}
	if ctx.Provide != nil {
		ctx.Provide(contracts.ServiceModelPricing, pricingService{plugin: p})
		ctx.Provide(plugin.ServiceLLMProvider, gatewayService{plugin: p})
	}
	p.registerRoutes(ctx)
	p.registerAgentRoutes(mux, ctx)
}

func (p *Plugin) Menus() []plugin.MenuItem {
	return []plugin.MenuItem{
		{
			ID: "gateway", Label: "Model Gateway", Path: "/settings/gateway", Icon: "brain",
			Category: "Workspace", Area: "settings", Order: 10, RequiredRole: "admin",
		},
	}
}

func (p *Plugin) HelpDocsFS() fs.FS { return docs }
