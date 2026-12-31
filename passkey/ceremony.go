package passkey

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/octarq-org/octarq/server/origin"
)

const (
	ceremonyTTL     = 5 * time.Minute
	regCookieName   = "octarq_passkey_reg"
	loginCookieName = "octarq_passkey_login"
	regCookiePath   = "/api/passkey/credentials/register"
	loginCookiePath = "/api/auth/passkey/login"
	rateLimitMax    = 20
	rateLimitWindow = 5 * time.Minute
)

var (
	errCacheUnavailable = errors.New("passkey: cache unavailable")
	errCeremonyMissing  = errors.New("passkey: ceremony missing or expired")
)

type regCeremonyState struct {
	Session webauthn.SessionData `json:"session"`
	UserID  uint                 `json:"userId"`
	Name    string               `json:"name"`
}

type loginCeremonyState struct {
	Session webauthn.SessionData `json:"session"`
}

type rateLimitEntry struct {
	Count   int       `json:"count"`
	ResetAt time.Time `json:"resetAt"`
}

func newCeremonyID() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func (p *Plugin) setCeremonyCookie(w http.ResponseWriter, r *http.Request, name, value, path string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		HttpOnly: true,
		Secure:   origin.Secure(r, p.trustProxy()),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(ceremonyTTL.Seconds()),
	})
}

func (p *Plugin) clearCeremonyCookie(w http.ResponseWriter, r *http.Request, name, path string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		HttpOnly: true,
		Secure:   origin.Secure(r, p.trustProxy()),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (p *Plugin) saveCeremony(ctx context.Context, key string, val any) error {
	if p.ctx == nil || p.ctx.Cache == nil {
		return errCacheUnavailable
	}
	return p.ctx.Cache.Set(ctx, key, val, ceremonyTTL)
}

func (p *Plugin) takeCeremony(ctx context.Context, key string, dest any) error {
	if p.ctx == nil || p.ctx.Cache == nil {
		return errCacheUnavailable
	}
	found, err := p.ctx.Cache.Get(ctx, key, dest)
	delErr := p.ctx.Cache.Delete(ctx, key)
	if err != nil {
		return err
	}
	if delErr != nil {
		return delErr
	}
	if !found {
		return errCeremonyMissing
	}
	return nil
}

func clientIP(r *http.Request, trustProxy bool) string {
	if r == nil {
		return "unknown"
	}
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			if i := strings.IndexByte(xff, ','); i >= 0 {
				xff = xff[:i]
			}
			if ip := strings.TrimSpace(xff); ip != "" {
				return ip
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return xri
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if addr := strings.TrimSpace(r.RemoteAddr); addr != "" {
		return addr
	}
	return "unknown"
}

func (p *Plugin) allowLoginAttempt(ctx context.Context, r *http.Request) (bool, error) {
	if p.ctx == nil || p.ctx.Cache == nil {
		return false, errCacheUnavailable
	}
	key := "passkey:rl:" + clientIP(r, p.trustProxy())
	now := time.Now().UTC()

	var entry rateLimitEntry
	found, err := p.ctx.Cache.Get(ctx, key, &entry)
	if err != nil {
		return false, err
	}
	if !found || now.After(entry.ResetAt) {
		next := rateLimitEntry{Count: 1, ResetAt: now.Add(rateLimitWindow)}
		if err := p.ctx.Cache.Set(ctx, key, next, rateLimitWindow); err != nil {
			return false, err
		}
		return true, nil
	}
	if entry.Count >= rateLimitMax {
		return false, nil
	}
	entry.Count++
	remaining := time.Until(entry.ResetAt)
	if remaining < time.Second {
		remaining = time.Second
	}
	if err := p.ctx.Cache.Set(ctx, key, entry, remaining); err != nil {
		return false, err
	}
	return true, nil
}
