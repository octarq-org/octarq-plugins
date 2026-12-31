package llmgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	neturl "net/url"
	"strings"
	"sync"

	"github.com/octarq-org/octarq-plugins/contracts"
)

var copyBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 32*1024)
		return &b
	},
}

type nativeProxyArgs struct {
	orgID         uint
	proto         Protocol
	provider      *Provider
	apiKey        string
	headers       map[string]string
	targetURL     string
	upstreamModel string
	stream        bool
	body          []byte
	acct          *contracts.SpendAccountAuth
	errWriter     func(w http.ResponseWriter, status int, kind, message string)
}

func (p *Plugin) resolveGatewayProvider(ctx context.Context, orgID uint, explicitID uint, requestedModel string) (*Provider, string, error) {
	if p.store == nil {
		return nil, "", ErrNotConfigured
	}
	model := strings.TrimSpace(requestedModel)
	if explicitID > 0 {
		row, err := p.store.ResolveByID(ctx, orgID, explicitID)
		if err != nil {
			return nil, "", err
		}
		return row, model, nil
	}
	if prefix, rest, ok := strings.Cut(model, "/"); ok && prefix != "" && rest != "" {
		row, err := p.store.ResolveBySlug(ctx, orgID, prefix)
		if err == nil {
			return row, rest, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, "", err
		}
	}
	row, err := p.store.ActiveProvider(ctx, orgID)
	if err != nil {
		return nil, "", err
	}
	return row, model, nil
}

func (p *Plugin) proxyNative(w http.ResponseWriter, r *http.Request, args nativeProxyArgs) {
	errFn := args.errWriter
	if errFn == nil {
		errFn = writeAgentError
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, args.targetURL, bytes.NewReader(args.body))
	if err != nil {
		errFn(w, http.StatusBadRequest, "invalid_request_error", "The request cannot be built.")
		return
	}
	req.ContentLength = int64(len(args.body))

	copyNativeRequestHeaders(req.Header, r.Header)
	applyNativeProviderAuth(req.Header, args.proto, args.apiKey, args.headers)

	resp, err := p.client().Do(req)
	if err != nil {
		errFn(w, http.StatusBadGateway, "upstream_error", "The provider did not answer.")
		return
	}
	defer resp.Body.Close()

	copyNativeResponseHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	isSSE := args.stream || strings.Contains(ct, "text/event-stream")

	var tok sniffedUsage
	if isSSE {
		tok = streamAndSniff(w, resp.Body)
	} else {
		tok = relayAndSniffJSON(w, resp.Body)
	}

	if args.acct != nil && resp.StatusCode >= 200 && resp.StatusCode <= 299 && tok.HasUsage {
		spendModel := args.upstreamModel
		if spendModel == "" {
			spendModel = tok.Served
		}
		p.recordSpend(r.Context(), args.orgID, buildTurnSpend(args.acct, spendModel, tok.TurnID, tok.toNormalized()))
	}
}

func streamAndSniff(w http.ResponseWriter, src io.Reader) sniffedUsage {
	flusher, canFlush := w.(http.Flusher)
	bufPtr := copyBufPool.Get().(*[]byte)
	defer copyBufPool.Put(bufPtr)
	buf := *bufPtr

	var sniffer sseUsageSniffer
	for {
		n, err := src.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if _, werr := w.Write(chunk); werr != nil {
				sniffer.Feed(chunk)
				sniffer.Finish()
				return sniffer.usage
			}
			if canFlush {
				flusher.Flush()
			}
			sniffer.Feed(chunk)
		}
		if err != nil {
			break
		}
	}
	sniffer.Finish()
	return sniffer.usage
}

type sniffJSONWriter struct {
	w   io.Writer
	err error
}

func (s *sniffJSONWriter) Write(p []byte) (int, error) {
	n, err := s.w.Write(p)
	if err != nil {
		s.err = err
	}
	return n, err
}

func relayAndSniffJSON(w http.ResponseWriter, src io.Reader) sniffedUsage {
	var tok sniffedUsage
	out := &sniffJSONWriter{w: w}
	dec := json.NewDecoder(io.TeeReader(src, out))
	var envelope usageEnvelope
	if err := dec.Decode(&envelope); err == nil {
		applyUsageEnvelope(&envelope, &tok)
	}
	if out.err == nil {
		_, _ = io.Copy(out, src)
	}
	return tok
}

func rewriteTopLevelJSON(raw []byte, newModel string, rewriteModel, addStreamOptions bool) ([]byte, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return raw, err
	}
	if rewriteModel {
		encoded, err := json.Marshal(newModel)
		if err != nil {
			return raw, err
		}
		top["model"] = encoded
	}
	if addStreamOptions {
		options := map[string]json.RawMessage{}
		if existing, ok := top["stream_options"]; ok {
			_ = json.Unmarshal(existing, &options)
		}
		options["include_usage"] = json.RawMessage("true")
		merged, err := json.Marshal(options)
		if err != nil {
			return raw, err
		}
		top["stream_options"] = merged
	}
	return json.Marshal(top)
}

func applyNativeProviderAuth(h http.Header, proto Protocol, apiKey string, customHeaders map[string]string) {
	h.Del("Authorization")
	h.Del("X-Api-Key")
	h.Del("X-Goog-Api-Key")

	if apiKey != "" {
		switch proto {
		case ProtocolAnthropic:
			h.Set("X-Api-Key", apiKey)
			if h.Get("Anthropic-Version") == "" {
				h.Set("Anthropic-Version", anthropicVersion)
			}
		case ProtocolGemini:
			h.Set("X-Goog-Api-Key", apiKey)
		default:
			h.Set("Authorization", "Bearer "+apiKey)
		}
	} else if proto == ProtocolAnthropic && h.Get("Anthropic-Version") == "" {
		h.Set("Anthropic-Version", anthropicVersion)
	}

	for k, v := range customHeaders {
		h.Set(k, v)
	}
}

func copyNativeRequestHeaders(dst, src http.Header) {
	for k, vals := range src {
		switch strings.ToLower(k) {
		case "host", "connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
			"te", "trailer", "trailers", "transfer-encoding", "upgrade", "content-length",
			"accept-encoding", "authorization", "x-api-key", "x-goog-api-key":
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
	if dst.Get("Content-Type") == "" {
		dst.Set("Content-Type", "application/json")
	}
}

func copyNativeResponseHeaders(dst, src http.Header) {
	for k, vals := range src {
		switch strings.ToLower(k) {
		case "connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
			"te", "trailer", "trailers", "transfer-encoding", "upgrade", "content-length",
			"content-encoding":
			continue
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func sanitizeUpstreamQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	q, err := neturl.ParseQuery(rawQuery)
	if err != nil {
		return ""
	}
	q.Del("key")
	q.Del("provider")
	return q.Encode()
}

func anthropicNativeURL(base string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(trimmed, "/v1") {
		return trimmed + "/messages"
	}
	return trimmed + "/v1/messages"
}
