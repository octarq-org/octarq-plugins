package links

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/octarq-org/octarq/server/plugin"
)

type fakeQuotaChecker struct {
	err error
}

func (f fakeQuotaChecker) Check(_ context.Context, _ uint, _ string, _ int64) error {
	return f.err
}

func withQuotaChecker(p *Plugin, checker plugin.QuotaChecker) {
	p.ctx = &plugin.Context{
		Lookup: func(name string) (any, bool) {
			if name == plugin.ServiceQuotaChecker && checker != nil {
				return checker, true
			}
			return nil, false
		},
	}
}

func statusOf(t *testing.T, err error) int {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got nil")
		return 0
	}
	se, ok := err.(huma.StatusError)
	if !ok {
		t.Fatalf("expected huma.StatusError, got %T: %v", err, err)
	}
	return se.GetStatus()
}

func TestCreateLinkQuotaAllowedCreates(t *testing.T) {
	t.Parallel()
	p, mkCtx := setupFullLinksTestDB(t)
	withQuotaChecker(p, fakeQuotaChecker{})

	out, err := p.createLink(context.Background(), &CreateLinkInput{
		Ctx:  mkCtx(httptest.NewRequest(http.MethodPost, "/api/links", nil)),
		Body: linkDTO{Slug: "allowed", Target: "https://example.com"},
	})
	if err != nil {
		t.Fatalf("createLink with allowing checker: %v", err)
	}
	if out == nil || out.Body.ID == 0 {
		t.Fatal("expected a created link, got zero output")
	}
	var n int64
	p.db.Model(&Link{}).Where("owner_id = ?", 1).Count(&n)
	if n != 1 {
		t.Errorf("expected 1 link row, got %d", n)
	}
}

func TestCreateLinkNoQuotaCheckerRefusesWith402(t *testing.T) {
	t.Parallel()
	p, mkCtx := setupFullLinksTestDB(t)
	p.ctx = nil

	_, err := p.createLink(context.Background(), &CreateLinkInput{
		Ctx:  mkCtx(httptest.NewRequest(http.MethodPost, "/api/links", nil)),
		Body: linkDTO{Slug: "no-quota", Target: "https://example.com"},
	})
	if got := statusOf(t, err); got != http.StatusPaymentRequired {
		t.Fatalf("want 402, got %d (%v)", got, err)
	}
	var n int64
	p.db.Model(&Link{}).Where("owner_id = ?", 1).Count(&n)
	if n != 0 {
		t.Errorf("missing checker still wrote %d rows; want 0", n)
	}
}

func TestCreateLinkQuotaExceededBlocksAndWritesNothing(t *testing.T) {
	t.Parallel()
	p, mkCtx := setupFullLinksTestDB(t)
	withQuotaChecker(p, fakeQuotaChecker{err: plugin.ErrQuotaExceeded})

	_, err := p.createLink(context.Background(), &CreateLinkInput{
		Ctx:  mkCtx(httptest.NewRequest(http.MethodPost, "/api/links", nil)),
		Body: linkDTO{Slug: "blocked", Target: "https://example.com"},
	})
	if got := statusOf(t, err); got != http.StatusTooManyRequests {
		t.Fatalf("want 429, got %d (%v)", got, err)
	}
	var n int64
	p.db.Model(&Link{}).Where("owner_id = ?", 1).Count(&n)
	if n != 0 {
		t.Errorf("blocked createLink still wrote %d rows; want 0", n)
	}
}

func TestCreateLinkQuotaUnavailableIs402(t *testing.T) {
	t.Parallel()
	p, mkCtx := setupFullLinksTestDB(t)
	withQuotaChecker(p, fakeQuotaChecker{err: plugin.ErrQuotaUnavailable})

	_, err := p.createLink(context.Background(), &CreateLinkInput{
		Ctx:  mkCtx(httptest.NewRequest(http.MethodPost, "/api/links", nil)),
		Body: linkDTO{Slug: "upgrade-me", Target: "https://example.com"},
	})
	if got := statusOf(t, err); got != http.StatusPaymentRequired {
		t.Fatalf("want 402, got %d (%v)", got, err)
	}
	var n int64
	p.db.Model(&Link{}).Where("owner_id = ?", 1).Count(&n)
	if n != 0 {
		t.Errorf("402 refusal still wrote %d rows; want 0", n)
	}
}

func TestQuickCreateLinkQuotaExceededBlocks(t *testing.T) {
	t.Parallel()
	p, mkCtx := setupFullLinksTestDB(t)
	withQuotaChecker(p, fakeQuotaChecker{err: plugin.ErrQuotaExceeded})

	_, err := p.quickCreateLink(context.Background(), &QuickCreateLinkInput{
		Ctx:  mkCtx(httptest.NewRequest(http.MethodPost, "/api/links/quick", nil)),
		Body: QuickCreateLinkBody{URL: "https://example.com"},
	})
	if got := statusOf(t, err); got != http.StatusTooManyRequests {
		t.Fatalf("want 429, got %d (%v)", got, err)
	}
	var n int64
	p.db.Model(&Link{}).Where("owner_id = ?", 1).Count(&n)
	if n != 0 {
		t.Errorf("blocked quickCreateLink still wrote %d rows; want 0", n)
	}
}

func TestQuickCreateLinkQuotaUnavailableIs402(t *testing.T) {
	t.Parallel()
	p, mkCtx := setupFullLinksTestDB(t)
	withQuotaChecker(p, fakeQuotaChecker{err: plugin.ErrQuotaUnavailable})

	_, err := p.quickCreateLink(context.Background(), &QuickCreateLinkInput{
		Ctx:  mkCtx(httptest.NewRequest(http.MethodPost, "/api/links/quick", nil)),
		Body: QuickCreateLinkBody{URL: "https://example.com"},
	})
	if got := statusOf(t, err); got != http.StatusPaymentRequired {
		t.Fatalf("want 402, got %d (%v)", got, err)
	}
	var n int64
	p.db.Model(&Link{}).Where("owner_id = ?", 1).Count(&n)
	if n != 0 {
		t.Errorf("402 refusal still wrote %d rows; want 0", n)
	}
}

func TestQuickCreateLinkNoQuotaCheckerRefusesWith402(t *testing.T) {
	t.Parallel()
	p, mkCtx := setupFullLinksTestDB(t)
	p.ctx = nil

	_, err := p.quickCreateLink(context.Background(), &QuickCreateLinkInput{
		Ctx:  mkCtx(httptest.NewRequest(http.MethodPost, "/api/links/quick", nil)),
		Body: QuickCreateLinkBody{URL: "https://example.com"},
	})
	if got := statusOf(t, err); got != http.StatusPaymentRequired {
		t.Fatalf("want 402, got %d (%v)", got, err)
	}
	var n int64
	p.db.Model(&Link{}).Where("owner_id = ?", 1).Count(&n)
	if n != 0 {
		t.Errorf("missing checker still wrote %d rows; want 0", n)
	}
}

func TestCreateLinkNilLookupRefusesWith402(t *testing.T) {
	t.Parallel()
	p, mkCtx := setupFullLinksTestDB(t)
	p.ctx = &plugin.Context{}

	_, err := p.createLink(context.Background(), &CreateLinkInput{
		Ctx:  mkCtx(httptest.NewRequest(http.MethodPost, "/api/links", nil)),
		Body: linkDTO{Slug: "nil-lookup", Target: "https://example.com"},
	})
	if got := statusOf(t, err); got != http.StatusPaymentRequired {
		t.Fatalf("nil Lookup must refuse with 402, got %d (%v)", got, err)
	}
	var n int64
	p.db.Model(&Link{}).Where("owner_id = ?", 1).Count(&n)
	if n != 0 {
		t.Errorf("nil Lookup refusal still wrote %d rows; want 0", n)
	}
}

func TestCreateDeclarativeLinkNoQuotaCheckerRefusesWith402(t *testing.T) {
	t.Parallel()
	p, _ := setupFullLinksTestDB(t)
	p.ctx = nil

	_, err := p.createDeclarativeLink(plugin.WithOrgID(context.Background(), 1), DeclarativeLinkInput{
		Slug:        "decl-no-quota",
		Destination: "https://example.com",
	})
	if got := statusOf(t, err); got != http.StatusPaymentRequired {
		t.Fatalf("want 402, got %d (%v)", got, err)
	}
	var n int64
	p.db.Model(&Link{}).Where("owner_id = ?", 1).Count(&n)
	if n != 0 {
		t.Errorf("missing checker still wrote %d rows; want 0", n)
	}
}

func TestMCPCreateLinkNoQuotaCheckerRefusesWith402(t *testing.T) {
	t.Parallel()
	p, _ := setupFullLinksTestDB(t)
	p.ctx = nil

	_, _, err := p.mcpCreateLink(plugin.WithOrgID(context.Background(), 1), nil, createLinkInput{
		Slug:   "mcp-no-quota",
		Target: "https://example.com",
	})
	if got := statusOf(t, err); got != http.StatusPaymentRequired {
		t.Fatalf("want 402, got %d (%v)", got, err)
	}
	var n int64
	p.db.Model(&Link{}).Where("owner_id = ?", 1).Count(&n)
	if n != 0 {
		t.Errorf("missing checker still wrote %d rows; want 0", n)
	}
}

func TestCreateLinkServiceNoQuotaCheckerRefuses(t *testing.T) {
	t.Parallel()
	p, _ := setupFullLinksTestDB(t)
	p.ctx = nil

	_, err := p.CreateLink(context.Background(), 1, "https://example.com")
	if !errors.Is(err, plugin.ErrQuotaUnavailable) {
		t.Fatalf("want ErrQuotaUnavailable, got %v", err)
	}
	var n int64
	p.db.Model(&Link{}).Where("owner_id = ?", 1).Count(&n)
	if n != 0 {
		t.Errorf("missing checker still wrote %d rows; want 0", n)
	}
}
