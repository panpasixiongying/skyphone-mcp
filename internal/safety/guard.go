package safety

import (
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
)

// DefaultDenyApps lists sensitive process/package substrings blocked from text injection
// unless explicitly cleared via SKYPHONE_DENY_APPS=none.
var DefaultDenyApps = []string{
	"keepass",
	"1password",
	"bitwarden",
	"lastpass",
	"dashlane",
	"bitlocker",
}

// Guard enforces read-only mode, sensitive-app input protection, and HTTP auth policy.
type Guard struct {
	ReadOnly bool
	DenyApps []string
	Token    string
}

// NewGuardFromEnv builds a Guard from CLI flags plus optional env overrides.
func NewGuardFromEnv(readOnly bool, token string) *Guard {
	if !readOnly {
		v := strings.TrimSpace(strings.ToLower(os.Getenv("SKYPHONE_READ_ONLY")))
		if v == "1" || v == "true" || v == "yes" {
			readOnly = true
		}
	}
	if token == "" {
		token = strings.TrimSpace(os.Getenv("SKYPHONE_MCP_TOKEN"))
	}
	deny := append([]string(nil), DefaultDenyApps...)
	if raw := strings.TrimSpace(os.Getenv("SKYPHONE_DENY_APPS")); raw != "" {
		if strings.EqualFold(raw, "none") {
			deny = nil
		} else {
			deny = nil
			for _, part := range strings.Split(raw, ",") {
				if p := strings.TrimSpace(strings.ToLower(part)); p != "" {
					deny = append(deny, p)
				}
			}
		}
	}
	return &Guard{
		ReadOnly: readOnly,
		DenyApps: deny,
		Token:    token,
	}
}

// CheckWrite returns an error when read-only mode blocks mutating actions.
func (g *Guard) CheckWrite(tool string) error {
	if g != nil && g.ReadOnly {
		return fmt.Errorf("tool %q is blocked: server is running in --read-only mode", tool)
	}
	return nil
}

// CheckSensitiveTarget blocks text/paste operations against sensitive password managers or custom deny entries.
func (g *Guard) CheckSensitiveTarget(processOrPkg, title string) error {
	if g == nil || len(g.DenyApps) == 0 {
		return nil
	}
	p := strings.ToLower(processOrPkg)
	t := strings.ToLower(title)
	for _, entry := range g.DenyApps {
		if entry == "" {
			continue
		}
		if (p != "" && strings.Contains(p, entry)) || (t != "" && strings.Contains(t, entry)) {
			return fmt.Errorf("blocked mutating input to sensitive window/app matching %q (%s)", entry, processOrPkg)
		}
	}
	return nil
}

// IsLoopbackAddr reports whether host:port resolves strictly to loopback.
func IsLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ValidateHTTPBind refuses non-loopback HTTP binds without a bearer token.
func (g *Guard) ValidateHTTPBind(addr string) error {
	if !IsLoopbackAddr(addr) && (g == nil || len(g.Token) < 16) {
		return fmt.Errorf("refusing to bind non-loopback HTTP address %q without --token (at least 16 chars)", addr)
	}
	return nil
}

// AuthorizeHTTP validates Bearer token (when configured) and prevents DNS rebinding on localhost.
func (g *Guard) AuthorizeHTTP(r *http.Request) error {
	if origin := r.Header.Get("Origin"); origin != "" {
		if !isAllowedOrigin(origin) {
			return fmt.Errorf("disallowed Origin header %q", origin)
		}
	}
	if g != nil && g.Token != "" {
		auth := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if !strings.HasPrefix(auth, prefix) {
			return fmt.Errorf("missing Bearer authorization token")
		}
		supplied := strings.TrimPrefix(auth, prefix)
		if subtle.ConstantTimeCompare([]byte(supplied), []byte(g.Token)) != 1 {
			return fmt.Errorf("invalid Bearer authorization token")
		}
	}
	return nil
}

func isAllowedOrigin(origin string) bool {
	lo := strings.ToLower(strings.TrimSpace(origin))
	for _, prefix := range []string{
		"http://localhost",
		"https://localhost",
		"http://127.0.0.1",
		"https://127.0.0.1",
		"http://[::1]",
		"https://[::1]",
	} {
		if lo == prefix || strings.HasPrefix(lo, prefix+":") || strings.HasPrefix(lo, prefix+"/") {
			return true
		}
	}
	return false
}
