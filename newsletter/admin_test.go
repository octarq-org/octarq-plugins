package newsletter

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestAdminRoleGateFailClosed(t *testing.T) {
	env := newTestEnv(t, true)

	recUnauth := env.doAdmin(http.MethodGet, "/api/newsletter/lists", nil, 0, 1, "admin")
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without user, got %d", recUnauth.Code)
	}

	recNoOrg := env.doAdmin(http.MethodGet, "/api/newsletter/lists", nil, 1, 0, "admin")
	if recNoOrg.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without org, got %d", recNoOrg.Code)
	}

	recMember := env.doAdmin(http.MethodGet, "/api/newsletter/lists", nil, 1, 1, "member")
	if recMember.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for member role, got %d", recMember.Code)
	}

	recAdmin := env.doAdmin(http.MethodGet, "/api/newsletter/lists", nil, 1, 1, "admin")
	if recAdmin.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin, got %d body=%s", recAdmin.Code, recAdmin.Body.String())
	}
}

func TestAdminListCRUDAndCrossOrgIsolation(t *testing.T) {
	env := newTestEnv(t, true)

	rec := env.doAdmin(http.MethodPost, "/api/newsletter/lists", map[string]any{
		"listKey":        "product-news",
		"name":           "Product News",
		"description":    "Monthly release notes",
		"fromName":       "Acme Team",
		"replyTo":        "reply@acme.test",
		"allowedOrigins": []string{"https://acme.test/"},
		"doubleOptIn":    true,
	}, 1, 1, "admin")
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d body=%s", rec.Code, rec.Body.String())
	}
	var created NewsletterListDTO
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.ListKey != "product-news" || len(created.AllowedOrigins) != 1 || created.AllowedOrigins[0] != "https://acme.test" {
		t.Fatalf("unexpected created list: %+v", created)
	}

	recDup := env.doAdmin(http.MethodPost, "/api/newsletter/lists", map[string]any{
		"listKey": "product-news",
		"name":    "Duplicate",
	}, 1, 1, "admin")
	if recDup.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate listKey, got %d", recDup.Code)
	}

	recWildcard := env.doAdmin(http.MethodPost, "/api/newsletter/lists", map[string]any{
		"listKey":        "bad-origin",
		"name":           "Bad",
		"allowedOrigins": []string{"https://*.acme.test"},
	}, 1, 1, "admin")
	if recWildcard.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for wildcard origin, got %d", recWildcard.Code)
	}

	recUpd := env.doAdmin(http.MethodPut, fmt.Sprintf("/api/newsletter/lists/%d", created.ID), map[string]any{
		"name":           "Product News Updated",
		"allowedOrigins": []string{"https://blog.acme.test"},
		"status":         "active",
	}, 1, 1, "admin")
	if recUpd.Code != http.StatusOK {
		t.Fatalf("expected 200 on update, got %d body=%s", recUpd.Code, recUpd.Body.String())
	}

	recCross := env.doAdmin(http.MethodPut, fmt.Sprintf("/api/newsletter/lists/%d", created.ID), map[string]any{
		"name":   "Hijack",
		"status": "active",
	}, 2, 2, "admin")
	if recCross.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-org list update, got %d", recCross.Code)
	}

	recDelCross := env.doAdmin(http.MethodDelete, fmt.Sprintf("/api/newsletter/lists/%d", created.ID), nil, 2, 2, "admin")
	if recDelCross.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-org list delete, got %d", recDelCross.Code)
	}

	recDel := env.doAdmin(http.MethodDelete, fmt.Sprintf("/api/newsletter/lists/%d", created.ID), nil, 1, 1, "admin")
	if recDel.Code != http.StatusOK {
		t.Fatalf("expected 200 on empty list delete, got %d body=%s", recDel.Code, recDel.Body.String())
	}
}

func TestAdminSubscribersImportAndTokenRedaction(t *testing.T) {
	env := newTestEnv(t, true)
	recCreate := env.doAdmin(http.MethodPost, "/api/newsletter/lists", map[string]any{
		"listKey": "main",
		"name":    "Main List",
	}, 1, 1, "admin")
	var list NewsletterListDTO
	_ = json.Unmarshal(recCreate.Body.Bytes(), &list)

	recDry := env.doAdmin(http.MethodPost, fmt.Sprintf("/api/newsletter/lists/%d/subscribers/import", list.ID), map[string]any{
		"emails": []string{"a@example.com", "A@example.com", "bad-email", "b@example.com"},
		"source": "csv",
		"dryRun": true,
	}, 1, 1, "admin")
	if recDry.Code != http.StatusOK {
		t.Fatalf("expected 200 on dryRun import, got %d body=%s", recDry.Code, recDry.Body.String())
	}
	var dryOut struct {
		Inserted int `json:"inserted"`
		Skipped  int `json:"skipped"`
		Invalid  int `json:"invalid"`
	}
	_ = json.Unmarshal(recDry.Body.Bytes(), &dryOut)
	if dryOut.Inserted != 2 || dryOut.Skipped != 1 || dryOut.Invalid != 1 {
		t.Fatalf("unexpected dryRun counts: %+v", dryOut)
	}

	recImp := env.doAdmin(http.MethodPost, fmt.Sprintf("/api/newsletter/lists/%d/subscribers/import", list.ID), map[string]any{
		"emails": []string{"a@example.com", "b@example.com", "bad"},
		"source": "csv",
	}, 1, 1, "admin")
	if recImp.Code != http.StatusOK {
		t.Fatalf("expected 200 on import, got %d", recImp.Code)
	}

	recList := env.doAdmin(http.MethodGet, fmt.Sprintf("/api/newsletter/lists/%d/subscribers?status=subscribed&q=a@", list.ID), nil, 1, 1, "admin")
	if recList.Code != http.StatusOK {
		t.Fatalf("expected 200 on list subscribers, got %d", recList.Code)
	}
	rawJSON := recList.Body.String()
	if strings.Contains(rawJSON, "unsubToken") || strings.Contains(rawJSON, "unsub_token") || strings.Contains(rawJSON, "confirmTokenHash") || strings.Contains(rawJSON, "confirm_token_hash") {
		t.Fatalf("subscriber response leaked secret token field: %s", rawJSON)
	}
	var listResp struct {
		Subscribers []SubscriberDTO `json:"subscribers"`
		Total       int64           `json:"total"`
	}
	_ = json.Unmarshal(recList.Body.Bytes(), &listResp)
	if listResp.Total != 1 || len(listResp.Subscribers) != 1 || listResp.Subscribers[0].Email != "a@example.com" {
		t.Fatalf("unexpected filtered subscribers: %+v", listResp)
	}

	recDelListBlocked := env.doAdmin(http.MethodDelete, fmt.Sprintf("/api/newsletter/lists/%d", list.ID), nil, 1, 1, "admin")
	if recDelListBlocked.Code != http.StatusConflict {
		t.Fatalf("expected 409 deleting list with subscribers, got %d", recDelListBlocked.Code)
	}

	recDelSub := env.doAdmin(http.MethodDelete, fmt.Sprintf("/api/newsletter/lists/%d/subscribers/%d", list.ID, listResp.Subscribers[0].ID), nil, 1, 1, "admin")
	if recDelSub.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting subscriber, got %d", recDelSub.Code)
	}

	tooMany := make([]string, 1001)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("u%d@example.com", i)
	}
	recTooMany := env.doAdmin(http.MethodPost, fmt.Sprintf("/api/newsletter/lists/%d/subscribers/import", list.ID), map[string]any{
		"emails": tooMany,
	}, 1, 1, "admin")
	if recTooMany.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for >1000 emails, got %d", recTooMany.Code)
	}
}

func TestAdminIssueLifecycleSendAndDeliveries(t *testing.T) {
	env := newTestEnv(t, true)
	recList := env.doAdmin(http.MethodPost, "/api/newsletter/lists", map[string]any{
		"listKey": "releases",
		"name":    "Releases",
	}, 1, 1, "admin")
	var list NewsletterListDTO
	_ = json.Unmarshal(recList.Body.Bytes(), &list)

	env.doAdmin(http.MethodPost, fmt.Sprintf("/api/newsletter/lists/%d/subscribers/import", list.ID), map[string]any{
		"emails": []string{"ok@example.com", "fail@example.com"},
	}, 1, 1, "admin")

	recIssue := env.doAdmin(http.MethodPost, fmt.Sprintf("/api/newsletter/lists/%d/issues", list.ID), map[string]any{
		"subject":      "Release v1",
		"bodyMarkdown": "# Hello\n\n<script>alert(1)</script> [bad](javascript:alert(1)) [good](https://acme.test)",
	}, 1, 1, "admin")
	if recIssue.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating issue, got %d body=%s", recIssue.Code, recIssue.Body.String())
	}
	var issue IssueDTO
	_ = json.Unmarshal(recIssue.Body.Bytes(), &issue)
	if strings.Contains(issue.BodyHTML, "<script>") || strings.Contains(issue.BodyHTML, "javascript:") {
		t.Fatalf("unsafe HTML or URL scheme was not sanitized: %s", issue.BodyHTML)
	}
	if !strings.Contains(issue.BodyHTML, "<h1>Hello</h1>") || !strings.Contains(issue.BodyHTML, `href="https://acme.test"`) {
		t.Fatalf("expected safe rendered Markdown, got: %s", issue.BodyHTML)
	}

	recTest := env.doAdmin(http.MethodPost, fmt.Sprintf("/api/newsletter/issues/%d/test", issue.ID), map[string]any{
		"email": "preview@acme.test",
	}, 1, 1, "admin")
	if recTest.Code != http.StatusOK {
		t.Fatalf("expected 200 on test send, got %d body=%s", recTest.Code, recTest.Body.String())
	}

	env.mailer.failFor["fail@example.com"] = errors.New("smtp 550 mailbox unavailable")
	recSend := env.doAdmin(http.MethodPost, fmt.Sprintf("/api/newsletter/issues/%d/send", issue.ID), nil, 1, 1, "admin")
	if recSend.Code != http.StatusOK {
		t.Fatalf("expected 200 on issue send, got %d body=%s", recSend.Code, recSend.Body.String())
	}
	var sentIssue IssueDTO
	_ = json.Unmarshal(recSend.Body.Bytes(), &sentIssue)
	if sentIssue.Status != IssueStatusSent || sentIssue.TotalCount != 2 || sentIssue.SentCount != 1 || sentIssue.FailedCount != 1 {
		t.Fatalf("unexpected send summary: %+v", sentIssue)
	}
	lastMail, ok := env.mailer.last()
	if !ok {
		t.Fatal("expected sent mail recorded")
	}
	if !strings.HasPrefix(lastMail.Headers["List-Unsubscribe"], "<https://octarq.test/api/public/newsletter/unsubscribe?token=") || !strings.HasSuffix(lastMail.Headers["List-Unsubscribe"], ">") {
		t.Fatalf("unexpected List-Unsubscribe header: %q", lastMail.Headers["List-Unsubscribe"])
	}
	if lastMail.Headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" {
		t.Fatalf("unexpected List-Unsubscribe-Post header: %q", lastMail.Headers["List-Unsubscribe-Post"])
	}

	recSendAgain := env.doAdmin(http.MethodPost, fmt.Sprintf("/api/newsletter/issues/%d/send", issue.ID), nil, 1, 1, "admin")
	if recSendAgain.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate send, got %d", recSendAgain.Code)
	}

	recEditSent := env.doAdmin(http.MethodPut, fmt.Sprintf("/api/newsletter/issues/%d", issue.ID), map[string]any{
		"subject":      "Cannot Edit",
		"bodyMarkdown": "Nope",
	}, 1, 1, "admin")
	if recEditSent.Code != http.StatusConflict {
		t.Fatalf("expected 409 editing sent issue, got %d", recEditSent.Code)
	}

	recDelSent := env.doAdmin(http.MethodDelete, fmt.Sprintf("/api/newsletter/issues/%d", issue.ID), nil, 1, 1, "admin")
	if recDelSent.Code != http.StatusConflict {
		t.Fatalf("expected 409 deleting sent issue, got %d", recDelSent.Code)
	}

	recDeliv := env.doAdmin(http.MethodGet, fmt.Sprintf("/api/newsletter/issues/%d/deliveries", issue.ID), nil, 1, 1, "admin")
	if recDeliv.Code != http.StatusOK {
		t.Fatalf("expected 200 listing deliveries, got %d", recDeliv.Code)
	}
	var delivResp struct {
		Deliveries []DeliveryDTO `json:"deliveries"`
		Total      int64         `json:"total"`
	}
	_ = json.Unmarshal(recDeliv.Body.Bytes(), &delivResp)
	if delivResp.Total != 2 || len(delivResp.Deliveries) != 2 {
		t.Fatalf("expected 2 deliveries, got %+v", delivResp)
	}

	recCrossDeliv := env.doAdmin(http.MethodGet, fmt.Sprintf("/api/newsletter/issues/%d/deliveries", issue.ID), nil, 2, 2, "admin")
	if recCrossDeliv.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-org deliveries, got %d", recCrossDeliv.Code)
	}

	exported := env.plugin.exportData(1)
	if len(exported["lists"].([]NewsletterListDTO)) != 1 {
		t.Fatalf("expected 1 exported list, got %+v", exported["lists"])
	}
	if err := env.plugin.purge(1); err != nil {
		t.Fatalf("purge org 1 failed: %v", err)
	}
	var remaining int64
	env.db.Model(&NewsletterList{}).Where("owner_id = 1").Count(&remaining)
	if remaining != 0 {
		t.Fatalf("expected 0 lists after purge, got %d", remaining)
	}
}

func TestIssueSendFullFailureOmitsSentAt(t *testing.T) {
	env := newTestEnv(t, true)
	recList := env.doAdmin(http.MethodPost, "/api/newsletter/lists", map[string]any{
		"listKey": "fail-test",
		"name":    "Fail Test",
	}, 1, 1, "admin")
	var list NewsletterListDTO
	_ = json.Unmarshal(recList.Body.Bytes(), &list)

	env.doAdmin(http.MethodPost, fmt.Sprintf("/api/newsletter/lists/%d/subscribers/import", list.ID), map[string]any{
		"emails": []string{"only@example.com"},
	}, 1, 1, "admin")

	recIssue := env.doAdmin(http.MethodPost, fmt.Sprintf("/api/newsletter/lists/%d/issues", list.ID), map[string]any{
		"subject":      "All Fail",
		"bodyMarkdown": "Body",
	}, 1, 1, "admin")
	var issue IssueDTO
	_ = json.Unmarshal(recIssue.Body.Bytes(), &issue)

	env.mailer.failAll = errors.New("smtp connection refused")
	recSend := env.doAdmin(http.MethodPost, fmt.Sprintf("/api/newsletter/issues/%d/send", issue.ID), nil, 1, 1, "admin")
	if recSend.Code != http.StatusOK {
		t.Fatalf("expected 200 on send response, got %d body=%s", recSend.Code, recSend.Body.String())
	}
	var postDTO IssueDTO
	_ = json.Unmarshal(recSend.Body.Bytes(), &postDTO)
	if postDTO.Status != IssueStatusFailed || postDTO.SentAt != "" {
		t.Fatalf("expected failed status with empty sentAt on POST response, got %+v", postDTO)
	}

	recGet := env.doAdmin(http.MethodGet, fmt.Sprintf("/api/newsletter/lists/%d/issues", list.ID), nil, 1, 1, "admin")
	if recGet.Code != http.StatusOK {
		t.Fatalf("expected 200 listing issues, got %d body=%s", recGet.Code, recGet.Body.String())
	}
	var listResp struct {
		Issues []IssueDTO `json:"issues"`
		Total  int64      `json:"total"`
	}
	_ = json.Unmarshal(recGet.Body.Bytes(), &listResp)
	if len(listResp.Issues) != 1 || listResp.Issues[0].Status != IssueStatusFailed || listResp.Issues[0].SentAt != "" {
		t.Fatalf("expected failed status with empty sentAt on GET list response, got %+v", listResp)
	}
}
