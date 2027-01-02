package newsletter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/glebarez/sqlite"
	"github.com/octarq-org/octarq/server/plugin"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type testOrg struct {
	ID   uint   `gorm:"primaryKey"`
	Name string `gorm:"size:255"`
	Slug string `gorm:"uniqueIndex;size:255"`
}

func (testOrg) TableName() string { return "orgs" }

type sentMail struct {
	OrgID    uint
	To       string
	Subject  string
	HTMLBody string
	TextBody string
	Headers  map[string]string
}

type mailRecorder struct {
	mu      sync.Mutex
	sent    []sentMail
	failFor map[string]error
	failAll error
}

func (m *mailRecorder) send(orgID uint, to, subject, htmlBody, textBody string, headers map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failAll != nil {
		return m.failAll
	}
	if err := m.failFor[to]; err != nil {
		return err
	}
	var hdrCopy map[string]string
	if len(headers) > 0 {
		hdrCopy = make(map[string]string, len(headers))
		for k, v := range headers {
			hdrCopy[k] = v
		}
	}
	m.sent = append(m.sent, sentMail{
		OrgID:    orgID,
		To:       to,
		Subject:  subject,
		HTMLBody: htmlBody,
		TextBody: textBody,
		Headers:  hdrCopy,
	})
	return nil
}

func (m *mailRecorder) last() (sentMail, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sent) == 0 {
		return sentMail{}, false
	}
	return m.sent[len(m.sent)-1], true
}

func (m *mailRecorder) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

type testEnv struct {
	db       *gorm.DB
	plugin   *Plugin
	mux      *http.ServeMux
	host     *plugin.TestHost
	registry *plugin.Registry
	mailer   *mailRecorder
	now      time.Time
}

func newTestEnv(t *testing.T, withMailer bool) *testEnv {
	t.Helper()
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Discard,
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}

	p := New()
	models := append([]any{&testOrg{}}, p.Models()...)
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	db.Create(&testOrg{ID: 1, Name: "Acme", Slug: "acme"})
	db.Create(&testOrg{ID: 2, Name: "Beta", Slug: "beta"})

	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("Test", "1.0.0"))
	reg := plugin.NewRegistry()
	mailer := &mailRecorder{failFor: map[string]error{}}
	if withMailer {
		reg.Provide(plugin.ServiceMessagingSendWithHeaders, plugin.MessagingHeaderSender(mailer.send))
	}

	host := &plugin.TestHost{
		SessionMock: &plugin.TestSession{
			UserIDFn: func(r *http.Request) uint {
				v, _ := strconv.ParseUint(r.Header.Get("X-User-ID"), 10, 64)
				return uint(v)
			},
			OrgIDFn: func(r *http.Request) uint {
				v, _ := strconv.ParseUint(r.Header.Get("X-Org-ID"), 10, 64)
				return uint(v)
			},
			RequireRoleFn: func(r *http.Request, min string) bool {
				role := r.Header.Get("X-Role")
				if min == "admin" {
					return role == "admin" || role == "owner"
				}
				return role != ""
			},
		},
		SettingsMock: &plugin.TestSettings{
			GetGlobalSettingFn: func(key string) string {
				if key == "site_url" {
					return "https://octarq.test"
				}
				return ""
			},
		},
	}

	ctx := &plugin.Context{
		DB:      db,
		Huma:    api,
		Host:    host,
		Lookup:  reg.Lookup,
		Provide: reg.Provide,
	}
	p.Mount(mux, ctx)

	env := &testEnv{
		db:       db,
		plugin:   p,
		mux:      mux,
		host:     host,
		registry: reg,
		mailer:   mailer,
		now:      time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC),
	}
	p.now = func() time.Time { return env.now }
	return env
}

func (e *testEnv) doAdmin(method, path string, body any, userID, orgID uint, role string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = "octarq.test"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if userID > 0 {
		req.Header.Set("X-User-ID", strconv.FormatUint(uint64(userID), 10))
	}
	if orgID > 0 {
		req.Header.Set("X-Org-ID", strconv.FormatUint(uint64(orgID), 10))
	}
	if role != "" {
		req.Header.Set("X-Role", role)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}
