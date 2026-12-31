package passkey

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/octarq-org/octarq/server/plugin"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type memCacheEntry struct {
	data      []byte
	expiresAt time.Time
}

type memScopedCache struct {
	mu      sync.Mutex
	entries map[string]memCacheEntry
	failErr error
}

func newMemScopedCache() *memScopedCache {
	return &memScopedCache{entries: make(map[string]memCacheEntry)}
}

func (c *memScopedCache) Get(_ context.Context, key string, dest any) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failErr != nil {
		return false, c.failErr
	}
	e, ok := c.entries[key]
	if !ok || time.Now().After(e.expiresAt) {
		delete(c.entries, key)
		return false, nil
	}
	if err := json.Unmarshal(e.data, dest); err != nil {
		return false, err
	}
	return true, nil
}

func (c *memScopedCache) Set(_ context.Context, key string, val any, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failErr != nil {
		return c.failErr
	}
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	c.entries[key] = memCacheEntry{data: b, expiresAt: time.Now().Add(ttl)}
	return nil
}

func (c *memScopedCache) Delete(_ context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.failErr != nil {
		return c.failErr
	}
	delete(c.entries, key)
	return nil
}

func (c *memScopedCache) InvalidateTag(_ context.Context, _ string) error {
	return nil
}

type testUserTable struct {
	ID    uint   `gorm:"primaryKey"`
	Email string `gorm:"uniqueIndex"`
}

func (testUserTable) TableName() string { return "users" }

type testEnv struct {
	p           *Plugin
	mux         *http.ServeMux
	db          *gorm.DB
	cache       *memScopedCache
	authMethods []plugin.AuthMethod
	audits      []string
	loginFn     func(w http.ResponseWriter, r *http.Request, userID uint, method string) (bool, error)
}

func setupPasskeyTest(t *testing.T) *testEnv {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	p := New()
	modelsToMigrate := append([]any{&testUserTable{}}, p.Models()...)
	if err := db.AutoMigrate(modelsToMigrate...); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	if err := db.Create(&testUserTable{ID: 1, Email: "alice@example.com"}).Error; err != nil {
		t.Fatalf("seed user 1: %v", err)
	}
	if err := db.Create(&testUserTable{ID: 2, Email: "bob@example.com"}).Error; err != nil {
		t.Fatalf("seed user 2: %v", err)
	}

	env := &testEnv{
		p:     p,
		mux:   http.NewServeMux(),
		db:    db,
		cache: newMemScopedCache(),
	}
	env.loginFn = func(w http.ResponseWriter, r *http.Request, userID uint, method string) (bool, error) {
		http.SetCookie(w, &http.Cookie{Name: "octarq_session", Value: fmt.Sprintf("sess-%d-%s", userID, method), HttpOnly: true})
		return false, nil
	}

	ctx := &plugin.Context{
		DB:    db,
		Cache: env.cache,
		Guard: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Test-User") == "" {
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}
				next.ServeHTTP(w, r)
			})
		},
		RegisterAuthMethod: func(m plugin.AuthMethod) {
			env.authMethods = append(env.authMethods, m)
		},
		Audit: func(r *http.Request, action, targetType string, targetID uint, meta map[string]any) {
			env.audits = append(env.audits, action)
		},
		LoginVerified: func(w http.ResponseWriter, r *http.Request, userID uint, method string) (bool, error) {
			return env.loginFn(w, r, userID, method)
		},
		Host: &plugin.TestHost{
			TrustProxyVal: true,
			SessionMock: &plugin.TestSession{
				UserIDFn: func(r *http.Request) uint {
					var uid uint
					_, _ = fmt.Sscanf(r.Header.Get("X-Test-User"), "%d", &uid)
					return uid
				},
			},
			SettingsMock: &plugin.TestSettings{
				GetGlobalSettingFn: func(key string) string {
					if key == "app_name" {
						return "Octarq Test"
					}
					return ""
				},
			},
		},
	}

	p.Mount(env.mux, ctx)
	return env
}

func (e *testEnv) do(method, path string, body []byte, userID uint, cookies []*http.Cookie, host string, https bool) *httptest.ResponseRecorder {
	var reader *bytes.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Host = host
	req.RemoteAddr = "198.51.100.10:12345"
	if https {
		req.Header.Set("X-Forwarded-Proto", "https")
	}
	if userID > 0 {
		req.Header.Set("X-Test-User", fmt.Sprintf("%d", userID))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

func extractChallenge(t *testing.T, body []byte) string {
	t.Helper()
	var parsed struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatalf("unmarshal publicKey options: %v (%s)", err, string(body))
	}
	if parsed.PublicKey.Challenge == "" {
		t.Fatalf("empty challenge in response: %s", string(body))
	}
	return parsed.PublicKey.Challenge
}

func registerPasskey(t *testing.T, env *testEnv, userID uint, name string, auth *testVirtualAuthenticator) createdCredential {
	t.Helper()
	beginRec := env.do(http.MethodPost, "/api/passkey/credentials/register/begin", []byte(`{"name":"`+name+`"}`), userID, nil, "app.example.com", true)
	if beginRec.Code != http.StatusOK {
		t.Fatalf("register begin: status=%d body=%s", beginRec.Code, beginRec.Body.String())
	}
	challenge := extractChallenge(t, beginRec.Body.Bytes())
	attBody := auth.createAttestationResponse(t, challenge, "app.example.com", "https://app.example.com")

	finishRec := env.do(http.MethodPost, "/api/passkey/credentials/register/finish", attBody, userID, beginRec.Result().Cookies(), "app.example.com", true)
	if finishRec.Code != http.StatusCreated {
		t.Fatalf("register finish: status=%d body=%s", finishRec.Code, finishRec.Body.String())
	}
	var out createdCredential
	if err := json.Unmarshal(finishRec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal created credential: %v", err)
	}
	return out
}

func TestPluginMetadataAndValidation(t *testing.T) {
	env := setupPasskeyTest(t)
	info := env.p.Describe()
	if info.Core {
		t.Fatal("passkey must have Core=false")
	}
	if !info.EnabledByDefault {
		t.Fatal("passkey must have EnabledByDefault=true")
	}
	if len(env.authMethods) != 1 || env.authMethods[0].ID != "passkey" {
		t.Fatalf("expected passkey auth method registered, got %+v", env.authMethods)
	}
	if err := env.p.Validate(context.Background(), env.p.host); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	unmounted := New()
	if err := unmounted.Validate(context.Background(), nil); err == nil {
		t.Fatal("expected Validate to fail closed on nil host")
	}
}

func TestRegisterLoginSignCountAndDelete(t *testing.T) {
	env := setupPasskeyTest(t)
	auth := newTestVirtualAuthenticator(t, userHandleFromID(1))

	created := registerPasskey(t, env, 1, "MacBook Touch ID", auth)
	if created.ID == 0 || created.Name != "MacBook Touch ID" {
		t.Fatalf("unexpected created credential: %+v", created)
	}

	listRec := env.do(http.MethodGet, "/api/passkey/credentials", nil, 1, nil, "app.example.com", true)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", listRec.Code, listRec.Body.String())
	}
	if strings.Contains(listRec.Body.String(), "credentialId") || strings.Contains(listRec.Body.String(), "publicKey") {
		t.Fatalf("list leaked credential bytes: %s", listRec.Body.String())
	}
	var list []credentialSummary
	if err := json.Unmarshal(listRec.Body.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatalf("expected 1 credential, got %v (err=%v)", list, err)
	}

	beginRec := env.do(http.MethodPost, "/api/auth/passkey/login/begin", nil, 0, nil, "app.example.com", true)
	if beginRec.Code != http.StatusOK {
		t.Fatalf("login begin: %d %s", beginRec.Code, beginRec.Body.String())
	}
	challenge := extractChallenge(t, beginRec.Body.Bytes())
	assertion := auth.createAssertionResponse(t, challenge, "app.example.com", "https://app.example.com")

	finishRec := env.do(http.MethodPost, "/api/auth/passkey/login/finish", assertion, 0, beginRec.Result().Cookies(), "app.example.com", true)
	if finishRec.Code != http.StatusOK {
		t.Fatalf("login finish: %d %s", finishRec.Code, finishRec.Body.String())
	}
	var loginResp struct {
		OK                bool `json:"ok"`
		TwoFactorRequired bool `json:"twoFactorRequired"`
	}
	if err := json.Unmarshal(finishRec.Body.Bytes(), &loginResp); err != nil {
		t.Fatalf("unmarshal login finish: %v", err)
	}
	if !loginResp.OK || loginResp.TwoFactorRequired {
		t.Fatalf("unexpected login response: %+v", loginResp)
	}
	var hasSession bool
	for _, c := range finishRec.Result().Cookies() {
		if c.Name == "octarq_session" {
			hasSession = true
		}
	}
	if !hasSession {
		t.Fatal("expected session cookie on non-TOTP login")
	}

	var stored PasskeyCredential
	if err := env.db.First(&stored, created.ID).Error; err != nil {
		t.Fatalf("load stored credential: %v", err)
	}
	if stored.LastUsedAt == nil {
		t.Fatal("expected LastUsedAt to be updated after login")
	}
	var decodedCred webauthn.Credential
	if err := json.Unmarshal([]byte(stored.CredentialJSON), &decodedCred); err != nil {
		t.Fatalf("unmarshal stored credential json: %v", err)
	}
	if decodedCred.Authenticator.SignCount != auth.signCount {
		t.Fatalf("signCount = %d, want %d", decodedCred.Authenticator.SignCount, auth.signCount)
	}

	replayRec := env.do(http.MethodPost, "/api/auth/passkey/login/finish", assertion, 0, beginRec.Result().Cookies(), "app.example.com", true)
	if replayRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replayed challenge, got %d", replayRec.Code)
	}

	otherDel := env.do(http.MethodDelete, fmt.Sprintf("/api/passkey/credentials/%d", created.ID), nil, 2, nil, "app.example.com", true)
	if otherDel.Code != http.StatusNotFound {
		t.Fatalf("expected 404 deleting another user's credential, got %d", otherDel.Code)
	}

	ownDel := env.do(http.MethodDelete, fmt.Sprintf("/api/passkey/credentials/%d", created.ID), nil, 1, nil, "app.example.com", true)
	if ownDel.Code != http.StatusNoContent {
		t.Fatalf("expected 204 deleting own credential, got %d", ownDel.Code)
	}
}

func TestDuplicateCredentialAcrossUsersReturns409(t *testing.T) {
	env := setupPasskeyTest(t)
	auth1 := newTestVirtualAuthenticator(t, userHandleFromID(1))
	registerPasskey(t, env, 1, "Key One", auth1)

	auth2 := &testVirtualAuthenticator{
		credID:     append([]byte(nil), auth1.credID...),
		privKey:    auth1.privKey,
		userHandle: userHandleFromID(2),
		signCount:  1,
	}
	beginRec := env.do(http.MethodPost, "/api/passkey/credentials/register/begin", []byte(`{"name":"Dup Key"}`), 2, nil, "app.example.com", true)
	if beginRec.Code != http.StatusOK {
		t.Fatalf("begin user 2: %d", beginRec.Code)
	}
	challenge := extractChallenge(t, beginRec.Body.Bytes())
	attBody := auth2.createAttestationResponse(t, challenge, "app.example.com", "https://app.example.com")
	finishRec := env.do(http.MethodPost, "/api/passkey/credentials/register/finish", attBody, 2, beginRec.Result().Cookies(), "app.example.com", true)
	if finishRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate credential ID across users, got %d: %s", finishRec.Code, finishRec.Body.String())
	}
}

func TestLoginTOTPEmailUnverifiedOriginAndCookieFailures(t *testing.T) {
	env := setupPasskeyTest(t)
	auth := newTestVirtualAuthenticator(t, userHandleFromID(1))
	registerPasskey(t, env, 1, "Security Key", auth)

	t.Run("totp_challenge_only", func(t *testing.T) {
		env.loginFn = func(w http.ResponseWriter, r *http.Request, userID uint, method string) (bool, error) {
			http.SetCookie(w, &http.Cookie{Name: "octarq_2fa_challenge", Value: "ch-1", HttpOnly: true})
			return true, nil
		}
		beginRec := env.do(http.MethodPost, "/api/auth/passkey/login/begin", nil, 0, nil, "app.example.com", true)
		challenge := extractChallenge(t, beginRec.Body.Bytes())
		assertion := auth.createAssertionResponse(t, challenge, "app.example.com", "https://app.example.com")
		finishRec := env.do(http.MethodPost, "/api/auth/passkey/login/finish", assertion, 0, beginRec.Result().Cookies(), "app.example.com", true)
		if finishRec.Code != http.StatusOK {
			t.Fatalf("totp login finish: %d %s", finishRec.Code, finishRec.Body.String())
		}
		var resp struct {
			OK                bool `json:"ok"`
			TwoFactorRequired bool `json:"twoFactorRequired"`
		}
		_ = json.Unmarshal(finishRec.Body.Bytes(), &resp)
		if !resp.OK || !resp.TwoFactorRequired {
			t.Fatalf("expected twoFactorRequired=true, got %+v", resp)
		}
		var hasChallenge, hasSession bool
		for _, c := range finishRec.Result().Cookies() {
			if c.Name == "octarq_2fa_challenge" {
				hasChallenge = true
			}
			if c.Name == "octarq_session" {
				hasSession = true
			}
		}
		if !hasChallenge || hasSession {
			t.Fatalf("expected challenge cookie only, got hasChallenge=%v hasSession=%v", hasChallenge, hasSession)
		}
	})

	t.Run("unverified_email_maps_to_403", func(t *testing.T) {
		env.loginFn = func(w http.ResponseWriter, r *http.Request, userID uint, method string) (bool, error) {
			return false, plugin.ErrLoginEmailUnverified
		}
		beginRec := env.do(http.MethodPost, "/api/auth/passkey/login/begin", nil, 0, nil, "app.example.com", true)
		challenge := extractChallenge(t, beginRec.Body.Bytes())
		assertion := auth.createAssertionResponse(t, challenge, "app.example.com", "https://app.example.com")
		finishRec := env.do(http.MethodPost, "/api/auth/passkey/login/finish", assertion, 0, beginRec.Result().Cookies(), "app.example.com", true)
		if finishRec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for unverified email, got %d: %s", finishRec.Code, finishRec.Body.String())
		}
	})

	t.Run("wrong_rp_origin_fails", func(t *testing.T) {
		env.loginFn = func(w http.ResponseWriter, r *http.Request, userID uint, method string) (bool, error) {
			return false, nil
		}
		beginRec := env.do(http.MethodPost, "/api/auth/passkey/login/begin", nil, 0, nil, "app.example.com", true)
		challenge := extractChallenge(t, beginRec.Body.Bytes())
		assertion := auth.createAssertionResponse(t, challenge, "app.example.com", "https://evil.example.com")
		finishRec := env.do(http.MethodPost, "/api/auth/passkey/login/finish", assertion, 0, beginRec.Result().Cookies(), "app.example.com", true)
		if finishRec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for wrong origin, got %d", finishRec.Code)
		}
	})

	t.Run("missing_and_expired_cookie_fail", func(t *testing.T) {
		rec := env.do(http.MethodPost, "/api/auth/passkey/login/finish", []byte(`{}`), 0, nil, "app.example.com", true)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for missing cookie, got %d", rec.Code)
		}
		expired := []*http.Cookie{{Name: loginCookieName, Value: "expired-ceremony-id"}}
		rec2 := env.do(http.MethodPost, "/api/auth/passkey/login/finish", []byte(`{}`), 0, expired, "app.example.com", true)
		if rec2.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for expired cookie, got %d", rec2.Code)
		}
	})
}

func TestValidationHostAndRateLimit(t *testing.T) {
	env := setupPasskeyTest(t)

	blankRec := env.do(http.MethodPost, "/api/passkey/credentials/register/begin", []byte(`{"name":"   "}`), 1, nil, "app.example.com", true)
	if blankRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for blank name, got %d", blankRec.Code)
	}
	longName := strings.Repeat("a", 81)
	longRec := env.do(http.MethodPost, "/api/passkey/credentials/register/begin", []byte(`{"name":"`+longName+`"}`), 1, nil, "app.example.com", true)
	if longRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >80 char name, got %d", longRec.Code)
	}

	badHostRec := env.do(http.MethodPost, "/api/auth/passkey/login/begin", nil, 0, nil, "a.example.com,b.example.com", true)
	if badHostRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for comma host, got %d", badHostRec.Code)
	}

	env.cache = newMemScopedCache()
	env.p.ctx.Cache = env.cache
	for i := 0; i < rateLimitMax; i++ {
		rec := env.do(http.MethodPost, "/api/auth/passkey/login/begin", nil, 0, nil, "app.example.com", true)
		if rec.Code != http.StatusOK {
			t.Fatalf("attempt %d: expected 200, got %d", i+1, rec.Code)
		}
	}
	limited := env.do(http.MethodPost, "/api/auth/passkey/login/begin", nil, 0, nil, "app.example.com", true)
	if limited.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 21st attempt, got %d", limited.Code)
	}

	env.cache.failErr = errors.New("redis down")
	cacheErrRec := env.do(http.MethodPost, "/api/auth/passkey/login/begin", nil, 0, nil, "app.example.com", true)
	if cacheErrRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 fail-closed on cache error, got %d", cacheErrRec.Code)
	}
}
