package llmgateway

import (
	"bytes"
	"encoding/json"
)

type sniffedUsage struct {
	TurnID     string
	Served     string
	Input      int
	Output     int
	CacheRead  int
	CacheWrite int
	Reasoning  int
	HasUsage   bool
}

func (u sniffedUsage) toNormalized() normalizedUsage {
	return normalizedUsage{
		Input:      u.Input,
		Output:     u.Output,
		Reasoning:  u.Reasoning,
		CacheRead:  u.CacheRead,
		CacheWrite: u.CacheWrite,
	}
}

type sseUsageSniffer struct {
	buf      []byte
	skipLine bool
	usage    sniffedUsage
}

const maxSniffLineBytes = 256 * 1024

func (s *sseUsageSniffer) Feed(chunk []byte) {
	for len(chunk) > 0 {
		nl := bytes.IndexByte(chunk, '\n')
		if s.skipLine {
			if nl < 0 {
				return
			}
			s.skipLine = false
			chunk = chunk[nl+1:]
			continue
		}
		if nl < 0 {
			if len(s.buf)+len(chunk) <= maxSniffLineBytes {
				s.buf = append(s.buf, chunk...)
			} else {
				s.buf = s.buf[:0]
				s.skipLine = true
			}
			return
		}
		var line []byte
		if len(s.buf) > 0 {
			if len(s.buf)+nl <= maxSniffLineBytes {
				s.buf = append(s.buf, chunk[:nl]...)
				line = s.buf
			}
			s.buf = s.buf[:0]
		} else if nl <= maxSniffLineBytes {
			line = chunk[:nl]
		}
		if len(line) > 0 {
			s.inspectLine(line)
		}
		chunk = chunk[nl+1:]
	}
}

func (s *sseUsageSniffer) Finish() {
	if !s.skipLine && len(s.buf) > 0 {
		s.inspectLine(s.buf)
	}
	s.buf = s.buf[:0]
	s.skipLine = false
}

func (s *sseUsageSniffer) inspectLine(line []byte) {
	line = bytes.TrimSpace(line)
	if !bytes.HasPrefix(line, []byte("data:")) {
		return
	}
	payload := bytes.TrimSpace(line[5:])
	if len(payload) < 2 || payload[0] != '{' {
		return
	}
	hasUsage := bytes.Contains(payload, []byte(`"usage"`)) || bytes.Contains(payload, []byte(`"usageMetadata"`))
	hasModel := s.usage.Served == "" && (bytes.Contains(payload, []byte(`"model"`)) || bytes.Contains(payload, []byte(`"modelVersion"`)))
	hasID := s.usage.TurnID == "" && bytes.Contains(payload, []byte(`"id"`))
	if !hasUsage && !hasModel && !hasID {
		return
	}
	extractUsageFromJSON(payload, &s.usage)
}

type usageEnvelope struct {
	ID       string `json:"id"`
	Model    string `json:"model"`
	Response *struct {
		ID    string          `json:"id"`
		Model string          `json:"model"`
		Usage json.RawMessage `json:"usage"`
	} `json:"response"`
	Message *struct {
		ID    string          `json:"id"`
		Model string          `json:"model"`
		Usage json.RawMessage `json:"usage"`
	} `json:"message"`
	Usage         json.RawMessage `json:"usage"`
	UsageMetadata *struct {
		PromptTokenCount        int `json:"promptTokenCount"`
		CandidatesTokenCount    int `json:"candidatesTokenCount"`
		CachedContentTokenCount int `json:"cachedContentTokenCount"`
		ThoughtsTokenCount      int `json:"thoughtsTokenCount"`
	} `json:"usageMetadata"`
	ModelVersion string `json:"modelVersion"`
}

func extractUsageFromJSON(data []byte, dst *sniffedUsage) {
	var envelope usageEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return
	}
	applyUsageEnvelope(&envelope, dst)
}

func applyUsageEnvelope(envelope *usageEnvelope, dst *sniffedUsage) {
	if dst.TurnID == "" {
		switch {
		case envelope.ID != "":
			dst.TurnID = envelope.ID
		case envelope.Message != nil && envelope.Message.ID != "":
			dst.TurnID = envelope.Message.ID
		case envelope.Response != nil && envelope.Response.ID != "":
			dst.TurnID = envelope.Response.ID
		}
	}

	if dst.Served == "" {
		switch {
		case envelope.Model != "":
			dst.Served = envelope.Model
		case envelope.ModelVersion != "":
			dst.Served = envelope.ModelVersion
		case envelope.Message != nil && envelope.Message.Model != "":
			dst.Served = envelope.Message.Model
		case envelope.Response != nil && envelope.Response.Model != "":
			dst.Served = envelope.Response.Model
		}
	}

	if envelope.UsageMetadata != nil {
		um := envelope.UsageMetadata
		dst.HasUsage = true
		if um.PromptTokenCount > 0 {
			uncached := um.PromptTokenCount - um.CachedContentTokenCount
			if uncached < 0 {
				uncached = 0
			}
			dst.Input = uncached
		}
		if um.CandidatesTokenCount > 0 {
			dst.Output = um.CandidatesTokenCount
		}
		if um.CachedContentTokenCount > 0 {
			dst.CacheRead = um.CachedContentTokenCount
		}
		if um.ThoughtsTokenCount > 0 {
			dst.Reasoning = um.ThoughtsTokenCount
		}
	}

	if len(envelope.Usage) > 0 && string(bytes.TrimSpace(envelope.Usage)) != "null" {
		parseSniffedUsageObject(envelope.Usage, dst)
	}
	if envelope.Message != nil && len(envelope.Message.Usage) > 0 && string(bytes.TrimSpace(envelope.Message.Usage)) != "null" {
		parseSniffedUsageObject(envelope.Message.Usage, dst)
	}
	if envelope.Response != nil && len(envelope.Response.Usage) > 0 && string(bytes.TrimSpace(envelope.Response.Usage)) != "null" {
		parseSniffedUsageObject(envelope.Response.Usage, dst)
	}
}

func parseSniffedUsageObject(raw []byte, dst *sniffedUsage) {
	var u struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails *struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		CompletionTokensDetails *struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
		PromptCacheHitTokens int `json:"prompt_cache_hit_tokens"`

		InputTokens              int `json:"input_tokens"`
		OutputTokens             int `json:"output_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		InputTokensDetails       *struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"input_tokens_details"`
		OutputTokensDetails *struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"output_tokens_details"`
	}

	if err := json.Unmarshal(raw, &u); err != nil {
		return
	}

	dst.HasUsage = true

	var cached int
	switch {
	case u.PromptTokensDetails != nil && u.PromptTokensDetails.CachedTokens > 0:
		cached = u.PromptTokensDetails.CachedTokens
	case u.InputTokensDetails != nil && u.InputTokensDetails.CachedTokens > 0:
		cached = u.InputTokensDetails.CachedTokens
	case u.CacheReadInputTokens > 0:
		cached = u.CacheReadInputTokens
	case u.PromptCacheHitTokens > 0:
		cached = u.PromptCacheHitTokens
	}
	if cached > 0 {
		dst.CacheRead = cached
	}

	if u.PromptTokens > 0 {
		uncached := u.PromptTokens - cached
		if uncached < 0 {
			uncached = 0
		}
		dst.Input = uncached
	} else if u.InputTokens > 0 {
		if u.InputTokensDetails != nil && u.InputTokensDetails.CachedTokens > 0 && u.CacheReadInputTokens == 0 {
			uncached := u.InputTokens - u.InputTokensDetails.CachedTokens
			if uncached < 0 {
				uncached = 0
			}
			dst.Input = uncached
		} else {
			dst.Input = u.InputTokens
		}
	}

	if u.CompletionTokens > 0 {
		dst.Output = u.CompletionTokens
	} else if u.OutputTokens > 0 {
		dst.Output = u.OutputTokens
	}

	if u.CacheCreationInputTokens > 0 {
		dst.CacheWrite = u.CacheCreationInputTokens
	}

	if u.CompletionTokensDetails != nil && u.CompletionTokensDetails.ReasoningTokens > 0 {
		dst.Reasoning = u.CompletionTokensDetails.ReasoningTokens
	} else if u.OutputTokensDetails != nil && u.OutputTokensDetails.ReasoningTokens > 0 {
		dst.Reasoning = u.OutputTokensDetails.ReasoningTokens
	}
}
