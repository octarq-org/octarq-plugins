package passkey

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"net/http"

	"github.com/octarq-org/octarq/server/plugin"
	"gorm.io/gorm"
)

//go:embed docs
var docsFS embed.FS

type Plugin struct {
	ctx  *plugin.Context
	host plugin.Host
	db   *gorm.DB
}

func New() *Plugin {
	return &Plugin{}
}

func (*Plugin) Name() string { return "passkey" }

func (*Plugin) Describe() plugin.Info {
	return plugin.Info{
		Title:            "Passkeys",
		Description:      "WebAuthn passkey sign-in and personal passkey credential management.",
		Core:             false,
		EnabledByDefault: true,
	}
}

func (*Plugin) Models() []any {
	return []any{&PasskeyCredential{}}
}

func (*Plugin) UnscopedPrefixes() []string {
	return []string{"/api/auth/passkey/"}
}

func (*Plugin) APIPrefixes() []string {
	return []string{"/api/auth/passkey/", "/api/passkey/"}
}

func (*Plugin) Menus() []plugin.MenuItem {
	return []plugin.MenuItem{
		{
			ID: "passkey", Label: "Passkeys", Path: "/personal/passkeys", Icon: "key-round",
			Category: "Accounts", Area: "personal", Order: 25,
		},
	}
}

func (*Plugin) HelpDocsFS() fs.FS {
	return docsFS
}

func (*Plugin) Start(ctx context.Context) {
	<-ctx.Done()
}

func (p *Plugin) Validate(ctx context.Context, host plugin.Host) error {
	if host == nil {
		return errors.New("passkey: host runtime is required")
	}
	if p.ctx == nil || p.db == nil {
		return errors.New("passkey: database is required")
	}
	if p.ctx.Cache == nil {
		return errors.New("passkey: cache is required")
	}
	return nil
}

func (p *Plugin) Mount(mux plugin.Mux, ctx *plugin.Context) {
	p.ctx = ctx
	p.host = plugin.EnsureHost(ctx)
	if ctx != nil {
		p.db = ctx.DB
		if ctx.RegisterAuthMethod != nil {
			ctx.RegisterAuthMethod(plugin.AuthMethod{
				ID:        "passkey",
				Label:     "Passkey",
				IconKey:   "key",
				Available: func() bool { return true },
			})
		}
	}
	if mux == nil {
		return
	}

	mux.HandleFunc("POST /api/auth/passkey/login/begin", p.loginBegin)
	mux.HandleFunc("POST /api/auth/passkey/login/finish", p.loginFinish)

	if ctx == nil || ctx.Guard == nil {
		return
	}
	guard := func(h http.Handler) http.Handler { return ctx.Guard(h) }
	mux.Handle("GET /api/passkey/credentials", guard(http.HandlerFunc(p.listCredentials)))
	mux.Handle("POST /api/passkey/credentials/register/begin", guard(http.HandlerFunc(p.registerBegin)))
	mux.Handle("POST /api/passkey/credentials/register/finish", guard(http.HandlerFunc(p.registerFinish)))
	mux.Handle("DELETE /api/passkey/credentials/{id}", guard(http.HandlerFunc(p.deleteCredential)))
}

var (
	_ plugin.Plugin                = (*Plugin)(nil)
	_ plugin.Describer             = (*Plugin)(nil)
	_ plugin.MenuProvider          = (*Plugin)(nil)
	_ plugin.HelpDocsFS            = (*Plugin)(nil)
	_ plugin.Validator             = (*Plugin)(nil)
	_ plugin.Starter               = (*Plugin)(nil)
	_ plugin.UnscopedRouteProvider = (*Plugin)(nil)
	_ plugin.APIPrefixProvider     = (*Plugin)(nil)
)
