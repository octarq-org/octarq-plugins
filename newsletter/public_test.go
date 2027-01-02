package newsletter

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/octarq-org/octarq/server/plugin"
)

func TestPublicSubscribeOptionsAndCORS(t *testing.T) {
	env := newTestEnv(t, true)
	env.db.Create(&NewsletterList{
		OwnerID:        1,
		ListKey:        "updates",
		Name:           "Product Updates",
		AllowedOrigins: `["https://blog.example.com"]`,
		DoubleOptIn:    true,
		Status:         ListStatusActive,
	})
	env.db.Create(&NewsletterList{
		OwnerID:        1,
		ListKey:        "paused",
		Name:           "Paused",
		AllowedOrigins: `["https://blog.example.com"]`,
		DoubleOptIn:    true,
		Status:         ListStatusInactive,
	})

	req := httptest.NewRequest(http.MethodOptions, "/api/public/newsletter/acme/updates/subscribe", nil)
	req.Header.Set("Origin", "https://BLOG.example.com/")
	rec := httptest.NewRecorder()
	env.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for exact origin match, got %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://BLOG.example.com" {
		t.Fatalf("unexpected ACAO header: %q", got)
	}
	if got := rec.Header().Get("Vary"); !strings.Contains(got, "Origin") {
		t.Fatalf("expected Vary: Origin, got %q", got)
	}

	reqBad := httptest.NewRequest(http.MethodOptions, "/api/public/newsletter/acme/updates/subscribe", nil)
	reqBad.Header.Set("Origin", "https://evil.example.com")
	recBad := httptest.NewRecorder()
	env.mux.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed origin, got %d", recBad.Code)
	}
	if recBad.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("must not echo ACAO on 403")
	}

	reqNoOrigin := httptest.NewRequest(http.MethodOptions, "/api/public/newsletter/acme/updates/subscribe", nil)
	recNoOrigin := httptest.NewRecorder()
	env.mux.ServeHTTP(recNoOrigin, reqNoOrigin)
	if recNoOrigin.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when Origin missing on OPTIONS, got %d", recNoOrigin.Code)
	}

	reqInactive := httptest.NewRequest(http.MethodOptions, "/api/public/newsletter/acme/paused/subscribe", nil)
	reqInactive.Header.Set("Origin", "https://blog.example.com")
	recInactive := httptest.NewRecorder()
	env.mux.ServeHTTP(recInactive, reqInactive)
	if recInactive.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for inactive list, got %d", recInactive.Code)
	}

	reqMissingOrg := httptest.NewRequest(http.MethodOptions, "/api/public/newsletter/missing/updates/subscribe", nil)
	reqMissingOrg.Header.Set("Origin", "https://blog.example.com")
	recMissingOrg := httptest.NewRecorder()
	env.mux.ServeHTTP(recMissingOrg, reqMissingOrg)
	if recMissingOrg.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown org, got %d", recMissingOrg.Code)
	}
}

func TestSecurityFixesUTF8HostAndRollback(t *testing.T) {
	if got := truncateString("你好世界测试", 3); got != "你好世" {
		t.Fatalf("truncateString UTF-8 = %q, want %q", got, "你好世")
	}

	env := newTestEnv(t, true)
	env.plugin.baseURLOverride = ""
	origHost := env.plugin.host
	env.plugin.host = &plugin.TestHost{}
	spoofReq := httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/updates/subscribe", nil)
	spoofReq.Host = "evil.example"
	if got, ok := env.plugin.resolveBaseURL(spoofReq); ok || got != "" {
		t.Fatalf("resolveBaseURL must reject untrusted Host, got (%q, %v)", got, ok)
	}
	env.plugin.host = origHost

	env.plugin.baseURLOverride = "https://news.acme.test"
	env.db.Create(&NewsletterList{
		OwnerID:        1,
		ListKey:        "updates",
		Name:           "Updates",
		AllowedOrigins: `["https://blog.example.com"]`,
		DoubleOptIn:    true,
		Status:         ListStatusActive,
	})
	unsubTok, _ := generateRandomToken()
	env.db.Create(&NewsletterSubscriber{
		OwnerID:    1,
		ListID:     1,
		Email:      "stay-unsub@example.com",
		Status:     SubscriberStatusUnsubscribed,
		UnsubToken: unsubTok,
	})
	bouncedTok, _ := generateRandomToken()
	env.db.Create(&NewsletterSubscriber{
		OwnerID:    1,
		ListID:     1,
		Email:      "stay-bounced@example.com",
		Status:     SubscriberStatusBounced,
		UnsubToken: bouncedTok,
	})

	env.mailer.failAll = errors.New("smtp down")
	body := `{"email":"stay-unsub@example.com","source":"footer"}`
	req := httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/updates/subscribe", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://blog.example.com")
	rec := httptest.NewRecorder()
	env.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on send failure, got %d", rec.Code)
	}
	var after NewsletterSubscriber
	env.db.Where("email = ?", "stay-unsub@example.com").First(&after)
	if after.Status != SubscriberStatusUnsubscribed || after.Source != "" {
		t.Fatalf("send failure mutated subscriber: %+v", after)
	}

	env.mailer.failAll = nil
	bodyBounced := `{"email":"stay-bounced@example.com"}`
	reqBounced := httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/updates/subscribe", strings.NewReader(bodyBounced))
	reqBounced.Header.Set("Content-Type", "application/json")
	reqBounced.Header.Set("Origin", "https://blog.example.com")
	recBounced := httptest.NewRecorder()
	env.mux.ServeHTTP(recBounced, reqBounced)
	if recBounced.Code != http.StatusAccepted {
		t.Fatalf("expected non-enumerating 202 for bounced, got %d", recBounced.Code)
	}
	var afterBounced NewsletterSubscriber
	env.db.Where("email = ?", "stay-bounced@example.com").First(&afterBounced)
	if afterBounced.Status != SubscriberStatusBounced {
		t.Fatalf("bounced subscriber must remain bounced, got %q", afterBounced.Status)
	}
}

func TestPublicSubscribeDoubleOptInConfirmAndUnsubscribe(t *testing.T) {
	env := newTestEnv(t, true)
	list := NewsletterList{
		OwnerID:        1,
		ListKey:        "weekly",
		Name:           "Weekly Digest",
		AllowedOrigins: `["https://site.example.com"]`,
		DoubleOptIn:    true,
		Status:         ListStatusActive,
	}
	env.db.Create(&list)

	body := `{"email":"Reader@Example.com","source":"footer"}`
	req := httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/weekly/subscribe", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://site.example.com")
	req.RemoteAddr = "198.51.100.10:1234"
	rec := httptest.NewRecorder()
	env.mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d body=%s", rec.Code, rec.Body.String())
	}
	var resp map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["message"] != "Check your email to confirm your subscription." {
		t.Fatalf("unexpected non-enumerating message: %q", resp["message"])
	}

	sent, ok := env.mailer.last()
	if !ok {
		t.Fatal("expected confirmation email to be dispatched")
	}
	if sent.To != "reader@example.com" {
		t.Fatalf("expected lowercased email, got %q", sent.To)
	}

	tokenRe := regexp.MustCompile(`/api/public/newsletter/confirm\?token=([A-Za-z0-9_-]+)`)
	matches := tokenRe.FindStringSubmatch(sent.TextBody)
	if len(matches) != 2 {
		t.Fatalf("confirm token not found in email body: %s", sent.TextBody)
	}
	rawToken := matches[1]

	var sub NewsletterSubscriber
	if err := env.db.Where("owner_id = 1 AND list_id = ? AND email = ?", list.ID, "reader@example.com").First(&sub).Error; err != nil {
		t.Fatalf("subscriber not persisted: %v", err)
	}
	if sub.Status != SubscriberStatusPending {
		t.Fatalf("expected pending status, got %q", sub.Status)
	}
	if sub.ConfirmTokenHash == rawToken || sub.ConfirmTokenHash != sha256Hex(rawToken) {
		t.Fatalf("confirm token must be stored as SHA-256 hex digest")
	}

	confirmReq := httptest.NewRequest(http.MethodGet, "/api/public/newsletter/confirm?token="+url.QueryEscape(rawToken), nil)
	confirmRec := httptest.NewRecorder()
	env.mux.ServeHTTP(confirmRec, confirmReq)
	if confirmRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on confirm, got %d", confirmRec.Code)
	}
	if confirmRec.Header().Get("Cache-Control") != "no-store" || confirmRec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("missing security headers on confirm: %+v", confirmRec.Header())
	}
	if !strings.Contains(confirmRec.Body.String(), "Your subscription is confirmed.") {
		t.Fatalf("unexpected confirm body: %s", confirmRec.Body.String())
	}

	replayRec := httptest.NewRecorder()
	env.mux.ServeHTTP(replayRec, httptest.NewRequest(http.MethodGet, "/api/public/newsletter/confirm?token="+url.QueryEscape(rawToken), nil))
	if replayRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on replayed confirm token, got %d", replayRec.Code)
	}

	env.db.First(&sub, sub.ID)
	if sub.Status != SubscriberStatusSubscribed || sub.SubscribedAt == nil || sub.ConfirmTokenHash != "" {
		t.Fatalf("subscriber not confirmed cleanly: %+v", sub)
	}

	dupReq := httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/weekly/subscribe", strings.NewReader(body))
	dupReq.Header.Set("Content-Type", "application/json")
	dupReq.Header.Set("Origin", "https://site.example.com")
	dupReq.RemoteAddr = "198.51.100.11:1234"
	dupRec := httptest.NewRecorder()
	env.mux.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for already subscribed email, got %d", dupRec.Code)
	}
	env.db.First(&sub, sub.ID)
	if sub.Status != SubscriberStatusSubscribed {
		t.Fatalf("already subscribed member must not be downgraded, got %q", sub.Status)
	}

	unsubPostReq := httptest.NewRequest(
		http.MethodPost,
		"/api/public/newsletter/unsubscribe?token="+url.QueryEscape(sub.UnsubToken),
		strings.NewReader("List-Unsubscribe=One-Click"),
	)
	unsubPostReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	unsubPostRec := httptest.NewRecorder()
	env.mux.ServeHTTP(unsubPostRec, unsubPostReq)
	if unsubPostRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on RFC 8058 POST unsubscribe, got %d", unsubPostRec.Code)
	}
	if unsubPostRec.Header().Get("Cache-Control") != "no-store" || unsubPostRec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("missing no-store/no-referrer headers on unsubscribe")
	}
	if !strings.Contains(unsubPostRec.Body.String(), `"unsubscribed":true`) {
		t.Fatalf("unexpected POST unsubscribe body: %s", unsubPostRec.Body.String())
	}

	env.db.First(&sub, sub.ID)
	if sub.Status != SubscriberStatusUnsubscribed || sub.UnsubscribedAt == nil {
		t.Fatalf("expected unsubscribed status, got %+v", sub)
	}

	unsubGetRec := httptest.NewRecorder()
	env.mux.ServeHTTP(unsubGetRec, httptest.NewRequest(http.MethodGet, "/api/public/newsletter/unsubscribe?token="+url.QueryEscape(sub.UnsubToken), nil))
	if unsubGetRec.Code != http.StatusOK || !strings.Contains(unsubGetRec.Body.String(), "You are unsubscribed.") {
		t.Fatalf("expected 200 HTML on GET unsubscribe, got %d %s", unsubGetRec.Code, unsubGetRec.Body.String())
	}

	badUnsubRec := httptest.NewRecorder()
	env.mux.ServeHTTP(badUnsubRec, httptest.NewRequest(http.MethodPost, "/api/public/newsletter/unsubscribe?token=does-not-exist", nil))
	if badUnsubRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on invalid unsubscribe token, got %d", badUnsubRec.Code)
	}
}

func TestPublicConfirmExpiredToken(t *testing.T) {
	env := newTestEnv(t, true)
	env.db.Create(&NewsletterList{
		OwnerID:        1,
		ListKey:        "news",
		Name:           "News",
		AllowedOrigins: `["https://site.example.com"]`,
		DoubleOptIn:    true,
		Status:         ListStatusActive,
	})

	req := httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/news/subscribe", strings.NewReader(`{"email":"exp@example.com"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	env.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", rec.Code)
	}

	sent, _ := env.mailer.last()
	tokenRe := regexp.MustCompile(`/api/public/newsletter/confirm\?token=([A-Za-z0-9_-]+)`)
	rawToken := tokenRe.FindStringSubmatch(sent.TextBody)[1]

	env.now = env.now.Add(25 * time.Hour)
	confirmRec := httptest.NewRecorder()
	env.mux.ServeHTTP(confirmRec, httptest.NewRequest(http.MethodGet, "/api/public/newsletter/confirm?token="+url.QueryEscape(rawToken), nil))
	if confirmRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for expired token, got %d", confirmRec.Code)
	}
}

func TestPublicSubscribeGuardsAndRateLimits(t *testing.T) {
	envNoMail := newTestEnv(t, false)
	envNoMail.db.Create(&NewsletterList{
		OwnerID:        1,
		ListKey:        "doi",
		Name:           "DOI",
		AllowedOrigins: `["https://site.example.com"]`,
		DoubleOptIn:    true,
		Status:         ListStatusActive,
	})
	rec503 := httptest.NewRecorder()
	envNoMail.mux.ServeHTTP(rec503, httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/doi/subscribe", strings.NewReader(`{"email":"a@example.com"}`)))
	if rec503.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when mail sender unavailable for double opt-in, got %d", rec503.Code)
	}

	env := newTestEnv(t, true)
	env.db.Create(&NewsletterList{
		OwnerID:        1,
		ListKey:        "direct",
		Name:           "Direct",
		AllowedOrigins: `["https://site.example.com"]`,
		DoubleOptIn:    false,
		Status:         ListStatusActive,
	})

	oversized := append([]byte(`{"email":"a@example.com","source":"`), bytes.Repeat([]byte("a"), 9000)...)
	oversized = append(oversized, []byte(`"}`)...)
	rec413 := httptest.NewRecorder()
	env.mux.ServeHTTP(rec413, httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/direct/subscribe", bytes.NewReader(oversized)))
	if rec413.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized body, got %d", rec413.Code)
	}

	rec422 := httptest.NewRecorder()
	env.mux.ServeHTTP(rec422, httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/direct/subscribe", strings.NewReader(`{"email":"not-an-email"}`)))
	if rec422.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid email, got %d", rec422.Code)
	}

	for i := 0; i < 3; i++ {
		r := httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/direct/subscribe", strings.NewReader(`{"email":"repeat@example.com"}`))
		r.RemoteAddr = "203.0.113." + string(rune('1'+i)) + ":1234"
		w := httptest.NewRecorder()
		env.mux.ServeHTTP(w, r)
		if w.Code != http.StatusAccepted {
			t.Fatalf("attempt %d: expected 202, got %d", i+1, w.Code)
		}
	}
	r4 := httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/direct/subscribe", strings.NewReader(`{"email":"repeat@example.com"}`))
	r4.RemoteAddr = "203.0.113.9:1234"
	w4 := httptest.NewRecorder()
	env.mux.ServeHTTP(w4, r4)
	if w4.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 4th same-email request in 1m, got %d", w4.Code)
	}

	env.host.TrustProxyVal = true
	for i := 0; i < 10; i++ {
		payload := `{"email":"u` + string(rune('a'+i)) + `@example.com"}`
		r := httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/direct/subscribe", strings.NewReader(payload))
		r.RemoteAddr = "10.0.0.1:443"
		r.Header.Set("X-Forwarded-For", "198.51.100.77, 10.0.0.1")
		w := httptest.NewRecorder()
		env.mux.ServeHTTP(w, r)
		if w.Code != http.StatusAccepted {
			t.Fatalf("ip attempt %d: expected 202, got %d", i+1, w.Code)
		}
	}
	r11 := httptest.NewRequest(http.MethodPost, "/api/public/newsletter/acme/direct/subscribe", strings.NewReader(`{"email":"ux@example.com"}`))
	r11.RemoteAddr = "10.0.0.2:443"
	r11.Header.Set("X-Forwarded-For", "198.51.100.77")
	w11 := httptest.NewRecorder()
	env.mux.ServeHTTP(w11, r11)
	if w11.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 11th request from same XFF IP, got %d", w11.Code)
	}
}
