package newsletter

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/octarq-org/octarq/server/plugin"
)

func TestPluginMetadataAndHelpDocsFS(t *testing.T) {
	p := New()
	if p.Name() != "newsletter" {
		t.Fatalf("Name() = %q, want newsletter", p.Name())
	}
	if p.MCPTier() != "" {
		t.Fatalf("MCPTier() = %q, want empty", p.MCPTier())
	}
	prefixes := p.UnscopedPrefixes()
	if len(prefixes) != 1 || prefixes[0] != "/api/public/newsletter/" {
		t.Fatalf("UnscopedPrefixes() = %v", prefixes)
	}
	info := p.Describe()
	if info.Category != plugin.CategoryMessaging || len(info.Requires) != 1 || info.Requires[0] != "mail" {
		t.Fatalf("unexpected Describe(): %+v", info)
	}
	menus := p.Menus()
	if len(menus) != 1 || menus[0].Path != "/newsletter" || menus[0].Category != "Growth & Audience" || menus[0].Area != "operations" || menus[0].Order != 20 || menus[0].RequiredRole != "admin" {
		t.Fatalf("unexpected Menus(): %+v", menus)
	}

	docsFS := p.HelpDocsFS()
	if _, err := fs.ReadFile(docsFS, "docs/newsletter.md"); err != nil {
		t.Fatalf("missing docs/newsletter.md: %v", err)
	}
	if _, err := fs.ReadFile(docsFS, "docs/newsletter.zh.md"); err != nil {
		t.Fatalf("missing docs/newsletter.zh.md: %v", err)
	}
	if _, err := fs.ReadFile(docsFS, "SPEC.md"); err == nil {
		t.Fatalf("SPEC.md must not be embedded in HelpDocsFS")
	}
}

func TestMCPToolsRegistrationAndOrgIsolation(t *testing.T) {
	env := newTestEnv(t, true)
	ctx := context.Background()

	srv := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1.0"}, nil)
	env.plugin.RegisterMCP(srv)

	client := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "1.0"}, nil)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := srv.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer serverSession.Close()
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer clientSession.Close()

	toolsRes, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	names := map[string]bool{}
	for _, tool := range toolsRes.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{
		"newsletter_list_lists",
		"newsletter_list_subscribers",
		"newsletter_list_issues",
		"newsletter_create_draft_issue",
	} {
		if !names[want] {
			t.Errorf("MCP tool %s not registered; got %v", want, names)
		}
	}

	if _, _, err := env.plugin.mcpListLists(ctx, nil, mcpListListsInput{}); err == nil {
		t.Fatal("expected error when org missing from context")
	}

	list1 := NewsletterList{OwnerID: 1, ListKey: "l1", Name: "Org1 List", Status: ListStatusActive}
	list2 := NewsletterList{OwnerID: 2, ListKey: "l2", Name: "Org2 List", Status: ListStatusActive}
	env.db.Create(&list1)
	env.db.Create(&list2)
	env.db.Create(&NewsletterSubscriber{
		OwnerID:          1,
		ListID:           list1.ID,
		Email:            "sub1@example.com",
		Status:           SubscriberStatusSubscribed,
		ConfirmTokenHash: "secret-hash",
		UnsubToken:       "secret-unsub-token",
	})

	ctx1 := plugin.WithOrgID(ctx, 1)
	ctx2 := plugin.WithOrgID(ctx, 2)

	_, outLists, err := env.plugin.mcpListLists(ctx1, nil, mcpListListsInput{})
	if err != nil {
		t.Fatalf("mcpListLists: %v", err)
	}
	lists := outLists.([]NewsletterListDTO)
	if len(lists) != 1 || lists[0].ListKey != "l1" || lists[0].SubscriberCount != 1 {
		t.Fatalf("unexpected org1 lists: %+v", lists)
	}

	resSubs, outSubs, err := env.plugin.mcpListSubscribers(ctx1, nil, mcpListSubscribersInput{ListID: list1.ID})
	if err != nil {
		t.Fatalf("mcpListSubscribers: %v", err)
	}
	if len(outSubs.([]SubscriberDTO)) != 1 {
		t.Fatalf("expected 1 subscriber")
	}
	if tc, ok := resSubs.Content[0].(*mcp.TextContent); ok {
		if strings.Contains(tc.Text, "secret-unsub-token") || strings.Contains(tc.Text, "secret-hash") {
			t.Fatalf("MCP subscriber response leaked secret token: %s", tc.Text)
		}
	}

	if _, _, err := env.plugin.mcpListSubscribers(ctx2, nil, mcpListSubscribersInput{ListID: list1.ID}); err == nil {
		t.Fatal("org 2 must not list org 1 subscribers")
	}

	_, outDraft, err := env.plugin.mcpCreateDraftIssue(ctx1, nil, mcpCreateDraftIssueInput{
		ListID:       list1.ID,
		Subject:      "MCP Draft",
		BodyMarkdown: "**Hello** from MCP",
	})
	if err != nil {
		t.Fatalf("mcpCreateDraftIssue: %v", err)
	}
	draft := outDraft.(IssueDTO)
	if draft.Status != IssueStatusDraft || !strings.Contains(draft.BodyHTML, "<strong>Hello</strong>") {
		t.Fatalf("unexpected MCP draft: %+v", draft)
	}

	_, outIssues, err := env.plugin.mcpListIssues(ctx1, nil, mcpListIssuesInput{ListID: list1.ID})
	if err != nil {
		t.Fatalf("mcpListIssues: %v", err)
	}
	if len(outIssues.([]IssueDTO)) != 1 {
		t.Fatalf("expected 1 issue, got %d", len(outIssues.([]IssueDTO)))
	}

	if _, _, err := env.plugin.mcpListIssues(ctx2, nil, mcpListIssuesInput{ListID: list1.ID}); err == nil {
		t.Fatal("org 2 must not list org 1 issues")
	}
}
