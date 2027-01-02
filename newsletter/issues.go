package newsletter

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"gorm.io/gorm"
)

type ListIssuesInput struct {
	Ctx    huma.Context `json:"-"`
	ID     uint         `path:"id"`
	Limit  int          `query:"limit"`
	Offset int          `query:"offset"`
}

func (i *ListIssuesInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type ListIssuesOutput struct {
	Body struct {
		Issues []IssueDTO `json:"issues"`
		Total  int64      `json:"total"`
	}
}

type CreateIssueInput struct {
	Ctx  huma.Context `json:"-"`
	ID   uint         `path:"id"`
	Body struct {
		Subject      string `json:"subject"`
		BodyMarkdown string `json:"bodyMarkdown"`
	}
}

func (i *CreateIssueInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type IssueItemOutput struct {
	Body IssueDTO
}

type UpdateIssueInput struct {
	Ctx  huma.Context `json:"-"`
	ID   uint         `path:"id"`
	Body struct {
		Subject      string `json:"subject"`
		BodyMarkdown string `json:"bodyMarkdown"`
	}
}

func (i *UpdateIssueInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type DeleteIssueInput struct {
	Ctx huma.Context `json:"-"`
	ID  uint         `path:"id"`
}

func (i *DeleteIssueInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type TestIssueInput struct {
	Ctx  huma.Context `json:"-"`
	ID   uint         `path:"id"`
	Body struct {
		Email string `json:"email"`
	}
}

func (i *TestIssueInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type TestIssueOutput struct {
	Body struct {
		Sent bool `json:"sent"`
	}
}

type SendIssueInput struct {
	Ctx huma.Context `json:"-"`
	ID  uint         `path:"id"`
}

func (i *SendIssueInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type ListDeliveriesInput struct {
	Ctx    huma.Context `json:"-"`
	ID     uint         `path:"id"`
	Limit  int          `query:"limit"`
	Offset int          `query:"offset"`
}

func (i *ListDeliveriesInput) Resolve(ctx huma.Context) []error {
	i.Ctx = ctx
	return nil
}

type ListDeliveriesOutput struct {
	Body struct {
		Deliveries []DeliveryDTO `json:"deliveries"`
		Total      int64         `json:"total"`
	}
}

func (p *Plugin) listIssues(_ context.Context, input *ListIssuesInput) (*ListIssuesOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}
	if _, err := p.ensureListOwned(orgID, input.ID); err != nil {
		return nil, err
	}

	limit, offset := clampLimitOffset(input.Limit, input.Offset)
	q := p.db.Model(&NewsletterIssue{}).Where("owner_id = ? AND list_id = ?", orgID, input.ID)

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to count issues")
	}

	var rows []NewsletterIssue
	if err := q.Order("id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to list issues")
	}

	dtos := make([]IssueDTO, 0, len(rows))
	for _, is := range rows {
		dtos = append(dtos, toIssueDTO(is))
	}

	out := &ListIssuesOutput{}
	out.Body.Issues = dtos
	out.Body.Total = total
	return out, nil
}

func (p *Plugin) createIssue(_ context.Context, input *CreateIssueInput) (*IssueItemOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}
	if _, err := p.ensureListOwned(orgID, input.ID); err != nil {
		return nil, err
	}

	subject := strings.TrimSpace(input.Body.Subject)
	if subject == "" || len(subject) > 200 {
		return nil, huma.Error422UnprocessableEntity("subject must be 1 to 200 characters")
	}
	bodyMarkdown := strings.TrimSpace(input.Body.BodyMarkdown)
	if bodyMarkdown == "" {
		return nil, huma.Error422UnprocessableEntity("bodyMarkdown is required")
	}

	now := p.currentTime()
	issue := NewsletterIssue{
		OwnerID:      orgID,
		ListID:       input.ID,
		Subject:      subject,
		BodyMarkdown: bodyMarkdown,
		BodyHTML:     renderSafeMarkdown(bodyMarkdown),
		Status:       IssueStatusDraft,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := p.db.Create(&issue).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to create issue")
	}

	return &IssueItemOutput{Body: toIssueDTO(issue)}, nil
}

func (p *Plugin) updateIssue(_ context.Context, input *UpdateIssueInput) (*IssueItemOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}

	var issue NewsletterIssue
	if err := p.db.Where("id = ? AND owner_id = ?", input.ID, orgID).First(&issue).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("issue not found")
		}
		return nil, huma.Error500InternalServerError("failed to load issue")
	}
	if issue.Status != IssueStatusDraft {
		return nil, huma.Error409Conflict("only draft issues can be updated")
	}

	subject := strings.TrimSpace(input.Body.Subject)
	if subject == "" || len(subject) > 200 {
		return nil, huma.Error422UnprocessableEntity("subject must be 1 to 200 characters")
	}
	bodyMarkdown := strings.TrimSpace(input.Body.BodyMarkdown)
	if bodyMarkdown == "" {
		return nil, huma.Error422UnprocessableEntity("bodyMarkdown is required")
	}

	now := p.currentTime()
	bodyHTML := renderSafeMarkdown(bodyMarkdown)
	res := p.db.Model(&NewsletterIssue{}).
		Where("id = ? AND owner_id = ? AND status = ?", issue.ID, orgID, IssueStatusDraft).
		Updates(map[string]any{
			"subject":       subject,
			"body_markdown": bodyMarkdown,
			"body_html":     bodyHTML,
			"updated_at":    now,
		})
	if res.Error != nil {
		return nil, huma.Error500InternalServerError("failed to update issue")
	}
	if res.RowsAffected == 0 {
		return nil, huma.Error409Conflict("only draft issues can be updated")
	}

	issue.Subject = subject
	issue.BodyMarkdown = bodyMarkdown
	issue.BodyHTML = bodyHTML
	issue.UpdatedAt = now
	return &IssueItemOutput{Body: toIssueDTO(issue)}, nil
}

func (p *Plugin) deleteIssue(_ context.Context, input *DeleteIssueInput) (*DeletedOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}

	var issue NewsletterIssue
	if err := p.db.Where("id = ? AND owner_id = ?", input.ID, orgID).First(&issue).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("issue not found")
		}
		return nil, huma.Error500InternalServerError("failed to load issue")
	}
	if issue.Status != IssueStatusDraft {
		return nil, huma.Error409Conflict("only draft issues can be deleted")
	}

	res := p.db.Where("id = ? AND owner_id = ? AND status = ?", issue.ID, orgID, IssueStatusDraft).Delete(&NewsletterIssue{})
	if res.Error != nil {
		return nil, huma.Error500InternalServerError("failed to delete issue")
	}
	if res.RowsAffected == 0 {
		return nil, huma.Error409Conflict("only draft issues can be deleted")
	}

	out := &DeletedOutput{}
	out.Body.Deleted = true
	return out, nil
}

func (p *Plugin) testIssue(_ context.Context, input *TestIssueInput) (*TestIssueOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}

	email, ok := normalizeEmail(input.Body.Email)
	if !ok {
		return nil, huma.Error422UnprocessableEntity("invalid test email address")
	}

	var issue NewsletterIssue
	if err := p.db.Where("id = ? AND owner_id = ?", input.ID, orgID).First(&issue).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("issue not found")
		}
		return nil, huma.Error500InternalServerError("failed to load issue")
	}

	sender, hasSender := p.messagingSender()
	if !hasSender {
		return nil, huma.Error503ServiceUnavailable("email delivery service unavailable")
	}

	subject := "[Test] " + issue.Subject
	if err := sender(orgID, email, subject, issue.BodyHTML, issue.BodyMarkdown, nil); err != nil {
		return nil, huma.Error503ServiceUnavailable("failed to send test email")
	}

	out := &TestIssueOutput{}
	out.Body.Sent = true
	return out, nil
}

func (p *Plugin) sendIssue(_ context.Context, input *SendIssueInput) (*IssueItemOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}

	var issue NewsletterIssue
	if err := p.db.Where("id = ? AND owner_id = ?", input.ID, orgID).First(&issue).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("issue not found")
		}
		return nil, huma.Error500InternalServerError("failed to load issue")
	}

	sender, hasSender := p.messagingSender()
	if !hasSender {
		return nil, huma.Error503ServiceUnavailable("email delivery service unavailable")
	}
	baseURL, hasBase := p.resolveBaseURL(r)
	if !hasBase {
		return nil, huma.Error503ServiceUnavailable("public base URL unavailable")
	}

	claimTime := p.currentTime()
	claim := p.db.Model(&NewsletterIssue{}).
		Where("id = ? AND owner_id = ? AND status = ?", issue.ID, orgID, IssueStatusDraft).
		Updates(map[string]any{
			"status":     IssueStatusSending,
			"updated_at": claimTime,
		})
	if claim.Error != nil {
		return nil, huma.Error500InternalServerError("failed to claim issue for sending")
	}
	if claim.RowsAffected == 0 {
		return nil, huma.Error409Conflict("issue is not in draft status")
	}

	var subscribers []NewsletterSubscriber
	if err := p.db.Where("owner_id = ? AND list_id = ? AND status = ?", orgID, issue.ListID, SubscriberStatusSubscribed).
		Order("id ASC").
		Find(&subscribers).Error; err != nil {
		_ = p.db.Model(&NewsletterIssue{}).
			Where("id = ? AND owner_id = ? AND status = ?", issue.ID, orgID, IssueStatusSending).
			Updates(map[string]any{"status": IssueStatusDraft, "updated_at": p.currentTime()}).Error
		return nil, huma.Error500InternalServerError("failed to load subscribers")
	}

	totalCount := len(subscribers)
	sentCount := 0
	failedCount := 0

	for i := range subscribers {
		sub := subscribers[i]
		delivNow := p.currentTime()
		delivery := NewsletterDelivery{
			OwnerID:      orgID,
			IssueID:      issue.ID,
			SubscriberID: sub.ID,
			Email:        sub.Email,
			Status:       DeliveryStatusPending,
			CreatedAt:    delivNow,
			UpdatedAt:    delivNow,
		}
		if err := p.db.Create(&delivery).Error; err != nil {
			failedCount++
			continue
		}

		if sub.UnsubToken == "" {
			tok, genErr := generateRandomToken()
			if genErr != nil {
				failedCount++
				_ = p.db.Model(&delivery).Updates(map[string]any{
					"status":     DeliveryStatusFailed,
					"error":      "failed to generate unsubscribe token",
					"updated_at": p.currentTime(),
				}).Error
				continue
			}
			if updErr := p.db.Model(&sub).Update("unsub_token", tok).Error; updErr != nil {
				failedCount++
				_ = p.db.Model(&delivery).Updates(map[string]any{
					"status":     DeliveryStatusFailed,
					"error":      "failed to persist unsubscribe token",
					"updated_at": p.currentTime(),
				}).Error
				continue
			}
			sub.UnsubToken = tok
		}

		unsubURL := baseURL + "/api/public/newsletter/unsubscribe?token=" + url.QueryEscape(sub.UnsubToken)
		htmlBody := issue.BodyHTML + fmt.Sprintf(
			`<hr style="margin-top:32px;border:none;border-top:1px solid #e5e7eb"><p style="font-size:12px;color:#6b7280"><a href="%s">Unsubscribe</a></p>`,
			html.EscapeString(unsubURL),
		)
		textBody := issue.BodyMarkdown + "\n\n---\nUnsubscribe: " + unsubURL

		headers := map[string]string{
			"List-Unsubscribe":      "<" + unsubURL + ">",
			"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
		}
		if sendErr := sender(orgID, sub.Email, issue.Subject, htmlBody, textBody, headers); sendErr != nil {
			failedCount++
			failNow := p.currentTime()
			_ = p.db.Model(&delivery).Updates(map[string]any{
				"status":     DeliveryStatusFailed,
				"error":      truncateString(sendErr.Error(), 512),
				"updated_at": failNow,
			}).Error
		} else {
			sentCount++
			sentNow := p.currentTime()
			_ = p.db.Model(&delivery).Updates(map[string]any{
				"status":     DeliveryStatusSent,
				"sent_at":    &sentNow,
				"updated_at": sentNow,
			}).Error
		}
	}

	finalStatus := IssueStatusSent
	if totalCount > 0 && sentCount == 0 && failedCount > 0 {
		finalStatus = IssueStatusFailed
	}

	doneTime := p.currentTime()
	finalUpdates := map[string]any{
		"status":       finalStatus,
		"total_count":  totalCount,
		"sent_count":   sentCount,
		"failed_count": failedCount,
		"updated_at":   doneTime,
	}
	if finalStatus == IssueStatusSent {
		finalUpdates["sent_at"] = &doneTime
	}
	if err := p.db.Model(&NewsletterIssue{}).
		Where("id = ? AND owner_id = ?", issue.ID, orgID).
		Updates(finalUpdates).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to finalize issue status")
	}

	issue.Status = finalStatus
	issue.TotalCount = totalCount
	issue.SentCount = sentCount
	issue.FailedCount = failedCount
	if finalStatus == IssueStatusSent {
		issue.SentAt = &doneTime
	}
	issue.UpdatedAt = doneTime

	return &IssueItemOutput{Body: toIssueDTO(issue)}, nil
}

func (p *Plugin) listDeliveries(_ context.Context, input *ListDeliveriesInput) (*ListDeliveriesOutput, error) {
	r, _ := humago.Unwrap(input.Ctx)
	orgID, err := p.requireAdmin(r)
	if err != nil {
		return nil, err
	}

	var issue NewsletterIssue
	if err := p.db.Where("id = ? AND owner_id = ?", input.ID, orgID).First(&issue).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("issue not found")
		}
		return nil, huma.Error500InternalServerError("failed to load issue")
	}

	limit, offset := clampLimitOffset(input.Limit, input.Offset)
	q := p.db.Model(&NewsletterDelivery{}).Where("owner_id = ? AND issue_id = ?", orgID, issue.ID)

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to count deliveries")
	}

	var rows []NewsletterDelivery
	if err := q.Order("id ASC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, huma.Error500InternalServerError("failed to list deliveries")
	}

	dtos := make([]DeliveryDTO, 0, len(rows))
	for _, d := range rows {
		dtos = append(dtos, toDeliveryDTO(d))
	}

	out := &ListDeliveriesOutput{}
	out.Body.Deliveries = dtos
	out.Body.Total = total
	return out, nil
}
