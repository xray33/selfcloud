package middleware

import (
	"context"
	"net/http"
	"strings"
	"sync"

	"selfcloud/internal/audit"
	"selfcloud/internal/domain"
	"selfcloud/internal/repository"
	"selfcloud/internal/security"
)

const SessionCookieName = "selfcloud_session"

func resolveSessionUser(ctx context.Context, sessionRepo repository.SessionRepository, userRepo repository.UserRepository, token string) *domain.User {
	if token == "" || sessionRepo == nil || userRepo == nil {
		return nil
	}
	session, err := sessionRepo.GetByToken(ctx, token)
	if err != nil || session == nil {
		return nil
	}
	if session.IsExpired() {
		_ = sessionRepo.DeleteByToken(ctx, token)
		return nil
	}
	user, err := userRepo.GetByID(ctx, session.UserID)
	if err != nil || user == nil {
		return nil
	}
	return user
}

func SessionAuthMiddleware(sessionRepo repository.SessionRepository, userRepo repository.UserRepository) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := ExtractSessionToken(r)
			if user := resolveSessionUser(r.Context(), sessionRepo, userRepo, token); user != nil {
				ctx := context.WithValue(r.Context(), UserKey, user.Username)
				ctx = context.WithValue(ctx, UserObjKey, user)
				audit.SetUsername(ctx, user.Username)
				r = r.WithContext(ctx)
			}

			next.ServeHTTP(w, r)
		})
	}
}

// RequireSessionAuthMiddleware enforces that a valid session or Bearer token is present, returning HTTP 401 JSON if not.
func RequireSessionAuthMiddleware(sessionRepo repository.SessionRepository, userRepo repository.UserRepository) func(http.Handler) http.Handler {
	authenticate := SessionAuthMiddleware(sessionRepo, userRepo)
	return func(next http.Handler) http.Handler {
		return authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !ValidateCSRF(r) {
				audit.RecordFailure(r.Context(), "csrf_rejected", r.URL.Path, "CSRF check failed: cross-origin or mismatched origin/referer")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"Forbidden: CSRF check failed"}`))
				return
			}

			if UserFromContext(r.Context()) == nil {
				audit.RecordFailure(r.Context(), "api_unauthorized", r.URL.Path, "API request rejected: missing or invalid session credentials")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"Unauthorized"}`))
				return
			}
			next.ServeHTTP(w, r)
		}))
	}
}

// ValidateCSRF checks Origin / Referer for cookie-authenticated mutating requests.
func ValidateCSRF(r *http.Request) bool {
	sessionCookie := ""
	if cookie, err := r.Cookie(SessionCookieName); err == nil {
		sessionCookie = cookie.Value
	}

	trustedForwardedHost := ""
	if IsProxyTrusted() {
		trustedForwardedHost = r.Header.Get("X-Forwarded-Host")
	}

	return security.ValidateCSRFInput(security.CSRFInput{
		Method:               r.Method,
		AuthHeader:           r.Header.Get("Authorization"),
		SessionCookie:        sessionCookie,
		SecFetchSite:         r.Header.Get("Sec-Fetch-Site"),
		Origin:               r.Header.Get("Origin"),
		Referer:              r.Header.Get("Referer"),
		TargetHost:           r.Host,
		TrustedForwardedHost: trustedForwardedHost,
	})
}

// ExtractSessionToken extracts the session token from either the selfcloud_session cookie or the Authorization Bearer header.
func ExtractSessionToken(r *http.Request) string {
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		return cookie.Value
	}
	authHeader := r.Header.Get("Authorization")
	if after, ok := strings.CutPrefix(authHeader, "Bearer "); ok {
		return strings.TrimSpace(after)
	}
	return ""
}

var (
	trustProxyMu sync.RWMutex
	trustProxy   = true
	cookieSecure = "auto"
)

// ConfigureSecurity configures proxy trust and cookie secure policy.
func ConfigureSecurity(trustedProxy bool, secureFlag string) {
	trustProxyMu.Lock()
	defer trustProxyMu.Unlock()
	trustProxy = trustedProxy
	if secureFlag != "" {
		cookieSecure = strings.ToLower(strings.TrimSpace(secureFlag))
	}
}

// IsProxyTrusted returns whether reverse proxy headers are trusted.
func IsProxyTrusted() bool {
	trustProxyMu.RLock()
	defer trustProxyMu.RUnlock()
	return trustProxy
}

// IsSecureRequest returns true if the request was made via TLS or forwarded by a trusted secure proxy.
func IsSecureRequest(r *http.Request) bool {
	trustProxyMu.RLock()
	defer trustProxyMu.RUnlock()

	switch cookieSecure {
	case "true":
		return true
	case "false":
		return false
	default:
		if r.TLS != nil {
			return true
		}
		if trustProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			return true
		}
		return false
	}
}
