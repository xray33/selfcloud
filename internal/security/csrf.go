package security

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// CSRFInput holds the HTTP request attributes evaluated by ValidateCSRFInput.
type CSRFInput struct {
	Method               string
	AuthHeader           string
	SessionCookie        string
	SecFetchSite         string
	Origin               string
	Referer              string
	TargetHost           string
	TrustedForwardedHost string
}

// ValidateCSRFInput evaluates CSRF Origin/Referer policy on extracted HTTP request fields.
func ValidateCSRFInput(in CSRFInput) bool {
	switch in.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return true
	}

	// Requests authenticated via Bearer token are not subject to browser CSRF.
	if strings.HasPrefix(in.AuthHeader, "Bearer ") {
		return true
	}

	// If no session cookie is present, CSRF is not applicable here (will fail auth later).
	if in.SessionCookie == "" {
		return true
	}

	// Reject cross-site requests signaled by modern browsers.
	if strings.EqualFold(in.SecFetchSite, "cross-site") {
		return false
	}

	if in.Origin == "null" {
		return false
	}

	if in.Origin != "" {
		u, err := url.Parse(in.Origin)
		if err != nil || u.Host == "" {
			return false
		}
		return IsHostAllowed(u.Host, in.TargetHost, in.TrustedForwardedHost)
	}

	if in.Referer != "" {
		u, err := url.Parse(in.Referer)
		if err != nil || u.Host == "" {
			return false
		}
		return IsHostAllowed(u.Host, in.TargetHost, in.TrustedForwardedHost)
	}

	// Neither Origin nor Referer provided (e.g. non-browser HTTP clients like curl or Go tests).
	return true
}

// ExtractHostname strips an optional port from a host[:port] value.
func ExtractHostname(hostport string) string {
	h, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return hostport
	}
	return h
}

// IsHostAllowed reports whether sourceHost matches targetHost, trusted forwardedHost, or both are loopback.
func IsHostAllowed(sourceHost, targetHost, forwardedHost string) bool {
	if strings.EqualFold(sourceHost, targetHost) {
		return true
	}
	if forwardedHost != "" && strings.EqualFold(sourceHost, forwardedHost) {
		return true
	}

	// Allow cross-port communication on loopback for local development (e.g. Vite on 5173, backend on 8080).
	srcH := ExtractHostname(sourceHost)
	tgtH := ExtractHostname(targetHost)
	if IsLoopback(srcH) && IsLoopback(tgtH) {
		return true
	}

	return false
}

// IsLoopback reports whether a hostname or IP literal refers to a loopback address.
func IsLoopback(h string) bool {
	h = strings.Trim(h, "[]")
	if strings.EqualFold(h, hostLocalhost) || strings.EqualFold(h, hostLoopV4) || h == hostLoopV6 {
		return true
	}
	return IsLoopbackIP(h)
}
