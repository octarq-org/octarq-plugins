package passkey

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/octarq-org/octarq/server/plugin"
	"gorm.io/gorm"
)

const (
	genericLoginError = "Passkey sign-in failed"
	maxPasskeyNameLen = 80
)

func writeJSONStatus(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSONStatus(w, status, map[string]string{"error": msg})
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate key") ||
		strings.Contains(msg, "duplicate entry")
}

func (p *Plugin) userID(r *http.Request) uint {
	if p.host != nil && p.host.Session() != nil && r != nil {
		return p.host.Session().UserID(r)
	}
	return 0
}

func (p *Plugin) loadUserEmail(ctx context.Context, uid uint) string {
	if p.db == nil || uid == 0 {
		return ""
	}
	var row passkeyUserRow
	if err := p.db.WithContext(ctx).Select("id", "email").Where("id = ?", uid).First(&row).Error; err != nil {
		return ""
	}
	return row.Email
}

func (p *Plugin) loadUserCredentials(ctx context.Context, uid uint) ([]webauthn.Credential, error) {
	if p.db == nil {
		return nil, errors.New("passkey: database unavailable")
	}
	var rows []PasskeyCredential
	if err := p.db.WithContext(ctx).Where("user_id = ?", uid).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	creds := make([]webauthn.Credential, 0, len(rows))
	for _, row := range rows {
		var c webauthn.Credential
		if err := json.Unmarshal([]byte(row.CredentialJSON), &c); err != nil {
			return nil, err
		}
		creds = append(creds, c)
	}
	return creds, nil
}

func (p *Plugin) auditLoginFailed(r *http.Request) {
	if p.ctx != nil && p.ctx.Audit != nil && r != nil {
		p.ctx.Audit(r, "auth.login_failed", "user", 0, map[string]any{"method": "passkey"})
	}
}

func (p *Plugin) loginBegin(w http.ResponseWriter, r *http.Request) {
	allowed, err := p.allowLoginAttempt(r.Context(), r)
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Passkey sign-in is unavailable")
		return
	}
	if !allowed {
		writeJSONError(w, http.StatusTooManyRequests, "Too many sign-in attempts; wait a few minutes before trying again")
		return
	}

	wa, err := p.rpConfig(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request host")
		return
	}

	options, session, err := wa.BeginDiscoverableLogin(
		webauthn.WithUserVerification(protocol.VerificationPreferred),
	)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, genericLoginError)
		return
	}

	ceremonyID, err := newCeremonyID()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, genericLoginError)
		return
	}
	if err := p.saveCeremony(r.Context(), "passkey:login:"+ceremonyID, loginCeremonyState{Session: *session}); err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Passkey sign-in is unavailable")
		return
	}

	p.setCeremonyCookie(w, r, loginCookieName, ceremonyID, loginCookiePath)
	writeJSONStatus(w, http.StatusOK, options)
}

func (p *Plugin) loginFinish(w http.ResponseWriter, r *http.Request) {
	allowed, err := p.allowLoginAttempt(r.Context(), r)
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Passkey sign-in is unavailable")
		return
	}
	if !allowed {
		writeJSONError(w, http.StatusTooManyRequests, "Too many sign-in attempts; wait a few minutes before trying again")
		return
	}

	if p.ctx == nil || p.ctx.LoginVerified == nil || p.db == nil {
		writeJSONError(w, http.StatusServiceUnavailable, plugin.ErrLoginVerifiedUnavailable.Error())
		return
	}

	wa, err := p.rpConfig(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request host")
		return
	}

	cookie, err := r.Cookie(loginCookieName)
	p.clearCeremonyCookie(w, r, loginCookieName, loginCookiePath)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		p.auditLoginFailed(r)
		writeJSONError(w, http.StatusUnauthorized, genericLoginError)
		return
	}

	var state loginCeremonyState
	if err := p.takeCeremony(r.Context(), "passkey:login:"+cookie.Value, &state); err != nil {
		p.auditLoginFailed(r)
		writeJSONError(w, http.StatusUnauthorized, genericLoginError)
		return
	}

	var matchedRow *PasskeyCredential
	var existingCred webauthn.Credential

	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		if len(rawID) == 0 || len(userHandle) == 0 {
			return nil, errors.New("missing credential identifier")
		}
		credID := base64.RawURLEncoding.EncodeToString(rawID)
		var row PasskeyCredential
		if err := p.db.WithContext(r.Context()).Where("credential_id = ?", credID).First(&row).Error; err != nil {
			return nil, err
		}
		if row.UserID == 0 || !bytes.Equal(userHandle, userHandleFromID(row.UserID)) {
			return nil, errors.New("user handle mismatch")
		}
		var cred webauthn.Credential
		if err := json.Unmarshal([]byte(row.CredentialJSON), &cred); err != nil {
			return nil, err
		}
		matchedRow = &row
		existingCred = cred
		return &webauthnUser{
			ID:          row.UserID,
			Email:       p.loadUserEmail(r.Context(), row.UserID),
			Credentials: []webauthn.Credential{cred},
		}, nil
	}

	verifiedUser, updatedCred, err := wa.FinishPasskeyLogin(handler, state.Session, r)
	if err != nil || verifiedUser == nil || updatedCred == nil || matchedRow == nil {
		p.auditLoginFailed(r)
		writeJSONError(w, http.StatusUnauthorized, genericLoginError)
		return
	}
	if updatedCred.Authenticator.CloneWarning {
		p.auditLoginFailed(r)
		writeJSONError(w, http.StatusUnauthorized, genericLoginError)
		return
	}
	if !bytes.Equal(verifiedUser.WebAuthnID(), userHandleFromID(matchedRow.UserID)) {
		p.auditLoginFailed(r)
		writeJSONError(w, http.StatusUnauthorized, genericLoginError)
		return
	}

	if len(updatedCred.Transport) == 0 && len(existingCred.Transport) > 0 {
		updatedCred.Transport = existingCred.Transport
	}
	encodedCred, err := json.Marshal(updatedCred)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, genericLoginError)
		return
	}
	now := time.Now().UTC()
	if err := p.db.WithContext(r.Context()).
		Model(&PasskeyCredential{}).
		Where("id = ? AND user_id = ?", matchedRow.ID, matchedRow.UserID).
		Updates(map[string]any{
			"credential_json": string(encodedCred),
			"last_used_at":    &now,
		}).Error; err != nil {
		writeJSONError(w, http.StatusInternalServerError, genericLoginError)
		return
	}

	twoFA, err := p.ctx.LoginVerified(w, r, matchedRow.UserID, "passkey")
	if err != nil {
		switch {
		case errors.Is(err, plugin.ErrLoginEmailUnverified):
			writeJSONError(w, http.StatusForbidden, "Email verification required")
		case errors.Is(err, plugin.ErrLoginNoWorkspace):
			writeJSONError(w, http.StatusForbidden, "This account has no workspace")
		case errors.Is(err, plugin.ErrLoginVerifiedUnavailable):
			writeJSONError(w, http.StatusServiceUnavailable, "Passkey sign-in is unavailable")
		default:
			p.auditLoginFailed(r)
			writeJSONError(w, http.StatusUnauthorized, genericLoginError)
		}
		return
	}

	writeJSONStatus(w, http.StatusOK, map[string]any{
		"ok":                true,
		"twoFactorRequired": twoFA,
	})
}

func (p *Plugin) listCredentials(w http.ResponseWriter, r *http.Request) {
	uid := p.userID(r)
	if uid == 0 {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if p.db == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	var rows []PasskeyCredential
	if err := p.db.WithContext(r.Context()).
		Where("user_id = ?", uid).
		Order("created_at DESC, id DESC").
		Find(&rows).Error; err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not load passkeys")
		return
	}

	out := make([]credentialSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, credentialSummary{
			ID:         row.ID,
			Name:       row.Name,
			CreatedAt:  row.CreatedAt,
			LastUsedAt: row.LastUsedAt,
		})
	}
	writeJSONStatus(w, http.StatusOK, out)
}

type registerBeginInput struct {
	Name string `json:"name"`
}

func (p *Plugin) registerBegin(w http.ResponseWriter, r *http.Request) {
	uid := p.userID(r)
	if uid == 0 {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if p.db == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	var in registerBeginInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > maxPasskeyNameLen {
		writeJSONError(w, http.StatusBadRequest, "Passkey name must be 1 to 80 characters")
		return
	}

	wa, err := p.rpConfig(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request host")
		return
	}

	existing, err := p.loadUserCredentials(r.Context(), uid)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not load existing passkeys")
		return
	}
	exclusions := make([]protocol.CredentialDescriptor, 0, len(existing))
	for _, c := range existing {
		exclusions = append(exclusions, c.Descriptor())
	}

	user := &webauthnUser{
		ID:          uid,
		Email:       p.loadUserEmail(r.Context(), uid),
		Credentials: existing,
	}

	options, session, err := wa.BeginRegistration(
		user,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationPreferred,
		}),
		webauthn.WithExclusions(exclusions),
	)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not start passkey registration")
		return
	}

	ceremonyID, err := newCeremonyID()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not start passkey registration")
		return
	}
	if err := p.saveCeremony(r.Context(), "passkey:reg:"+ceremonyID, regCeremonyState{
		Session: *session,
		UserID:  uid,
		Name:    name,
	}); err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Passkey registration is unavailable")
		return
	}

	p.setCeremonyCookie(w, r, regCookieName, ceremonyID, regCookiePath)
	writeJSONStatus(w, http.StatusOK, options)
}

func (p *Plugin) registerFinish(w http.ResponseWriter, r *http.Request) {
	uid := p.userID(r)
	if uid == 0 {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if p.db == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	wa, err := p.rpConfig(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request host")
		return
	}

	cookie, err := r.Cookie(regCookieName)
	p.clearCeremonyCookie(w, r, regCookieName, regCookiePath)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		writeJSONError(w, http.StatusBadRequest, "Registration session expired; start again")
		return
	}

	var state regCeremonyState
	if err := p.takeCeremony(r.Context(), "passkey:reg:"+cookie.Value, &state); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Registration session expired; start again")
		return
	}
	if state.UserID != uid {
		writeJSONError(w, http.StatusForbidden, "Registration session mismatch")
		return
	}

	existing, err := p.loadUserCredentials(r.Context(), uid)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not load existing passkeys")
		return
	}
	user := &webauthnUser{
		ID:          uid,
		Email:       p.loadUserEmail(r.Context(), uid),
		Credentials: existing,
	}

	cred, err := wa.FinishRegistration(user, state.Session, r)
	if err != nil || cred == nil || len(cred.ID) == 0 {
		writeJSONError(w, http.StatusBadRequest, "Passkey verification failed")
		return
	}

	credID := base64.RawURLEncoding.EncodeToString(cred.ID)
	var dupCount int64
	if err := p.db.WithContext(r.Context()).Model(&PasskeyCredential{}).Where("credential_id = ?", credID).Count(&dupCount).Error; err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not save passkey")
		return
	}
	if dupCount > 0 {
		writeJSONError(w, http.StatusConflict, "This passkey is already registered")
		return
	}

	rawJSON, err := json.Marshal(cred)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not save passkey")
		return
	}
	row := PasskeyCredential{
		UserID:         uid,
		CredentialID:   credID,
		CredentialJSON: string(rawJSON),
		Name:           state.Name,
	}
	if err := p.db.WithContext(r.Context()).Create(&row).Error; err != nil {
		if isUniqueConstraintError(err) {
			writeJSONError(w, http.StatusConflict, "This passkey is already registered")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "Could not save passkey")
		return
	}

	writeJSONStatus(w, http.StatusCreated, createdCredential{
		ID:        row.ID,
		Name:      row.Name,
		CreatedAt: row.CreatedAt,
	})
}

func (p *Plugin) deleteCredential(w http.ResponseWriter, r *http.Request) {
	uid := p.userID(r)
	if uid == 0 {
		writeJSONError(w, http.StatusUnauthorized, "Authentication required")
		return
	}
	if p.db == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}

	idStr := r.PathValue("id")
	if idStr == "" {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) > 0 {
			idStr = parts[len(parts)-1]
		}
	}
	idVal, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil || idVal == 0 {
		writeJSONError(w, http.StatusBadRequest, "Invalid credential ID")
		return
	}

	res := p.db.WithContext(r.Context()).
		Where("id = ? AND user_id = ?", uint(idVal), uid).
		Delete(&PasskeyCredential{})
	if res.Error != nil {
		writeJSONError(w, http.StatusInternalServerError, "Could not delete passkey")
		return
	}
	if res.RowsAffected == 0 {
		writeJSONError(w, http.StatusNotFound, "Passkey not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
