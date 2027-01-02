package newsletter

import (
	"encoding/json"
	"time"
)

const (
	ListStatusActive   = "active"
	ListStatusInactive = "inactive"

	SubscriberStatusPending      = "pending"
	SubscriberStatusSubscribed   = "subscribed"
	SubscriberStatusUnsubscribed = "unsubscribed"
	SubscriberStatusBounced      = "bounced"

	IssueStatusDraft   = "draft"
	IssueStatusSending = "sending"
	IssueStatusSent    = "sent"
	IssueStatusFailed  = "failed"

	DeliveryStatusPending = "pending"
	DeliveryStatusSent    = "sent"
	DeliveryStatusFailed  = "failed"
	DeliveryStatusSkipped = "skipped"
)

type orgEntity struct {
	ID   uint   `gorm:"primaryKey;column:id"`
	Slug string `gorm:"column:slug"`
}

func (orgEntity) TableName() string { return "orgs" }

type NewsletterList struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	OwnerID        uint      `gorm:"column:owner_id;not null;uniqueIndex:idx_nl_lists_owner_key,priority:1" json:"ownerId"`
	ListKey        string    `gorm:"column:list_key;size:64;not null;uniqueIndex:idx_nl_lists_owner_key,priority:2" json:"listKey"`
	Name           string    `gorm:"size:128;not null" json:"name"`
	Description    string    `gorm:"size:512;not null;default:''" json:"description"`
	FromName       string    `gorm:"column:from_name;size:128;not null;default:''" json:"fromName"`
	ReplyTo        string    `gorm:"column:reply_to;size:320;not null;default:''" json:"replyTo"`
	AllowedOrigins string    `gorm:"column:allowed_origins;type:text;not null;default:'[]'" json:"allowedOrigins"`
	DoubleOptIn    bool      `gorm:"column:double_opt_in;not null;default:true" json:"doubleOptIn"`
	Status         string    `gorm:"size:16;not null;default:'active'" json:"status"`
	CreatedAt      time.Time `gorm:"not null" json:"createdAt"`
	UpdatedAt      time.Time `gorm:"not null" json:"updatedAt"`
}

func (NewsletterList) TableName() string { return "newsletter_lists" }

type NewsletterSubscriber struct {
	ID               uint       `gorm:"primaryKey" json:"id"`
	OwnerID          uint       `gorm:"column:owner_id;not null;uniqueIndex:idx_nl_subs_owner_list_email,priority:1" json:"ownerId"`
	ListID           uint       `gorm:"column:list_id;not null;uniqueIndex:idx_nl_subs_owner_list_email,priority:2" json:"listId"`
	Email            string     `gorm:"size:320;not null;uniqueIndex:idx_nl_subs_owner_list_email,priority:3" json:"email"`
	Status           string     `gorm:"size:16;not null" json:"status"`
	Source           string     `gorm:"size:128;not null;default:''" json:"source"`
	Referer          string     `gorm:"size:1024;not null;default:''" json:"referer"`
	ConfirmTokenHash string     `gorm:"column:confirm_token_hash;size:64;index" json:"-"`
	ConfirmExpiresAt *time.Time `gorm:"column:confirm_expires_at" json:"-"`
	UnsubToken       string     `gorm:"column:unsub_token;size:64;uniqueIndex" json:"-"`
	SubscribedAt     *time.Time `gorm:"column:subscribed_at" json:"subscribedAt,omitempty"`
	UnsubscribedAt   *time.Time `gorm:"column:unsubscribed_at" json:"unsubscribedAt,omitempty"`
	CreatedAt        time.Time  `gorm:"not null" json:"createdAt"`
	UpdatedAt        time.Time  `gorm:"not null" json:"updatedAt"`
}

func (NewsletterSubscriber) TableName() string { return "newsletter_subscribers" }

type NewsletterIssue struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	OwnerID      uint       `gorm:"column:owner_id;not null;index:idx_nl_issues_owner_list,priority:1" json:"ownerId"`
	ListID       uint       `gorm:"column:list_id;not null;index:idx_nl_issues_owner_list,priority:2" json:"listId"`
	Subject      string     `gorm:"size:200;not null" json:"subject"`
	BodyMarkdown string     `gorm:"column:body_markdown;type:text;not null" json:"bodyMarkdown"`
	BodyHTML     string     `gorm:"column:body_html;type:text;not null" json:"bodyHtml"`
	Status       string     `gorm:"size:16;not null;default:'draft'" json:"status"`
	TotalCount   int        `gorm:"column:total_count;not null;default:0" json:"totalCount"`
	SentCount    int        `gorm:"column:sent_count;not null;default:0" json:"sentCount"`
	FailedCount  int        `gorm:"column:failed_count;not null;default:0" json:"failedCount"`
	SentAt       *time.Time `gorm:"column:sent_at" json:"sentAt,omitempty"`
	CreatedAt    time.Time  `gorm:"not null" json:"createdAt"`
	UpdatedAt    time.Time  `gorm:"not null" json:"updatedAt"`
}

func (NewsletterIssue) TableName() string { return "newsletter_issues" }

type NewsletterDelivery struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	OwnerID      uint       `gorm:"column:owner_id;not null;uniqueIndex:idx_nl_deliv_owner_issue_sub,priority:1" json:"ownerId"`
	IssueID      uint       `gorm:"column:issue_id;not null;uniqueIndex:idx_nl_deliv_owner_issue_sub,priority:2" json:"issueId"`
	SubscriberID uint       `gorm:"column:subscriber_id;not null;uniqueIndex:idx_nl_deliv_owner_issue_sub,priority:3" json:"subscriberId"`
	Email        string     `gorm:"size:320;not null" json:"email"`
	Status       string     `gorm:"size:16;not null" json:"status"`
	Error        string     `gorm:"size:512;not null;default:''" json:"error"`
	SentAt       *time.Time `gorm:"column:sent_at" json:"sentAt,omitempty"`
	CreatedAt    time.Time  `gorm:"not null" json:"createdAt"`
	UpdatedAt    time.Time  `gorm:"not null" json:"updatedAt"`
}

func (NewsletterDelivery) TableName() string { return "newsletter_deliveries" }

type NewsletterListDTO struct {
	ID              uint     `json:"id"`
	ListKey         string   `json:"listKey"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	FromName        string   `json:"fromName"`
	ReplyTo         string   `json:"replyTo"`
	AllowedOrigins  []string `json:"allowedOrigins"`
	DoubleOptIn     bool     `json:"doubleOptIn"`
	Status          string   `json:"status"`
	SubscriberCount int64    `json:"subscriberCount"`
	CreatedAt       string   `json:"createdAt"`
	UpdatedAt       string   `json:"updatedAt"`
}

type SubscriberDTO struct {
	ID             uint   `json:"id"`
	ListID         uint   `json:"listId"`
	Email          string `json:"email"`
	Status         string `json:"status"`
	Source         string `json:"source"`
	Referer        string `json:"referer"`
	SubscribedAt   string `json:"subscribedAt,omitempty"`
	UnsubscribedAt string `json:"unsubscribedAt,omitempty"`
	CreatedAt      string `json:"createdAt"`
	UpdatedAt      string `json:"updatedAt"`
}

type IssueDTO struct {
	ID           uint   `json:"id"`
	ListID       uint   `json:"listId"`
	Subject      string `json:"subject"`
	BodyMarkdown string `json:"bodyMarkdown"`
	BodyHTML     string `json:"bodyHtml"`
	Status       string `json:"status"`
	TotalCount   int    `json:"totalCount"`
	SentCount    int    `json:"sentCount"`
	FailedCount  int    `json:"failedCount"`
	SentAt       string `json:"sentAt,omitempty"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

type DeliveryDTO struct {
	ID           uint   `json:"id"`
	IssueID      uint   `json:"issueId"`
	SubscriberID uint   `json:"subscriberId"`
	Email        string `json:"email"`
	Status       string `json:"status"`
	Error        string `json:"error"`
	SentAt       string `json:"sentAt,omitempty"`
	CreatedAt    string `json:"createdAt"`
}

func decodeAllowedOrigins(raw string) []string {
	if raw == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func encodeAllowedOrigins(origins []string) string {
	if len(origins) == 0 {
		return "[]"
	}
	b, err := json.Marshal(origins)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func formatOptionalTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func toListDTO(m NewsletterList, subscriberCount int64) NewsletterListDTO {
	return NewsletterListDTO{
		ID:              m.ID,
		ListKey:         m.ListKey,
		Name:            m.Name,
		Description:     m.Description,
		FromName:        m.FromName,
		ReplyTo:         m.ReplyTo,
		AllowedOrigins:  decodeAllowedOrigins(m.AllowedOrigins),
		DoubleOptIn:     m.DoubleOptIn,
		Status:          m.Status,
		SubscriberCount: subscriberCount,
		CreatedAt:       formatTime(m.CreatedAt),
		UpdatedAt:       formatTime(m.UpdatedAt),
	}
}

func toSubscriberDTO(m NewsletterSubscriber) SubscriberDTO {
	return SubscriberDTO{
		ID:             m.ID,
		ListID:         m.ListID,
		Email:          m.Email,
		Status:         m.Status,
		Source:         m.Source,
		Referer:        m.Referer,
		SubscribedAt:   formatOptionalTime(m.SubscribedAt),
		UnsubscribedAt: formatOptionalTime(m.UnsubscribedAt),
		CreatedAt:      formatTime(m.CreatedAt),
		UpdatedAt:      formatTime(m.UpdatedAt),
	}
}

func toIssueDTO(m NewsletterIssue) IssueDTO {
	return IssueDTO{
		ID:           m.ID,
		ListID:       m.ListID,
		Subject:      m.Subject,
		BodyMarkdown: m.BodyMarkdown,
		BodyHTML:     m.BodyHTML,
		Status:       m.Status,
		TotalCount:   m.TotalCount,
		SentCount:    m.SentCount,
		FailedCount:  m.FailedCount,
		SentAt:       formatOptionalTime(m.SentAt),
		CreatedAt:    formatTime(m.CreatedAt),
		UpdatedAt:    formatTime(m.UpdatedAt),
	}
}

func toDeliveryDTO(m NewsletterDelivery) DeliveryDTO {
	return DeliveryDTO{
		ID:           m.ID,
		IssueID:      m.IssueID,
		SubscriberID: m.SubscriberID,
		Email:        m.Email,
		Status:       m.Status,
		Error:        m.Error,
		SentAt:       formatOptionalTime(m.SentAt),
		CreatedAt:    formatTime(m.CreatedAt),
	}
}
