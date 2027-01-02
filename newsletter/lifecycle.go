package newsletter

import (
	"embed"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/octarq-org/octarq/server/origin"
	"github.com/octarq-org/octarq/server/plugin"
	"gorm.io/gorm"
)

//go:embed docs
var docs embed.FS

type Plugin struct {
	db              *gorm.DB
	ctx             *plugin.Context
	host            plugin.Host
	ipLimiter       *slidingWindowLimiter
	emailLimiter    *slidingWindowLimiter
	now             func() time.Time
	baseURLOverride string
}

var (
	_ plugin.Plugin                = (*Plugin)(nil)
	_ plugin.Describer             = (*Plugin)(nil)
	_ plugin.MenuProvider          = (*Plugin)(nil)
	_ plugin.HelpDocsFS            = (*Plugin)(nil)
	_ plugin.UnscopedRouteProvider = (*Plugin)(nil)
)

var (
	_ plugin.ExportFunc = (*Plugin)(nil).exportData
	_ plugin.PurgeFunc  = (*Plugin)(nil).purge
)

func New() *Plugin {
	return &Plugin{
		ipLimiter:    newSlidingWindowLimiter(10, time.Minute),
		emailLimiter: newSlidingWindowLimiter(3, time.Minute),
		now:          func() time.Time { return time.Now().UTC() },
	}
}

func (p *Plugin) Name() string { return "newsletter" }

func (p *Plugin) Describe() plugin.Info {
	return plugin.Info{
		Title:       "Newsletter",
		Description: "Email newsletter lists, double opt-in subscriptions, RFC 8058 unsubscribe, and Markdown issue broadcasts.",
		Category:    plugin.CategoryMessaging,
		Tags:        []string{"newsletter", "subscriptions", "broadcast"},
		Requires:    []string{"mail"},
	}
}

func (p *Plugin) Models() []any {
	return []any{
		&NewsletterList{},
		&NewsletterSubscriber{},
		&NewsletterIssue{},
		&NewsletterDelivery{},
	}
}

func (p *Plugin) Menus() []plugin.MenuItem {
	return []plugin.MenuItem{
		{
			ID:           "newsletter",
			Label:        "Newsletter",
			Path:         "/newsletter",
			Icon:         "send",
			Category:     "Growth & Audience",
			Area:         "operations",
			Order:        20,
			RequiredRole: "admin",
		},
	}
}

func (p *Plugin) UnscopedPrefixes() []string {
	return []string{"/api/public/newsletter/"}
}

func (p *Plugin) HelpDocsFS() fs.FS { return docs }

func (p *Plugin) Host() plugin.Host { return p.host }

func (p *Plugin) SetHost(h plugin.Host) { p.host = h }

func (p *Plugin) Mount(mux plugin.Mux, ctx *plugin.Context) {
	p.ctx = ctx
	if ctx != nil {
		p.db = ctx.DB
	}
	p.host = plugin.EnsureHost(ctx)
	if p.ipLimiter == nil {
		p.ipLimiter = newSlidingWindowLimiter(10, time.Minute)
	}
	if p.emailLimiter == nil {
		p.emailLimiter = newSlidingWindowLimiter(3, time.Minute)
	}
	if p.now == nil {
		p.now = func() time.Time { return time.Now().UTC() }
	}

	if mux != nil {
		p.registerPublicRoutes(mux)
	}
	if ctx != nil && ctx.Huma != nil {
		p.registerAdminRoutes(ctx.Huma)
	}
	if ctx != nil && ctx.Provide != nil {
		ctx.Provide(plugin.ExportServiceName("newsletter"), plugin.ExportFunc(p.exportData))
		ctx.Provide(plugin.PurgeServiceName("newsletter"), plugin.PurgeFunc(p.purge))
	}
}

func (p *Plugin) currentTime() time.Time {
	if p.now != nil {
		return p.now().UTC()
	}
	return time.Now().UTC()
}

func (p *Plugin) trustProxy() bool {
	return p.host != nil && p.host.TrustProxy()
}

func (p *Plugin) messagingSender() (plugin.MessagingHeaderSender, bool) {
	if p.ctx == nil {
		return nil, false
	}
	sender, ok := plugin.LookupAs[plugin.MessagingHeaderSender](p.ctx, plugin.ServiceMessagingSendWithHeaders)
	if !ok || sender == nil {
		return nil, false
	}
	return sender, true
}

func (p *Plugin) requireAdmin(r *http.Request) (uint, error) {
	if p.db == nil || p.host == nil || p.host.Session() == nil || r == nil {
		return 0, huma.Error401Unauthorized("authentication required")
	}
	sess := p.host.Session()
	if sess.UserID(r) == 0 {
		return 0, huma.Error401Unauthorized("authentication required")
	}
	orgID := sess.OrgID(r)
	if orgID == 0 {
		return 0, huma.Error403Forbidden("active workspace required")
	}
	if !sess.RequireRole(r, "admin") {
		return 0, huma.Error403Forbidden("admin role required")
	}
	return orgID, nil
}

func (p *Plugin) resolveBaseURL(r *http.Request) (string, bool) {
	if p.baseURLOverride != "" {
		if norm, ok := normalizeBaseURL(p.baseURLOverride); ok {
			return norm, true
		}
		return "", false
	}
	if p.host != nil && p.host.Settings() != nil {
		for _, key := range []string{"site_url", "app_url", "base_url", "public_url"} {
			if raw := strings.TrimSpace(p.host.Settings().GetGlobalSetting(key)); raw != "" {
				if norm, ok := normalizeBaseURL(raw); ok {
					return norm, true
				}
			}
		}
	}
	if r != nil && r.Host != "" && len(r.Header.Values("Host")) <= 1 && p.host != nil && p.host.Hosts() != nil {
		rawHost := strings.TrimSpace(r.Host)
		if !strings.ContainsAny(rawHost, " \t\r\n,/\\?#@\"'<>%") {
			hostOnly := rawHost
			if h, _, err := net.SplitHostPort(rawHost); err == nil {
				hostOnly = h
			}
			if hostOnly != "" && p.host.Hosts().ServesTraffic(strings.ToLower(hostOnly)) {
				scheme := "http"
				if origin.Secure(r, p.trustProxy()) {
					scheme = "https"
				}
				if norm, ok := normalizeBaseURL(scheme + "://" + rawHost); ok {
					return norm, true
				}
			}
		}
	}
	return "", false
}

func normalizeBaseURL(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return "", false
	}
	s = strings.TrimRight(s, "/")
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	return scheme + "://" + strings.ToLower(u.Host) + strings.TrimRight(u.Path, "/"), true
}

func (p *Plugin) exportData(orgID uint) map[string]any {
	if p.db == nil || orgID == 0 {
		return map[string]any{}
	}
	var lists []NewsletterList
	p.db.Where("owner_id = ?", orgID).Order("id ASC").Find(&lists)
	var subscribers []NewsletterSubscriber
	p.db.Where("owner_id = ?", orgID).Order("id ASC").Find(&subscribers)
	var issues []NewsletterIssue
	p.db.Where("owner_id = ?", orgID).Order("id ASC").Find(&issues)
	var deliveries []NewsletterDelivery
	p.db.Where("owner_id = ?", orgID).Order("id ASC").Find(&deliveries)

	listDTOs := make([]NewsletterListDTO, 0, len(lists))
	for _, l := range lists {
		var cnt int64
		p.db.Model(&NewsletterSubscriber{}).Where("owner_id = ? AND list_id = ? AND status = ?", orgID, l.ID, SubscriberStatusSubscribed).Count(&cnt)
		listDTOs = append(listDTOs, toListDTO(l, cnt))
	}
	subDTOs := make([]SubscriberDTO, 0, len(subscribers))
	for _, s := range subscribers {
		subDTOs = append(subDTOs, toSubscriberDTO(s))
	}
	issueDTOs := make([]IssueDTO, 0, len(issues))
	for _, is := range issues {
		issueDTOs = append(issueDTOs, toIssueDTO(is))
	}
	delivDTOs := make([]DeliveryDTO, 0, len(deliveries))
	for _, d := range deliveries {
		delivDTOs = append(delivDTOs, toDeliveryDTO(d))
	}

	return map[string]any{
		"lists":       listDTOs,
		"subscribers": subDTOs,
		"issues":      issueDTOs,
		"deliveries":  delivDTOs,
	}
}

func (p *Plugin) purge(orgID uint) error {
	if p.db == nil || orgID == 0 {
		return nil
	}
	return p.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("owner_id = ?", orgID).Delete(&NewsletterDelivery{}).Error; err != nil {
			return err
		}
		if err := tx.Where("owner_id = ?", orgID).Delete(&NewsletterIssue{}).Error; err != nil {
			return err
		}
		if err := tx.Where("owner_id = ?", orgID).Delete(&NewsletterSubscriber{}).Error; err != nil {
			return err
		}
		if err := tx.Where("owner_id = ?", orgID).Delete(&NewsletterList{}).Error; err != nil {
			return err
		}
		return nil
	})
}
