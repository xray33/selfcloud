// Package security contains pure security policy evaluators
// (OAuth2 redirect URI / client validation, CSRF origin / host checks, and storage path containment).
package security

import (
	"net"
	"net/url"
	"strings"
)

const (
	// DefaultOwnCloudClientID and DefaultOwnCloudClientSecret match ownCloud Desktop Client defaults.
	DefaultOwnCloudClientID     = "xdXOt13JKxym1B1QcEncf2XDkLAexMBFwiT9j6EfhhHFJhs2KM9jbjTmf8JBXE69"
	DefaultOwnCloudClientSecret = "UBntmLjC2yYCeHwsyj73Uwo9TAaecAetRwMw0xYcvNL9yRdLSUi0hUAHfvCHFeFh"

	// AndroidOwnCloudClientID and AndroidOwnCloudClientSecret match ownCloud Android Client defaults.
	AndroidOwnCloudClientID     = "e4rAsNUSIUs0lF4nbv9FmCeUkTlV9GdgTLDH1b5uie7syb90SzEVrbN7HIpmWJeD"
	AndroidOwnCloudClientSecret = "dInFYGV33xKzhbRmpqQltYNdfLdJIfJ9L5ISoKhNoT9qZftpdWSP71VrpGR9pmoD"

	// IOSOwnCloudClientID and IOSOwnCloudClientSecret match ownCloud iOS Client defaults.
	IOSOwnCloudClientID     = "mxd5OQDk6es5LzOzRvidJNfXLUZS2oN3oUFeXPP8LpPrhx3UroJFduGEYIBOxkY1"
	IOSOwnCloudClientSecret = "KFeFWWEZO9TkisIQzR3fo7hfiMXlOpaqP8CFuTbSHzV1TUuGECglPxpiVKJfOXIx"

	schemeHTTP    = "http"
	schemeHTTPS   = "https"
	hostLocalhost = "localhost"
	hostLoopV4    = "127.0.0.1"
	hostLoopV6    = "::1"
)

// ValidateClientSecret validates known ownCloud client secrets when provided.
func ValidateClientSecret(clientID, clientSecret string) bool {
	switch clientID {
	case DefaultOwnCloudClientID:
		if clientSecret == "" || clientSecret == DefaultOwnCloudClientSecret {
			return true
		}
	case AndroidOwnCloudClientID:
		if clientSecret == "" || clientSecret == AndroidOwnCloudClientSecret {
			return true
		}
	case IOSOwnCloudClientID:
		if clientSecret == "" || clientSecret == IOSOwnCloudClientSecret {
			return true
		}
	default:
		return true
	}
	return false
}

// IsLoopbackIP reports whether hostname parses as a loopback IP address (127.0.0.0/8 or ::1).
func IsLoopbackIP(hostname string) bool {
	ip := net.ParseIP(hostname)
	return ip != nil && ip.IsLoopback()
}

// IsAllowedRedirect reports whether a lowercased scheme and lowercased hostname are permitted OAuth2 redirect targets.
func IsAllowedRedirect(scheme, hostname string) bool {
	// Mobile clients use custom schemes (e.g. oc://android.owncloud.com, oc://ios.owncloud.com)
	if scheme == "oc" || scheme == "owncloud" {
		return true
	}

	// Native desktop apps per RFC 8252 use loopback with dynamic port
	if hostname == hostLocalhost || hostname == hostLoopV4 || hostname == hostLoopV6 {
		return scheme == schemeHTTP || scheme == schemeHTTPS
	}

	if IsLoopbackIP(hostname) {
		return scheme == schemeHTTP || scheme == schemeHTTPS
	}

	return false
}

// ValidateRedirectURI validates OAuth2 redirect_uri values per RFC 8252 and ownCloud mobile schemes.
func ValidateRedirectURI(rawURL string) bool {
	if rawURL == "" {
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}

	return IsAllowedRedirect(strings.ToLower(u.Scheme), strings.ToLower(u.Hostname()))
}
