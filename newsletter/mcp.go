package newsletter

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/octarq-org/octarq/server/plugin"
	"gorm.io/gorm"
)

var (
	errNoOrgInContext = errors.New("no workspace in this request")
	errDBUnavailable  = errors.New("database unavailable")
)

type mcpListListsInput struct{}

type mcpListSubscribersInput struct {
	ListID uint   `json:"listId" jsonschema:"Newsletter list ID"`
	Status string `json:"status,omitempty" jsonschema:"Optional status filter: pending, subscribed, unsubscribed, or bounced"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Maximum number of subscribers to return (default 50, max 200)"`
}

type mcpListIssuesInput struct {
	ListID uint `json:"listId" jsonschema:"Newsletter list ID"`
	Limit  int  `json:"limit,omitempty" jsonschema:"Maximum number of issues to return (default 50, max 200)"`
}

type mcpCreateDraftIssueInput struct {
	ListID       uint   `json:"listId" jsonschema:"Newsletter list ID"`
	Subject      string `json:"subject" jsonschema:"Issue subject line (1-200 characters)"`
	BodyMarkdown string `json:"bodyMarkdown" jsonschema:"Issue body in Markdown format"`
}

func (*Plugin) MCPTier() string { return "" }

func (p *Plugin) RegisterMCP(srv *mcp.Server) {
	plugin.AddMCPTool(srv, "newsletter", &mcp.Tool{
		Name:        "newsletter_list_lists",
		Description: "List all newsletter lists in the active workspace with subscriber counts.",
	}, p.mcpListLists)

	plugin.AddMCPTool(srv, "newsletter", &mcp.Tool{
		Name:        "newsletter_list_subscribers",
		Description: "List subscribers for a newsletter list in the active workspace, optionally filtered by status.",
	}, p.mcpListSubscribers)

	plugin.AddMCPTool(srv, "newsletter", &mcp.Tool{
		Name:        "newsletter_list_issues",
		Description: "List newsletter issues for a list in the active workspace.",
	}, p.mcpListIssues)

	plugin.AddMCPTool(srv, "newsletter", &mcp.Tool{
		Name:        "newsletter_create_draft_issue",
		Description: "Create a new draft newsletter issue from Markdown in the active workspace.",
	}, p.mcpCreateDraftIssue)
}

func (p *Plugin) mcpListLists(ctx context.Context, _ *mcp.CallToolRequest, _ mcpListListsInput) (*mcp.CallToolResult, any, error) {
	orgID := plugin.OrgIDFromContext(ctx)
	if orgID == 0 {
		return nil, nil, errNoOrgInContext
	}
	if p.db == nil {
		return nil, nil, errDBUnavailable
	}

	var lists []NewsletterList
	if err := p.db.WithContext(ctx).Where("owner_id = ?", orgID).Order("id DESC").Find(&lists).Error; err != nil {
		return nil, nil, err
	}

	counts := p.subscribedCountsByList(orgID)
	out := make([]NewsletterListDTO, 0, len(lists))
	for _, l := range lists {
		out = append(out, toListDTO(l, counts[l.ID]))
	}
	return jsonResult(out)
}

func (p *Plugin) mcpListSubscribers(ctx context.Context, _ *mcp.CallToolRequest, in mcpListSubscribersInput) (*mcp.CallToolResult, any, error) {
	orgID := plugin.OrgIDFromContext(ctx)
	if orgID == 0 {
		return nil, nil, errNoOrgInContext
	}
	if p.db == nil {
		return nil, nil, errDBUnavailable
	}
	if in.ListID == 0 {
		return nil, nil, errors.New("listId is required")
	}

	var list NewsletterList
	if err := p.db.WithContext(ctx).Where("id = ? AND owner_id = ?", in.ListID, orgID).First(&list).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, errors.New("newsletter list not found")
		}
		return nil, nil, err
	}

	limit, _ := clampLimitOffset(in.Limit, 0)
	q := p.db.WithContext(ctx).Model(&NewsletterSubscriber{}).Where("owner_id = ? AND list_id = ?", orgID, list.ID)
	if status := strings.TrimSpace(in.Status); status != "" {
		switch status {
		case SubscriberStatusPending, SubscriberStatusSubscribed, SubscriberStatusUnsubscribed, SubscriberStatusBounced:
			q = q.Where("status = ?", status)
		default:
			return nil, nil, errors.New("invalid subscriber status filter")
		}
	}

	var rows []NewsletterSubscriber
	if err := q.Order("id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, nil, err
	}

	out := make([]SubscriberDTO, 0, len(rows))
	for _, s := range rows {
		out = append(out, toSubscriberDTO(s))
	}
	return jsonResult(out)
}

func (p *Plugin) mcpListIssues(ctx context.Context, _ *mcp.CallToolRequest, in mcpListIssuesInput) (*mcp.CallToolResult, any, error) {
	orgID := plugin.OrgIDFromContext(ctx)
	if orgID == 0 {
		return nil, nil, errNoOrgInContext
	}
	if p.db == nil {
		return nil, nil, errDBUnavailable
	}
	if in.ListID == 0 {
		return nil, nil, errors.New("listId is required")
	}

	var list NewsletterList
	if err := p.db.WithContext(ctx).Where("id = ? AND owner_id = ?", in.ListID, orgID).First(&list).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, errors.New("newsletter list not found")
		}
		return nil, nil, err
	}

	limit, _ := clampLimitOffset(in.Limit, 0)
	var rows []NewsletterIssue
	if err := p.db.WithContext(ctx).Where("owner_id = ? AND list_id = ?", orgID, list.ID).Order("id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, nil, err
	}

	out := make([]IssueDTO, 0, len(rows))
	for _, is := range rows {
		out = append(out, toIssueDTO(is))
	}
	return jsonResult(out)
}

func (p *Plugin) mcpCreateDraftIssue(ctx context.Context, _ *mcp.CallToolRequest, in mcpCreateDraftIssueInput) (*mcp.CallToolResult, any, error) {
	orgID := plugin.OrgIDFromContext(ctx)
	if orgID == 0 {
		return nil, nil, errNoOrgInContext
	}
	if p.db == nil {
		return nil, nil, errDBUnavailable
	}
	if in.ListID == 0 {
		return nil, nil, errors.New("listId is required")
	}

	var list NewsletterList
	if err := p.db.WithContext(ctx).Where("id = ? AND owner_id = ?", in.ListID, orgID).First(&list).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, errors.New("newsletter list not found")
		}
		return nil, nil, err
	}

	subject := strings.TrimSpace(in.Subject)
	if subject == "" || len(subject) > 200 {
		return nil, nil, errors.New("subject must be 1 to 200 characters")
	}
	bodyMarkdown := strings.TrimSpace(in.BodyMarkdown)
	if bodyMarkdown == "" {
		return nil, nil, errors.New("bodyMarkdown is required")
	}

	now := p.currentTime()
	issue := NewsletterIssue{
		OwnerID:      orgID,
		ListID:       list.ID,
		Subject:      subject,
		BodyMarkdown: bodyMarkdown,
		BodyHTML:     renderSafeMarkdown(bodyMarkdown),
		Status:       IssueStatusDraft,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := p.db.WithContext(ctx).Create(&issue).Error; err != nil {
		return nil, nil, err
	}

	return jsonResult(toIssueDTO(issue))
}

func jsonResult[T any](v T) (*mcp.CallToolResult, any, error) {
	buf, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(buf)}},
	}, v, nil
}
