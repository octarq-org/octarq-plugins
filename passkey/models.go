package passkey

import (
	"encoding/binary"
	"fmt"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
)

type PasskeyCredential struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	UserID         uint       `gorm:"not null;index" json:"userId"`
	CredentialID   string     `gorm:"size:512;not null;uniqueIndex" json:"-"`
	CredentialJSON string     `gorm:"type:text;not null" json:"-"`
	Name           string     `gorm:"size:80;not null" json:"name"`
	CreatedAt      time.Time  `json:"createdAt"`
	LastUsedAt     *time.Time `json:"lastUsedAt"`
}

func (PasskeyCredential) TableName() string {
	return "passkey_credentials"
}

type credentialSummary struct {
	ID         uint       `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

type createdCredential struct {
	ID        uint      `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

type passkeyUserRow struct {
	ID    uint   `gorm:"column:id"`
	Email string `gorm:"column:email"`
}

func (passkeyUserRow) TableName() string {
	return "users"
}

type webauthnUser struct {
	ID          uint
	Email       string
	Credentials []webauthn.Credential
}

func userHandleFromID(uid uint) []byte {
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, uint64(uid))
	return buf
}

func (u *webauthnUser) WebAuthnID() []byte {
	return userHandleFromID(u.ID)
}

func (u *webauthnUser) WebAuthnName() string {
	if u.Email != "" {
		return u.Email
	}
	return fmt.Sprintf("user-%d", u.ID)
}

func (u *webauthnUser) WebAuthnDisplayName() string {
	return u.WebAuthnName()
}

func (u *webauthnUser) WebAuthnCredentials() []webauthn.Credential {
	return u.Credentials
}
