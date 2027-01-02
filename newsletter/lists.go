package newsletter

import (
	"context"
	"errors"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"gorm.io/gorm"
)

type ListListsInput struct {
	Ctx huma.Context `json:"-"`
}

func (i *ListListsInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type ListListsOutput struct {
	Body struct {
		Lists []NewsletterListDTO `json:"lists"`
		Total int64               `json:"total"`
	}
}

type CreateListInput struct {
	Ctx  huma.Context `json:"-"`
	Body struct {
		ListKey        string   `json:"listKey"`
		Name           string   `json:"name"`
		Description    string   `json:"description,omitempty"`
		FromName       string   `json:"fromName,omitempty"`
		ReplyTo        string   `json:"replyTo,omitempty"`
		AllowedOrigins []string `json:"allowedOrigins,omitempty"`
		DoubleOptIn    *bool    `json:"doubleOptIn,omitempty"`
		Status         string   `json:"status,omitempty"`
	}
}

func (i *CreateListInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type ListItemOutput struct {
	Body NewsletterListDTO
}

type UpdateListInput struct {
	Ctx  huma.Context `json:"-"`
	ID   uint         `path:"id"`
	Body struct {
		Name           string   `json:"name"`
		Description    string   `json:"description,omitempty"`
		FromName       string   `json:"fromName,omitempty"`
		ReplyTo        string   `json:"replyTo,omitempty"`
		AllowedOrigins []string `json:"allowedOrigins,omitempty"`
		DoubleOptIn    *bool    `json:"doubleOptIn,omitempty"`
		Status         string   `json:"status"`
	}
}

func (i *UpdateListInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type DeleteListInput struct {
	Ctx huma.Context `json:"-"`
	ID  uint         `path:"id"`
}

func (i *DeleteListInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type DeletedOutput struct {
	Body struct {
		Deleted bool `json:"deleted"`
	}
}

func (p *Plugin) listLists(_ context.Context, input *ListListsInput) (*ListListsOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}

	var lists []NewsletterList
	if err := p.db.Where("owner_id = ?", orgID).Order("id DESC").Find(&lists).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to list newsletter lists")
	}

	counts := p.subscribedCountsByList(orgID)
	dtos := make([]NewsletterListDTO, 0, len(lists))
	for _, l := range lists {
		dtos = append(dtos, toListDTO(l, counts[l.ID]))
	}

	out := &ListListsOutput{}
	out.Body.Lists = dtos
	out.Body.Total = int64(len(dtos))
	return out, nil
}

func (p *Plugin) createList(_ context.Context, input *CreateListInput) (*ListItemOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}

	listKey := strings.TrimSpace(input.Body.ListKey)
	if !validateListKey(listKey) {
		return nil, huma.Error422UnprocessableEntity("listKey must match ^[a-z0-9][a-z0-9_-]{0,63}$")
	}
	name := strings.TrimSpace(input.Body.Name)
	if name == "" || len(name) > 128 {
		return nil, huma.Error422UnprocessableEntity("name must be 1 to 128 characters")
	}
	description := strings.TrimSpace(input.Body.Description)
	if len(description) > 512 {
		return nil, huma.Error422UnprocessableEntity("description must be at most 512 characters")
	}
	fromName := strings.TrimSpace(input.Body.FromName)
	if len(fromName) > 128 {
		return nil, huma.Error422UnprocessableEntity("fromName must be at most 128 characters")
	}
	replyTo := strings.TrimSpace(input.Body.ReplyTo)
	if replyTo != "" {
		normReply, ok := normalizeEmail(replyTo)
		if !ok {
			return nil, huma.Error422UnprocessableEntity("replyTo must be a valid email address")
		}
		replyTo = normReply
	}

	origins, ok := validateAllowedOrigins(input.Body.AllowedOrigins)
	if !ok {
		return nil, huma.Error422UnprocessableEntity("allowedOrigins must contain exact http(s)://host[:port] origins without wildcards")
	}

	doubleOptIn := true
	if input.Body.DoubleOptIn != nil {
		doubleOptIn = *input.Body.DoubleOptIn
	}

	status := strings.TrimSpace(input.Body.Status)
	if status == "" {
		status = ListStatusActive
	}
	if status != ListStatusActive && status != ListStatusInactive {
		return nil, huma.Error422UnprocessableEntity("status must be active or inactive")
	}

	var existing int64
	if err := p.db.Model(&NewsletterList{}).Where("owner_id = ? AND list_key = ?", orgID, listKey).Count(&existing).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to check listKey uniqueness")
	}
	if existing > 0 {
		return nil, huma.Error409Conflict("listKey already exists")
	}

	now := p.currentTime()
	list := NewsletterList{
		OwnerID:        orgID,
		ListKey:        listKey,
		Name:           name,
		Description:    description,
		FromName:       fromName,
		ReplyTo:        replyTo,
		AllowedOrigins: encodeAllowedOrigins(origins),
		DoubleOptIn:    doubleOptIn,
		Status:         status,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := p.db.Create(&list).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to create newsletter list")
	}

	return &ListItemOutput{Body: toListDTO(list, 0)}, nil
}

func (p *Plugin) updateList(_ context.Context, input *UpdateListInput) (*ListItemOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}

	var list NewsletterList
	if err := p.db.Where("id = ? AND owner_id = ?", input.ID, orgID).First(&list).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("newsletter list not found")
		}
		return nil, huma.Error500InternalServerError("failed to load newsletter list")
	}

	name := strings.TrimSpace(input.Body.Name)
	if name == "" || len(name) > 128 {
		return nil, huma.Error422UnprocessableEntity("name must be 1 to 128 characters")
	}
	description := strings.TrimSpace(input.Body.Description)
	if len(description) > 512 {
		return nil, huma.Error422UnprocessableEntity("description must be at most 512 characters")
	}
	fromName := strings.TrimSpace(input.Body.FromName)
	if len(fromName) > 128 {
		return nil, huma.Error422UnprocessableEntity("fromName must be at most 128 characters")
	}
	replyTo := strings.TrimSpace(input.Body.ReplyTo)
	if replyTo != "" {
		normReply, ok := normalizeEmail(replyTo)
		if !ok {
			return nil, huma.Error422UnprocessableEntity("replyTo must be a valid email address")
		}
		replyTo = normReply
	}

	origins, ok := validateAllowedOrigins(input.Body.AllowedOrigins)
	if !ok {
		return nil, huma.Error422UnprocessableEntity("allowedOrigins must contain exact http(s)://host[:port] origins without wildcards")
	}

	status := strings.TrimSpace(input.Body.Status)
	if status != ListStatusActive && status != ListStatusInactive {
		return nil, huma.Error422UnprocessableEntity("status must be active or inactive")
	}

	doubleOptIn := list.DoubleOptIn
	if input.Body.DoubleOptIn != nil {
		doubleOptIn = *input.Body.DoubleOptIn
	}

	now := p.currentTime()
	updates := map[string]any{
		"name":            name,
		"description":     description,
		"from_name":       fromName,
		"reply_to":        replyTo,
		"allowed_origins": encodeAllowedOrigins(origins),
		"double_opt_in":   doubleOptIn,
		"status":          status,
		"updated_at":      now,
	}
	if err := p.db.Model(&list).Updates(updates).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to update newsletter list")
	}

	list.Name = name
	list.Description = description
	list.FromName = fromName
	list.ReplyTo = replyTo
	list.AllowedOrigins = encodeAllowedOrigins(origins)
	list.DoubleOptIn = doubleOptIn
	list.Status = status
	list.UpdatedAt = now

	var subCount int64
	p.db.Model(&NewsletterSubscriber{}).Where("owner_id = ? AND list_id = ? AND status = ?", orgID, list.ID, SubscriberStatusSubscribed).Count(&subCount)

	return &ListItemOutput{Body: toListDTO(list, subCount)}, nil
}

func (p *Plugin) deleteList(_ context.Context, input *DeleteListInput) (*DeletedOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}

	var list NewsletterList
	if err := p.db.Where("id = ? AND owner_id = ?", input.ID, orgID).First(&list).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("newsletter list not found")
		}
		return nil, huma.Error500InternalServerError("failed to load newsletter list")
	}

	var subCount int64
	if err := p.db.Model(&NewsletterSubscriber{}).Where("owner_id = ? AND list_id = ?", orgID, list.ID).Count(&subCount).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to check subscribers")
	}
	if subCount > 0 {
		return nil, huma.Error409Conflict("cannot delete list with existing subscribers")
	}

	var issueCount int64
	if err := p.db.Model(&NewsletterIssue{}).Where("owner_id = ? AND list_id = ?", orgID, list.ID).Count(&issueCount).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to check issues")
	}
	if issueCount > 0 {
		return nil, huma.Error409Conflict("cannot delete list with existing issues")
	}

	if err := p.db.Where("id = ? AND owner_id = ?", list.ID, orgID).Delete(&NewsletterList{}).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to delete newsletter list")
	}

	out := &DeletedOutput{}
	out.Body.Deleted = true
	return out, nil
}

func (p *Plugin) subscribedCountsByList(orgID uint) map[uint]int64 {
	type row struct {
		ListID uint
		Count  int64
	}
	var rows []row
	p.db.Model(&NewsletterSubscriber{}).
		Select("list_id, COUNT(*) as count").
		Where("owner_id = ? AND status = ?", orgID, SubscriberStatusSubscribed).
		Group("list_id").
		Scan(&rows)
	out := make(map[uint]int64, len(rows))
	for _, r := range rows {
		out[r.ListID] = r.Count
	}
	return out
}
