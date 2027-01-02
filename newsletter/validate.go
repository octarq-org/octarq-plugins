package newsletter

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

var listKeyRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func validateListKey(key string) bool {
	return listKeyRegex.MatchString(key)
}

func normalizeEmail(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || len(s) > 320 || strings.ContainsAny(s, " \t\r\n<>") {
		return "", false
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s {
		return "", false
	}
	at := strings.LastIndexByte(s, '@')
	if at <= 0 || at >= len(s)-1 {
		return "", false
	}
	domain := s[at+1:]
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return "", false
	}
	return s, true
}

func normalizeOrigin(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, "\r\n\t *") {
		return "", false
	}
	s = strings.TrimSuffix(s, "/")
	u, err := url.Parse(s)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	if u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	if strings.Contains(u.Host, "*") {
		return "", false
	}
	return scheme + "://" + strings.ToLower(u.Host), true
}

func validateAllowedOrigins(origins []string) ([]string, bool) {
	if len(origins) == 0 {
		return []string{}, true
	}
	seen := make(map[string]struct{}, len(origins))
	out := make([]string, 0, len(origins))
	for _, raw := range origins {
		norm, ok := normalizeOrigin(raw)
		if !ok {
			return nil, false
		}
		if _, dup := seen[norm]; !dup {
			seen[norm] = struct{}{}
			out = append(out, norm)
		}
	}
	return out, true
}

func originMatchesAllowed(rawOrigin string, allowed []string) (string, bool) {
	norm, ok := normalizeOrigin(rawOrigin)
	if !ok {
		return "", false
	}
	for _, entry := range allowed {
		entryNorm, entryOK := normalizeOrigin(entry)
		if entryOK && entryNorm == norm {
			return strings.TrimSuffix(strings.TrimSpace(rawOrigin), "/"), true
		}
	}
	return "", false
}

func generateRandomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func truncateString(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || s == "" {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max])
}
