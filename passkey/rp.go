package passkey

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/octarq-org/octarq/server/origin"
)

func (p *Plugin) trustProxy() bool {
	return p.host != nil && p.host.TrustProxy()
}

func (p *Plugin) rpDisplayName() string {
	if p.host != nil && p.host.Settings() != nil {
		if name := strings.TrimSpace(p.host.Settings().GetGlobalSetting("app_name")); name != "" {
			return name
		}
		if name := strings.TrimSpace(p.host.Settings().GetGlobalSetting("app.name")); name != "" {
			return name
		}
	}
	return "Octarq"
}

func parseRequestHost(r *http.Request) (rpID string, rawHost string, err error) {
	if r == nil {
		return "", "", errors.New("missing request")
	}
	if len(r.Header.Values("Host")) > 1 {
		return "", "", errors.New("multiple host headers")
	}
	rawHost = r.Host
	if rawHost == "" {
		return "", "", errors.New("empty host")
	}
	if strings.ContainsAny(rawHost, " \t\r\n,/\\?#@\"'<>%") {
		return "", "", errors.New("invalid host characters")
	}

	hostOnly := rawHost
	if strings.HasPrefix(rawHost, "[") {
		if strings.HasSuffix(rawHost, "]") {
			hostOnly = strings.TrimSuffix(strings.TrimPrefix(rawHost, "["), "]")
		} else {
			h, port, splitErr := net.SplitHostPort(rawHost)
			if splitErr != nil || !validPort(port) {
				return "", "", errors.New("invalid bracketed host")
			}
			hostOnly = h
		}
	} else if strings.Contains(rawHost, ":") {
		h, port, splitErr := net.SplitHostPort(rawHost)
		if splitErr != nil || !validPort(port) {
			return "", "", errors.New("invalid host port")
		}
		hostOnly = h
	}

	rpID = strings.ToLower(strings.TrimSpace(hostOnly))
	if rpID == "" || strings.ContainsAny(rpID, " \t\r\n,") {
		return "", "", errors.New("empty rp id")
	}
	return rpID, rawHost, nil
}

func validPort(port string) bool {
	if port == "" {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1 && n <= 65535
}

func (p *Plugin) rpConfig(r *http.Request) (*webauthn.WebAuthn, error) {
	rpID, rawHost, err := parseRequestHost(r)
	if err != nil {
		slog.Warn("passkey: rejected request host", "err", err)
		return nil, err
	}
	scheme := "http"
	if origin.Secure(r, p.trustProxy()) {
		scheme = "https"
	}
	rpOrigin := scheme + "://" + rawHost
	wa, err := webauthn.New(&webauthn.Config{
		RPID:          rpID,
		RPDisplayName: p.rpDisplayName(),
		RPOrigins:     []string{rpOrigin},
	})
	if err != nil {
		slog.Warn("passkey: invalid relying party config", "rp_id", rpID, "origin", rpOrigin, "err", err)
		return nil, err
	}
	return wa, nil
}
