package llmgateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/octarq-org/octarq-plugins/contracts"
)

type capturedUpstreamReq struct {
	Method           string
	Path             string
	Query            string
	Authorization    string
	XAPIKey          string
	XGoogAPIKey      string
	AnthropicVersion string
	CustomHeader     string
	Body             string
}

func newCaptureServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, cap capturedUpstreamReq)) (*httptest.Server, *[]capturedUpstreamReq, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var reqs []capturedUpstreamReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		c := capturedUpstreamReq{
			Method:           r.Method,
			Path:             r.URL.Path,
			Query:            r.URL.RawQuery,
			Authorization:    r.Header.Get("Authorization"),
			XAPIKey:          r.Header.Get("x-api-key"),
			XGoogAPIKey:      r.Header.Get("x-goog-api-key"),
			AnthropicVersion: r.Header.Get("anthropic-version"),
			CustomHeader:     r.Header.Get("X-Custom-Upstream"),
			Body:             string(raw),
		}
		mu.Lock()
		reqs = append(reqs, c)
		mu.Unlock()
		handler(w, r, c)
	}))
	t.Cleanup(srv.Close)
	return srv, &reqs, &mu
}

func TestNativeStreamingPassthroughFourProtocols(t *testing.T) {
	t.Run("chat completions passthrough", func(t *testing.T) {
		sse := "data: {\"id\":\"chatcmpl-1\",\"model\":\"gpt-4o\",\"choices\":[{\"delta\":{\"reasoning_content\":\"think\",\"content\":\"ok\"}}]}\n\ndata: {\"id\":\"chatcmpl-1\",\"model\":\"gpt-4o\",\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":20,\"prompt_tokens_details\":{\"cached_tokens\":30},\"completion_tokens_details\":{\"reasoning_tokens\":7}}}\n\ndata: [DONE]\n\n"
		srv, reqs, mu := newCaptureServer(t, func(w http.ResponseWriter, _ *http.Request, _ capturedUpstreamReq) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, sse)
		})
		f := newHTTPFixture(t, 1, 1, "member")
		createProvider(t, f, ProviderInput{
			Name: "OpenAI", Slug: "openai", Backend: "openai", APIKey: "sk-up",
			ChatURL: srv.URL, HeadersJSON: `{"X-Custom-Upstream":"yes"}`,
		})

		reqBody := `{"model":"gpt-4o","stream":true,"reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`
		status, _, body := postStream(t, f, "/v1/chat/completions", reqBody)
		if status != http.StatusOK {
			t.Fatalf("status = %d body = %s", status, body)
		}
		if body != sse {
			t.Fatalf("body mutated: got %q", body)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(*reqs) != 1 {
			t.Fatalf("upstream calls = %d", len(*reqs))
		}
		got := (*reqs)[0]
		if got.Path != "/chat/completions" || got.Authorization != "Bearer sk-up" || got.CustomHeader != "yes" {
			t.Fatalf("unexpected upstream req: %+v", got)
		}
		if !strings.Contains(got.Body, `"reasoning_effort":"high"`) {
			t.Fatalf("unknown field lost: %s", got.Body)
		}
	})

	t.Run("responses native passthrough", func(t *testing.T) {
		sse := "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp-1\",\"model\":\"o3\",\"usage\":{\"input_tokens\":50,\"output_tokens\":15,\"input_tokens_details\":{\"cached_tokens\":10},\"output_tokens_details\":{\"reasoning_tokens\":9}}}}\n\n"
		srv, reqs, mu := newCaptureServer(t, func(w http.ResponseWriter, _ *http.Request, _ capturedUpstreamReq) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, sse)
		})
		f := newHTTPFixture(t, 1, 1, "member")
		createProvider(t, f, ProviderInput{
			Name: "OpenAI", Slug: "openai", Backend: "openai", APIKey: "sk-resp",
			ResponsesURL: srv.URL,
		})

		reqBody := `{"model":"o3","stream":true,"reasoning":{"effort":"medium"},"input":"hi"}`
		status, _, body := postStream(t, f, "/v1/responses", reqBody)
		if status != http.StatusOK {
			t.Fatalf("status = %d body = %s", status, body)
		}
		if body != sse {
			t.Fatalf("body mutated: got %q", body)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(*reqs) != 1 || (*reqs)[0].Path != "/responses" || (*reqs)[0].Authorization != "Bearer sk-resp" {
			t.Fatalf("unexpected upstream req: %+v", *reqs)
		}
		if !strings.Contains((*reqs)[0].Body, `"reasoning":{"effort":"medium"}`) {
			t.Fatalf("reasoning field lost: %s", (*reqs)[0].Body)
		}
	})

	t.Run("anthropic messages native passthrough", func(t *testing.T) {
		sse := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"model\":\"claude-sonnet-4-6\",\"usage\":{\"input_tokens\":40,\"cache_read_input_tokens\":12,\"cache_creation_input_tokens\":8}}}\n\nevent: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"hmm\"}}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":25}}\n\n"
		srv, reqs, mu := newCaptureServer(t, func(w http.ResponseWriter, _ *http.Request, _ capturedUpstreamReq) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, sse)
		})
		f := newHTTPFixture(t, 1, 1, "member")
		createProvider(t, f, ProviderInput{
			Name: "Anthropic", Slug: "anthropic", Backend: "anthropic", APIKey: "sk-ant-up",
			AnthropicURL: srv.URL,
		})

		reqBody := `{"model":"claude-sonnet-4-6","stream":true,"thinking":{"type":"enabled","budget_tokens":2048},"messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}]}`
		status, _, body := postStream(t, f, "/v1/messages", reqBody)
		if status != http.StatusOK {
			t.Fatalf("status = %d body = %s", status, body)
		}
		if body != sse {
			t.Fatalf("body mutated: got %q", body)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(*reqs) != 1 || (*reqs)[0].Path != "/v1/messages" || (*reqs)[0].XAPIKey != "sk-ant-up" || (*reqs)[0].AnthropicVersion != anthropicVersion {
			t.Fatalf("unexpected upstream req: %+v", *reqs)
		}
		if !strings.Contains((*reqs)[0].Body, `"thinking":{"type":"enabled","budget_tokens":2048}`) || !strings.Contains((*reqs)[0].Body, `"cache_control":{"type":"ephemeral"}`) {
			t.Fatalf("anthropic native fields lost: %s", (*reqs)[0].Body)
		}
	})

	t.Run("gemini streamGenerateContent native passthrough", func(t *testing.T) {
		sse := "data: {\"candidates\":[{\"content\":{\"parts\":[{\"thought\":true,\"text\":\"plan\"},{\"text\":\"answer\"}]}}],\"modelVersion\":\"gemini-2.5-pro\",\"usageMetadata\":{\"promptTokenCount\":80,\"candidatesTokenCount\":18,\"cachedContentTokenCount\":20,\"thoughtsTokenCount\":6}}\n\n"
		srv, reqs, mu := newCaptureServer(t, func(w http.ResponseWriter, _ *http.Request, _ capturedUpstreamReq) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, sse)
		})
		f := newHTTPFixture(t, 1, 1, "member")
		createProvider(t, f, ProviderInput{
			Name: "Gemini", Slug: "gemini", Backend: "gemini", APIKey: "AIza-up",
			GeminiURL: srv.URL,
		})

		reqBody := `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"generationConfig":{"thinkingConfig":{"thinkingBudget":1024}}}`
		status, _, body := postStream(t, f, "/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse", reqBody)
		if status != http.StatusOK {
			t.Fatalf("status = %d body = %s", status, body)
		}
		if body != sse {
			t.Fatalf("body mutated: got %q", body)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(*reqs) != 1 {
			t.Fatalf("upstream calls = %d", len(*reqs))
		}
		got := (*reqs)[0]
		if got.Path != "/models/gemini-2.5-pro:streamGenerateContent" || got.XGoogAPIKey != "AIza-up" || got.Query != "alt=sse" {
			t.Fatalf("unexpected upstream req: %+v", got)
		}
		if !strings.Contains(got.Body, `"thinkingConfig":{"thinkingBudget":1024}`) {
			t.Fatalf("thinkingConfig lost: %s", got.Body)
		}
	})
}

func TestTranslationFallbackAndFailClosed(t *testing.T) {
	t.Run("anthropic translates to chat when only ChatURL configured", func(t *testing.T) {
		srv, reqs, mu := newCaptureServer(t, func(w http.ResponseWriter, _ *http.Request, _ capturedUpstreamReq) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"id":"chatcmpl-fb","model":"gpt-4o","choices":[{"message":{"role":"assistant","content":"translated"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
		})
		f := newHTTPFixture(t, 1, 1, "member")
		createProvider(t, f, ProviderInput{
			Name: "OpenAIOnly", Slug: "oa", Backend: "openai", APIKey: "sk-oa",
			ChatURL: srv.URL,
		})

		status, body := f.do(t, http.MethodPost, "/v1/messages", `{"model":"gpt-4o","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`)
		if status != http.StatusOK {
			t.Fatalf("status = %d body = %v", status, body)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(*reqs) != 1 || (*reqs)[0].Path != "/chat/completions" {
			t.Fatalf("expected chat fallback, got %+v", *reqs)
		}
	})

	t.Run("anthropic fails closed when neither AnthropicURL nor ChatURL is configured", func(t *testing.T) {
		f := newHTTPFixture(t, 1, 1, "member")
		createProvider(t, f, ProviderInput{
			Name: "GeminiOnly", Slug: "gem", Backend: "custom", APIKey: "k",
			GeminiURL: "http://127.0.0.1:1",
		})
		status, _ := f.do(t, http.MethodPost, "/v1/messages", `{"model":"m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`)
		if status != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", status)
		}
	})

	t.Run("responses fails closed when neither ResponsesURL nor ChatURL is configured", func(t *testing.T) {
		f := newHTTPFixture(t, 1, 1, "member")
		createProvider(t, f, ProviderInput{
			Name: "AnthropicOnly", Slug: "ant", Backend: "anthropic", APIKey: "k",
			AnthropicURL: "http://127.0.0.1:1",
		})
		status, _ := f.do(t, http.MethodPost, "/v1/responses", `{"model":"m","input":"hi"}`)
		if status != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", status)
		}
	})
}

func TestTenantScopedSlugRoutingAndIsolation(t *testing.T) {
	dsSrv, dsReqs, dsMu := newCaptureServer(t, func(w http.ResponseWriter, _ *http.Request, _ capturedUpstreamReq) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"ds-1","model":"deepseek-chat","choices":[{"message":{"content":"from-ds"}}]}`)
	})
	oaSrv, oaReqs, oaMu := newCaptureServer(t, func(w http.ResponseWriter, _ *http.Request, _ capturedUpstreamReq) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"oa-1","model":"gpt-4o","choices":[{"message":{"content":"from-oa"}}]}`)
	})
	gemSrv, gemReqs, gemMu := newCaptureServer(t, func(w http.ResponseWriter, _ *http.Request, _ capturedUpstreamReq) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"from-gem"}]}}]}`)
	})

	f := newHTTPFixture(t, 1, 1, "member")
	oaID := createProvider(t, f, ProviderInput{
		Name: "OpenAI", Slug: "openai", Backend: "openai", APIKey: "k-oa",
		ChatURL: oaSrv.URL,
	})
	createProvider(t, f, ProviderInput{
		Name: "DeepSeek", Slug: "deepseek", Backend: "deepseek", APIKey: "k-ds",
		ChatURL: dsSrv.URL,
	})
	createProvider(t, f, ProviderInput{
		Name: "Gemini", Slug: "gemini", Backend: "gemini", APIKey: "k-gem",
		GeminiURL: gemSrv.URL,
	})

	if _, err := f.plugin.store.CreateProvider(context.Background(), 2, ProviderInput{
		Name: "Org2Secret", Slug: "org2only", Backend: "openai", APIKey: "k-org2",
		ChatURL: dsSrv.URL,
	}, f.plugin.vaultService()); err != nil {
		t.Fatalf("create org2 provider: %v", err)
	}

	status, _ := f.do(t, http.MethodPost, "/v1/chat/completions", `{"model":"deepseek/deepseek-chat","messages":[{"role":"user","content":"hi"}]}`)
	if status != http.StatusOK {
		t.Fatalf("slug route status = %d", status)
	}
	dsMu.Lock()
	if len(*dsReqs) != 1 {
		dsMu.Unlock()
		t.Fatalf("deepseek calls = %d, want 1", len(*dsReqs))
	}
	var dsPayload map[string]any
	_ = json.Unmarshal([]byte((*dsReqs)[0].Body), &dsPayload)
	dsMu.Unlock()
	if dsPayload["model"] != "deepseek-chat" {
		t.Fatalf("slug prefix was not stripped: %v", dsPayload["model"])
	}

	status, _ = f.do(t, http.MethodPost, fmt.Sprintf("/v1/chat/completions?provider=%d", oaID), `{"model":"deepseek/deepseek-chat","messages":[{"role":"user","content":"hi"}]}`)
	if status != http.StatusOK {
		t.Fatalf("explicit provider override status = %d", status)
	}
	oaMu.Lock()
	if len(*oaReqs) != 1 {
		oaMu.Unlock()
		t.Fatalf("openai calls = %d, want 1", len(*oaReqs))
	}
	oaMu.Unlock()

	status, _ = f.do(t, http.MethodPost, "/v1/chat/completions", `{"model":"org2only/gpt-4o","messages":[{"role":"user","content":"hi"}]}`)
	if status != http.StatusOK {
		t.Fatalf("cross-tenant fallback status = %d", status)
	}
	oaMu.Lock()
	if len(*oaReqs) != 2 {
		oaMu.Unlock()
		t.Fatalf("cross-tenant slug leaked into org 2 instead of falling back to org 1 active provider")
	}
	oaMu.Unlock()

	status, _ = f.do(t, http.MethodPost, "/v1beta/models/gemini/gemini-2.5-flash:generateContent", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`)
	if status != http.StatusOK {
		t.Fatalf("gemini slug route status = %d", status)
	}
	gemMu.Lock()
	defer gemMu.Unlock()
	if len(*gemReqs) != 1 || (*gemReqs)[0].Path != "/models/gemini-2.5-flash:generateContent" {
		t.Fatalf("gemini slug was not stripped: %+v", *gemReqs)
	}
}

func TestVirtualKeyPreAuthRefusalAndCredentialStripping(t *testing.T) {
	var upstreamHits atomic.Int32
	srv, reqs, mu := newCaptureServer(t, func(w http.ResponseWriter, _ *http.Request, _ capturedUpstreamReq) {
		upstreamHits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"ok\"}]}}],\"usageMetadata\":{\"promptTokenCount\":30,\"candidatesTokenCount\":12,\"cachedContentTokenCount\":5,\"thoughtsTokenCount\":2}}\n\n")
	})

	f := newHTTPFixture(t, 0, 0, "")
	createProvider(t, f, ProviderInput{
		Name: "Gemini", Slug: "gemini", Backend: "gemini", APIKey: "AIza-real-upstream",
		GeminiURL: srv.URL,
	})

	ledger := &mockGatewaySpendLedger{
		accounts: map[string]*contracts.SpendAccountAuth{
			"sk-octarq-ok": {
				OrgID: 1, AccountID: "acct-1", Status: "active", BudgetLimit: 100, BudgetUsed: 1,
			},
		},
	}
	f.provided[contracts.ServiceSpendLedger] = ledger

	ledger.authorizeErr = contracts.ErrSpendBudgetExhausted
	req, _ := http.NewRequest(http.MethodPost, f.server.URL+"/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse&key=sk-octarq-ok", strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusPaymentRequired {
		t.Fatalf("refused status = %d, want 402", resp.StatusCode)
	}
	if upstreamHits.Load() != 0 {
		t.Fatalf("upstream was called %d times on AuthorizeTurn refusal", upstreamHits.Load())
	}

	ledger.authorizeErr = nil
	req2, _ := http.NewRequest(http.MethodPost, f.server.URL+"/v1beta/models/gemini-2.5-pro:streamGenerateContent?alt=sse&key=sk-octarq-ok", strings.NewReader(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("x-goog-api-key", "sk-octarq-ok")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("do2: %v", err)
	}
	_, _ = io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("ok status = %d", resp2.StatusCode)
	}

	mu.Lock()
	if len(*reqs) != 1 {
		mu.Unlock()
		t.Fatalf("reqs = %d", len(*reqs))
	}
	got := (*reqs)[0]
	mu.Unlock()
	if got.XGoogAPIKey != "AIza-real-upstream" {
		t.Fatalf("upstream x-goog-api-key = %q, want real upstream key", got.XGoogAPIKey)
	}
	if strings.Contains(got.Query, "key=") {
		t.Fatalf("virtual key leaked into upstream query: %q", got.Query)
	}

	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	if len(ledger.recorded) != 1 {
		t.Fatalf("recorded spends = %d, want 1", len(ledger.recorded))
	}
	sp := ledger.recorded[0]
	if sp.AccountID != "acct-1" || sp.InputTokens != 25 || sp.OutputTokens != 12 || sp.CacheReadTokens != 5 || sp.ReasoningTokens != 2 {
		t.Fatalf("unexpected gemini spend: %+v", sp)
	}
}

func TestConcurrentStreamingNoDroppedSpends(t *testing.T) {
	const workers = 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "data: {\"id\":\"c-1\",\"model\":\"gpt-4o\",\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\ndata: {\"id\":\"c-1\",\"model\":\"gpt-4o\",\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)

	f := newHTTPFixture(t, 0, 0, "")
	createProvider(t, f, ProviderInput{
		Name: "OpenAI", Slug: "openai", Backend: "openai", APIKey: "sk-up",
		ChatURL: srv.URL,
	})
	ledger := &mockGatewaySpendLedger{
		accounts: map[string]*contracts.SpendAccountAuth{
			"sk-octarq-load": {
				OrgID: 1, AccountID: "load-acct", Status: "active", BudgetLimit: 10000, BudgetUsed: 0,
			},
		},
	}
	f.provided[contracts.ServiceSpendLedger] = ledger

	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, err := http.NewRequest(http.MethodPost, f.server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"ping"}]}`))
			if err != nil {
				errCh <- err
				return
			}
			req.Header.Set("Authorization", "Bearer sk-octarq-load")
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				errCh <- err
				return
			}
			_, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errCh <- fmt.Errorf("status = %d", resp.StatusCode)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent request failed: %v", err)
	}

	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	if len(ledger.recorded) != workers {
		t.Fatalf("recorded spends = %d, want %d", len(ledger.recorded), workers)
	}
}

func TestNativeLargeNonStreamingJSONRecordsSpendExactBody(t *testing.T) {
	payload := `{"id":"big-1","model":"gpt-4o","output_text":"` + strings.Repeat("x", 5<<20) + `","usage":{"prompt_tokens":30,"completion_tokens":10}}`
	srv, _, _ := newCaptureServer(t, func(w http.ResponseWriter, _ *http.Request, _ capturedUpstreamReq) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, payload)
	})
	f := newHTTPFixture(t, 0, 0, "")
	createProvider(t, f, ProviderInput{
		Name: "OpenAI", Slug: "openai", Backend: "openai", APIKey: "sk-up",
		ChatURL: srv.URL,
	})
	ledger := &mockGatewaySpendLedger{
		accounts: map[string]*contracts.SpendAccountAuth{
			"sk-octarq-big": {
				OrgID: 1, AccountID: "big-acct", Status: "active", BudgetLimit: 10000,
			},
		},
	}
	f.provided[contracts.ServiceSpendLedger] = ledger

	req, _ := http.NewRequest(http.MethodPost, f.server.URL+"/v1/chat/completions", strings.NewReader(`{"model":"gpt-4o","stream":false,"messages":[]}`))
	req.Header.Set("Authorization", "Bearer sk-octarq-big")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if string(raw) != payload {
		t.Fatalf("body mutated: got %d bytes, want %d", len(raw), len(payload))
	}
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	if len(ledger.recorded) != 1 {
		t.Fatalf("recorded spends = %d, want 1", len(ledger.recorded))
	}
	sp := ledger.recorded[0]
	if sp.AccountID != "big-acct" || sp.InputTokens != 30 || sp.OutputTokens != 10 {
		t.Fatalf("unexpected spend: %+v", sp)
	}
}

type barrierReader struct {
	started   chan<- struct{}
	release   <-chan struct{}
	remaining int
	signaled  bool
}

func (r *barrierReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		if !r.signaled {
			r.signaled = true
			r.started <- struct{}{}
			<-r.release
		}
		return 0, io.EOF
	}
	line := []byte("data: {\"choices\":[]}\n")
	n := len(p)
	if n > r.remaining {
		n = r.remaining
	}
	for i := 0; i < n; i++ {
		p[i] = line[i%len(line)]
	}
	r.remaining -= n
	return n, nil
}

type byteCounterWriter struct {
	n      int64
	header http.Header
}

func (w *byteCounterWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *byteCounterWriter) Write(p []byte) (int, error) {
	w.n += int64(len(p))
	return len(p), nil
}

func (w *byteCounterWriter) WriteHeader(int) {}

func TestConcurrentStreamingHeapBounded(t *testing.T) {
	const workers = 200
	const perStream = 1536 * 1024
	started := make(chan struct{}, workers)
	release := make(chan struct{})

	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	outs := make([]*byteCounterWriter, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		outs[i] = &byteCounterWriter{}
		wg.Add(1)
		go func(w *byteCounterWriter) {
			defer wg.Done()
			streamAndSniff(w, &barrierReader{started: started, release: release, remaining: perStream})
		}(outs[i])
	}
	for i := 0; i < workers; i++ {
		<-started
	}

	runtime.GC()
	var during runtime.MemStats
	runtime.ReadMemStats(&during)
	close(release)
	wg.Wait()

	if during.HeapAlloc > before.HeapAlloc {
		delta := during.HeapAlloc - before.HeapAlloc
		if delta > 64<<20 {
			t.Fatalf("live heap grew by %d bytes across %d concurrent streams, want <= %d", delta, workers, 64<<20)
		}
	}
	var total int64
	for _, out := range outs {
		if out.n != perStream {
			t.Fatalf("stream bytes = %d, want %d", out.n, perStream)
		}
		total += out.n
	}
	if total != workers*perStream {
		t.Fatalf("total bytes = %d, want %d", total, workers*perStream)
	}
}

func TestSSEUsageSnifferEdges(t *testing.T) {
	t.Run("oversized line is skipped without breaking next usage line", func(t *testing.T) {
		var s sseUsageSniffer
		huge := "data: {\"delta\":\"" + strings.Repeat("a", maxSniffLineBytes+1024) + "\"}\n"
		usageLine := "data: {\"id\":\"u1\",\"model\":\"deepseek-chat\",\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":20,\"prompt_cache_hit_tokens\":60}}\n\n"
		s.Feed([]byte(huge[:1000]))
		s.Feed([]byte(huge[1000:]))
		s.Feed([]byte(usageLine[:20]))
		s.Feed([]byte(usageLine[20:]))
		s.Finish()
		if !s.usage.HasUsage || s.usage.Input != 40 || s.usage.Output != 20 || s.usage.CacheRead != 60 || s.usage.Served != "deepseek-chat" || s.usage.TurnID != "u1" {
			t.Fatalf("unexpected usage: %+v", s.usage)
		}
	})

	t.Run("anthropic message_start and message_delta accumulate", func(t *testing.T) {
		var s sseUsageSniffer
		s.Feed([]byte("data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_9\",\"model\":\"claude-sonnet-4-6\",\"usage\":{\"input_tokens\":50,\"cache_read_input_tokens\":10,\"cache_creation_input_tokens\":5}}}\n\n"))
		s.Feed([]byte("data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":33}}\n\n"))
		s.Finish()
		if !s.usage.HasUsage || s.usage.TurnID != "msg_9" || s.usage.Served != "claude-sonnet-4-6" || s.usage.Input != 50 || s.usage.Output != 33 || s.usage.CacheRead != 10 || s.usage.CacheWrite != 5 {
			t.Fatalf("unexpected anthropic usage: %+v", s.usage)
		}
	})
}
