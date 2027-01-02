package mail

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSMTPSender(t *testing.T) {
	sender := NewCustomSender("127.0.0.1", "9999", "user", "pass", "system@example.com")

	msg := Message{
		To:      []string{"user@example.com"},
		Subject: "Test Outbound Mail",
		Text:    "Hello World Plaintext",
	}

	err := sender.Send(msg)
	if err == nil {
		t.Error("expected error dialing mock address, got nil")
	}

	htmlMsg := Message{
		From:    "custom@example.com",
		To:      []string{"user@example.com"},
		Subject: "Test Outbound HTML",
		HTML:    "<h1>Hello World HTML</h1>",
	}
	err = sender.Send(htmlMsg)
	if err == nil {
		t.Error("expected error dialing mock address for HTML mail, got nil")
	}
}

func TestResendSender(t *testing.T) {
	s := NewResendSender("re_test_dummy_key", "from@example.com")
	if s == nil {
		t.Fatal("expected non-nil ResendSender")
	}

	msg := Message{
		To:      []string{"to@example.com"},
		Subject: "Resend Subject",
		Text:    "Resend Body Text",
	}

	_ = s.Send(msg)

	msgHTML := Message{
		From:    "custom@example.com",
		To:      []string{"to@example.com"},
		Subject: "Resend HTML",
		HTML:    "<p>Hello</p>",
	}
	_ = s.Send(msgHTML)
}

type rewriteTransport struct {
	target string
	base   http.RoundTripper
}

func (rt rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = "http"
	clone.URL.Host = rt.target
	return rt.base.RoundTrip(clone)
}

func TestResendSenderSanitizedHeaders(t *testing.T) {
	var gotPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotPayload)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"email_1"}`))
	}))
	defer srv.Close()

	s := NewResendSender("re_test_dummy_key", "from@example.com").(*ResendSender)
	s.client = &http.Client{Transport: rewriteTransport{
		target: srv.Listener.Addr().String(),
		base:   http.DefaultTransport,
	}}

	err := s.Send(Message{
		To:      []string{"to@example.com"},
		Subject: "Digest",
		Text:    "Hello",
		Headers: map[string]string{
			"List-Unsubscribe":      "<https://example.com/u>",
			"list-unsubscribe":      "<https://evil.example.com/dup>",
			"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
			"X-Injected":            "ok\r\nBcc: evil@example.com",
			"From":                  "spoofed@example.com",
			"Content-Type":          "text/evil",
			"Empty":                 "   ",
			"Bad:Key":               "nope",
		},
	})
	if err != nil {
		t.Fatalf("Resend Send failed: %v", err)
	}
	hdrs, ok := gotPayload["headers"].(map[string]any)
	if !ok {
		t.Fatalf("expected headers object in payload, got %#v", gotPayload)
	}
	if len(hdrs) != 2 || hdrs["List-Unsubscribe"] != "<https://example.com/u>" || hdrs["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" {
		t.Fatalf("unexpected headers payload: %#v", hdrs)
	}
}
