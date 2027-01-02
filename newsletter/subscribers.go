package newsletter

import (
	"context"
	"errors"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"gorm.io/gorm"
)

const (
	defaultPageLimit = 50
	maxPageLimit     = 200
	maxImportEmails  = 1000
)

type ListSubscribersInput struct {
	Ctx    huma.Context `json:"-"`
	ID     uint         `path:"id"`
	Status string       `query:"status"`
	Q      string       `query:"q"`
	Limit  int          `query:"limit"`
	Offset int          `query:"offset"`
}

func (i *ListSubscribersInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type ListSubscribersOutput struct {
	Body struct {
		Subscribers []SubscriberDTO `json:"subscribers"`
		Total       int64           `json:"total"`
	}
}

type ImportSubscribersInput struct {
	Ctx  huma.Context `json:"-"`
	ID   uint         `path:"id"`
	Body struct {
		Emails []string `json:"emails"`
		Source string   `json:"source,omitempty"`
		DryRun bool     `json:"dryRun,omitempty"`
	}
}

func (i *ImportSubscribersInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type ImportSubscribersOutput struct {
	Body struct {
		Inserted int `json:"inserted"`
		Skipped  int `json:"skipped"`
		Invalid  int `json:"invalid"`
	}
}

type DeleteSubscriberInput struct {
	Ctx   huma.Context `json:"-"`
	ID    uint         `path:"id"`
	SubID uint         `path:"subId"`
}

func (i *DeleteSubscriberInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

func (p *Plugin) ensureListOwned(orgID, listID uint) (*NewsletterList, error) {
	var list NewsletterList
	if err := p.db.Where("id = ? AND owner_id = ?", listID, orgID).First(&list).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("newsletter list not found")
		}
		return nil, huma.Error500InternalServerError("failed to load newsletter list")
	}
	return &list, nil
}

func clampLimitOffset(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = defaultPageLimit
	}
	if limit > maxPageLimit {
		limit = maxPageLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func (p *Plugin) listSubscribers(_ context.Context, input *ListSubscribersInput) (*ListSubscribersOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}
	if _, err := p.ensureListOwned(orgID, input.ID); err != nil {
		return nil, err
	}

	limit, offset := clampLimitOffset(input.Limit, input.Offset)
	q := p.db.Model(&NewsletterSubscriber{}).Where("owner_id = ? AND list_id = ?", orgID, input.ID)

	if status := strings.TrimSpace(input.Status); status != "" {
		switch status {
		case SubscriberStatusPending, SubscriberStatusSubscribed, SubscriberStatusUnsubscribed, SubscriberStatusBounced:
			q = q.Where("status = ?", status)
		default:
			return nil, huma.Error422UnprocessableEntity("invalid subscriber status filter")
		}
	}

	if search := strings.ToLower(strings.TrimSpace(input.Q)); search != "" {
		q = q.Where("LOWER(email) LIKE ?", "%"+search+"%")
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to count subscribers")
	}

	var rows []NewsletterSubscriber
	if err := q.Order("id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to list subscribers")
	}

	dtos := make([]SubscriberDTO, 0, len(rows))
	for _, s := range rows {
		dtos = append(dtos, toSubscriberDTO(s))
	}

	out := &ListSubscribersOutput{}
	out.Body.Subscribers = dtos
	out.Body.Total = total
	return out, nil
}

func (p *Plugin) importSubscribers(_ context.Context, input *ImportSubscribersInput) (*ImportSubscribersOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}
	if _, err := p.ensureListOwned(orgID, input.ID); err != nil {
		return nil, err
	}
	if len(input.Body.Emails) > maxImportEmails {
		return nil, huma.Error422UnprocessableEntity("import exceeds maximum of 1000 emails per call")
	}

	source := truncateString(input.Body.Source, 128)
	if source == "" {
		source = "import"
	}

	seen := make(map[string]struct{}, len(input.Body.Emails))
	validEmails := make([]string, 0, len(input.Body.Emails))
	invalidCount := 0
	skippedCount := 0

	for _, raw := range input.Body.Emails {
		norm, ok := normalizeEmail(raw)
		if !ok {
			invalidCount++
			continue
		}
		if _, dup := seen[norm]; dup {
			skippedCount++
			continue
		}
		seen[norm] = struct{}{}
		validEmails = append(validEmails, norm)
	}

	existingSet := make(map[string]struct{})
	if len(validEmails) > 0 {
		var existingEmails []string
		if err := p.db.Model(&NewsletterSubscriber{}).
			Where("owner_id = ? AND list_id = ? AND email IN ?", orgID, input.ID, validEmails).
			Pluck("email", &existingEmails).Error; err != nil {
			return nil, huma.Error500InternalServerError("failed to check existing subscribers")
		}
		for _, e := range existingEmails {
			existingSet[strings.ToLower(e)] = struct{}{}
		}
	}

	now := p.currentTime()
	toInsert := make([]NewsletterSubscriber, 0, len(validEmails))
	for _, email := range validEmails {
		if _, exists := existingSet[email]; exists {
			skippedCount++
			continue
		}
		unsubToken, err := generateRandomToken()
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to generate unsubscribe token")
		}
		toInsert = append(toInsert, NewsletterSubscriber{
			OwnerID:      orgID,
			ListID:       input.ID,
			Email:        email,
			Status:       SubscriberStatusSubscribed,
			Source:       source,
			UnsubToken:   unsubToken,
			SubscribedAt: &now,
			CreatedAt:    now,
			UpdatedAt:    now,
		})
	}

	if !input.Body.DryRun && len(toInsert) > 0 {
		if err := p.db.Create(&toInsert).Error; err != nil {
			return nil, huma.Error500InternalServerError("failed to import subscribers")
		}
	}

	out := &ImportSubscribersOutput{}
	out.Body.Inserted = len(toInsert)
	out.Body.Skipped = skippedCount
	out.Body.Invalid = invalidCount
	return out, nil
}

func (p *Plugin) deleteSubscriber(_ context.Context, input *DeleteSubscriberInput) (*DeletedOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}
	if _, err := p.ensureListOwned(orgID, input.ID); err != nil {
		return nil, err
	}

	res := p.db.Where("id = ? AND owner_id = ? AND list_id = ?", input.SubID, orgID, input.ID).Delete(&NewsletterSubscriber{})
	if res.Error != nil {
		return nil, huma.Error500InternalServerError("failed to delete subscriber")
	}
	if res.RowsAffected == 0 {
		return nil, huma.Error404NotFound("subscriber not found")
	}

	out := &DeletedOutput{}
	out.Body.Deleted = true
	return out, nil
}
