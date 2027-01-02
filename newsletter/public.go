package newsletter

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/octarq-org/octarq/server/plugin"
	"gorm.io/gorm"
)

const (
	maxSubscribeBodyBytes = 8 * 1024
	confirmTokenTTL       = 24 * time.Hour
)

type publicSubscribeRequest struct {
	Email   string `json:"email"`
	Referer string `json:"referer"`
	Source  string `json:"source"`
}

func (p *Plugin) registerPublicRoutes(mux plugin.Mux) {
	mux.HandleFunc("OPTIONS /api/public/newsletter/{orgSlug}/{listKey}/subscribe", p.handlePublicSubscribeOptions)
	mux.HandleFunc("POST /api/public/newsletter/{orgSlug}/{listKey}/subscribe", p.handlePublicSubscribe)
	mux.HandleFunc("GET /api/public/newsletter/confirm", p.handlePublicConfirm)
	mux.HandleFunc("GET /api/public/newsletter/unsubscribe", p.handlePublicUnsubscribeGET)
	mux.HandleFunc("POST /api/public/newsletter/unsubscribe", p.handlePublicUnsubscribePOST)
}

func (p *Plugin) lookupActiveOrgAndList(orgSlug, listKey string) (*orgEntity, *NewsletterList, bool) {
	if p.db == nil {
		return nil, nil, false
	}
	slug := strings.TrimSpace(orgSlug)
	key := strings.TrimSpace(listKey)
	if slug == "" || !validateListKey(key) {
		return nil, nil, false
	}
	var org orgEntity
	if err := p.db.Where("slug = ?", slug).First(&org).Error; err != nil {
		return nil, nil, false
	}
	var list NewsletterList
	if err := p.db.Where("owner_id = ? AND list_key = ? AND status = ?", org.ID, key, ListStatusActive).First(&list).Error; err != nil {
		return nil, nil, false
	}
	return &org, &list, true
}

func (p *Plugin) handlePublicSubscribeOptions(w http.ResponseWriter, r *http.Request) {
	orgSlug := r.PathValue("orgSlug")
	listKey := r.PathValue("listKey")
	_, list, ok := p.lookupActiveOrgAndList(orgSlug, listKey)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "newsletter list not found")
		return
	}

	rawOrigin := r.Header.Get("Origin")
	if rawOrigin == "" {
		writeJSONError(w, http.StatusForbidden, "origin required")
		return
	}
	allowed := decodeAllowedOrigins(list.AllowedOrigins)
	matchedOrigin, matched := originMatchesAllowed(rawOrigin, allowed)
	if !matched {
		writeJSONError(w, http.StatusForbidden, "origin not allowed")
		return
	}

	w.Header().Set("Access-Control-Allow-Origin", matchedOrigin)
	w.Header().Add("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
}

func (p *Plugin) handlePublicSubscribe(w http.ResponseWriter, r *http.Request) {
	orgSlug := r.PathValue("orgSlug")
	listKey := r.PathValue("listKey")
	org, list, ok := p.lookupActiveOrgAndList(orgSlug, listKey)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "newsletter list not found")
		return
	}

	if rawOrigin := r.Header.Get("Origin"); rawOrigin != "" {
		allowed := decodeAllowedOrigins(list.AllowedOrigins)
		matchedOrigin, matched := originMatchesAllowed(rawOrigin, allowed)
		if !matched {
			writeJSONError(w, http.StatusForbidden, "origin not allowed")
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", matchedOrigin)
		w.Header().Add("Vary", "Origin")
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxSubscribeBodyBytes)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request body exceeds 8 KiB limit")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var payload publicSubscribeRequest
	if err := json.Unmarshal(rawBody, &payload); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	email, valid := normalizeEmail(payload.Email)
	if !valid {
		writeJSONError(w, http.StatusUnprocessableEntity, "invalid email address")
		return
	}

	now := p.currentTime()
	ipKey := "ip:" + clientIP(r, p.trustProxy())
	if !p.ipLimiter.Allow(ipKey, now) {
		writeJSONError(w, http.StatusTooManyRequests, "too many subscription requests")
		return
	}
	emailKey := fmt.Sprintf("sub:%d:%s:%s", org.ID, list.ListKey, email)
	if !p.emailLimiter.Allow(emailKey, now) {
		writeJSONError(w, http.StatusTooManyRequests, "too many subscription requests")
		return
	}

	source := truncateString(payload.Source, 128)
	referer := truncateString(payload.Referer, 1024)
	if referer == "" {
		referer = truncateString(r.Header.Get("Referer"), 1024)
	}

	if list.DoubleOptIn {
		sender, hasSender := p.messagingSender()
		if !hasSender {
			writeJSONError(w, http.StatusServiceUnavailable, "email delivery service unavailable")
			return
		}
		baseURL, hasBase := p.resolveBaseURL(r)
		if !hasBase {
			writeJSONError(w, http.StatusServiceUnavailable, "public base URL unavailable")
			return
		}

		var existing NewsletterSubscriber
		lookupErr := p.db.Where("owner_id = ? AND list_id = ? AND email = ?", org.ID, list.ID, email).First(&existing).Error
		if lookupErr == nil && existing.Status == SubscriberStatusSubscribed {
			writeJSON(w, http.StatusAccepted, map[string]string{
				"message": "Check your email to confirm your subscription.",
			})
			return
		}
		if lookupErr != nil && !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
			writeJSONError(w, http.StatusInternalServerError, "failed to process subscription")
			return
		}

		rawToken, err := generateRandomToken()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to generate confirmation token")
			return
		}
		tokenHash := sha256Hex(rawToken)
		expiresAt := now.Add(confirmTokenTTL)

		if errors.Is(lookupErr, gorm.ErrRecordNotFound) {
			unsubToken, err := generateRandomToken()
			if err != nil {
				writeJSONError(w, http.StatusInternalServerError, "failed to generate unsubscribe token")
				return
			}
			sub := NewsletterSubscriber{
				OwnerID:          org.ID,
				ListID:           list.ID,
				Email:            email,
				Status:           SubscriberStatusPending,
				Source:           source,
				Referer:          referer,
				ConfirmTokenHash: tokenHash,
				ConfirmExpiresAt: &expiresAt,
				UnsubToken:       unsubToken,
			}
			if err := p.db.Create(&sub).Error; err != nil {
				writeJSONError(w, http.StatusInternalServerError, "failed to save subscription")
				return
			}
		} else {
			unsubToken := existing.UnsubToken
			if unsubToken == "" {
				unsubToken, err = generateRandomToken()
				if err != nil {
					writeJSONError(w, http.StatusInternalServerError, "failed to generate unsubscribe token")
					return
				}
			}
			updates := map[string]any{
				"status":             SubscriberStatusPending,
				"source":             source,
				"referer":            referer,
				"confirm_token_hash": tokenHash,
				"confirm_expires_at": &expiresAt,
				"unsub_token":        unsubToken,
				"updated_at":         now,
			}
			if err := p.db.Model(&existing).Updates(updates).Error; err != nil {
				writeJSONError(w, http.StatusInternalServerError, "failed to update subscription")
				return
			}
		}

		confirmURL := baseURL + "/api/public/newsletter/confirm?token=" + url.QueryEscape(rawToken)
		subject := fmt.Sprintf("Confirm your subscription to %s", list.Name)
		htmlBody := fmt.Sprintf(
			`<p>Please confirm your subscription to <strong>%s</strong>:</p><p><a href="%s">Confirm subscription</a></p><p>This link expires in 24 hours.</p>`,
			html.EscapeString(list.Name),
			html.EscapeString(confirmURL),
		)
		textBody := fmt.Sprintf("Please confirm your subscription to %s:\n\n%s\n\nThis link expires in 24 hours.", list.Name, confirmURL)

		if err := sender(org.ID, email, subject, htmlBody, textBody); err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, "failed to send confirmation email")
			return
		}

		writeJSON(w, http.StatusAccepted, map[string]string{
			"message": "Check your email to confirm your subscription.",
		})
		return
	}

	var existing NewsletterSubscriber
	lookupErr := p.db.Where("owner_id = ? AND list_id = ? AND email = ?", org.ID, list.ID, email).First(&existing).Error
	if errors.Is(lookupErr, gorm.ErrRecordNotFound) {
		unsubToken, err := generateRandomToken()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to generate unsubscribe token")
			return
		}
		sub := NewsletterSubscriber{
			OwnerID:      org.ID,
			ListID:       list.ID,
			Email:        email,
			Status:       SubscriberStatusSubscribed,
			Source:       source,
			Referer:      referer,
			UnsubToken:   unsubToken,
			SubscribedAt: &now,
		}
		if err := p.db.Create(&sub).Error; err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to save subscription")
			return
		}
	} else if lookupErr == nil {
		unsubToken := existing.UnsubToken
		if unsubToken == "" {
			var genErr error
			unsubToken, genErr = generateRandomToken()
			if genErr != nil {
				writeJSONError(w, http.StatusInternalServerError, "failed to generate unsubscribe token")
				return
			}
		}
		updates := map[string]any{
			"status":             SubscriberStatusSubscribed,
			"source":             source,
			"referer":            referer,
			"confirm_token_hash": "",
			"confirm_expires_at": nil,
			"unsub_token":        unsubToken,
			"subscribed_at":      &now,
			"unsubscribed_at":    nil,
			"updated_at":         now,
		}
		if err := p.db.Model(&existing).Updates(updates).Error; err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to update subscription")
			return
		}
	} else {
		writeJSONError(w, http.StatusInternalServerError, "failed to process subscription")
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{
		"message": "You are subscribed.",
	})
}

func (p *Plugin) handlePublicConfirm(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if p.db == nil || token == "" {
		writeHTMLPage(w, http.StatusNotFound, "Confirmation Failed", "This confirmation link is invalid or expired.")
		return
	}

	now := p.currentTime()
	tokenHash := sha256Hex(token)
	res := p.db.Model(&NewsletterSubscriber{}).
		Where("confirm_token_hash = ? AND status = ? AND confirm_expires_at > ?", tokenHash, SubscriberStatusPending, now).
		Updates(map[string]any{
			"status":             SubscriberStatusSubscribed,
			"subscribed_at":      &now,
			"unsubscribed_at":    nil,
			"confirm_token_hash": "",
			"confirm_expires_at": nil,
			"updated_at":         now,
		})
	if res.Error != nil || res.RowsAffected == 0 {
		writeHTMLPage(w, http.StatusNotFound, "Confirmation Failed", "This confirmation link is invalid or expired.")
		return
	}

	writeHTMLPage(w, http.StatusOK, "Subscription Confirmed", "Your subscription is confirmed.")
}

func (p *Plugin) handlePublicUnsubscribeGET(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if !p.processUnsubscribe(token) {
		writeHTMLPage(w, http.StatusNotFound, "Unsubscribe Failed", "This unsubscribe link is invalid.")
		return
	}
	writeHTMLPage(w, http.StatusOK, "Unsubscribed", "You are unsubscribed.")
}

func (p *Plugin) handlePublicUnsubscribePOST(w http.ResponseWriter, r *http.Request) {
	setNoStoreHeaders(w)
	r.Body = http.MaxBytesReader(w, r.Body, maxSubscribeBodyBytes)
	_ = r.ParseForm()

	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" {
		token = strings.TrimSpace(r.FormValue("token"))
	}
	if !p.processUnsubscribe(token) {
		writeJSONError(w, http.StatusNotFound, "invalid unsubscribe token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"unsubscribed": true})
}

func (p *Plugin) processUnsubscribe(token string) bool {
	if p.db == nil || token == "" {
		return false
	}
	now := p.currentTime()
	res := p.db.Model(&NewsletterSubscriber{}).
		Where("unsub_token = ?", token).
		Updates(map[string]any{
			"status":             SubscriberStatusUnsubscribed,
			"unsubscribed_at":    &now,
			"confirm_token_hash": "",
			"confirm_expires_at": nil,
			"updated_at":         now,
		})
	return res.Error == nil && res.RowsAffected > 0
}

func setNoStoreHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeHTMLPage(w http.ResponseWriter, status int, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(
		w,
		`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title></head><body style="font-family:system-ui,-apple-system,sans-serif;max-width:520px;margin:64px auto;padding:0 20px;line-height:1.5"><h1>%s</h1><p>%s</p></body></html>`,
		html.EscapeString(title),
		html.EscapeString(title),
		html.EscapeString(body),
	)
}
