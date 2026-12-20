package security

import (
	"net/http"
	"testing"
)

func TestValidateRedirectURI(t *testing.T) {
	tests := []struct {
		rawURL string
		want   bool
	}{
		{"", false},
		{"oc://android.owncloud.com", true},
		{"owncloud://ios.owncloud.com", true},
		{"OC://android.owncloud.com", true},
		{"http://localhost:54321/callback", true},
		{"https://LOCALHOST:8443/cb", true},
		{"http://127.0.0.1:54321", true},
		{"http://[::1]:54321", true},
		{"http://127.0.0.2:8080", true},
		{"http://evil.com/cb", false},
		{"https://localhost.evil.com/cb", false},
		{"javascript:alert(1)", false},
		{"data:text/html,<script>alert(1)</script>", false},
		{"http://", false},
	}

	for _, tt := range tests {
		if got := ValidateRedirectURI(tt.rawURL); got != tt.want {
			t.Errorf("ValidateRedirectURI(%q) = %v, want %v", tt.rawURL, got, tt.want)
		}
	}
}

func TestValidateClientSecret(t *testing.T) {
	if !ValidateClientSecret(DefaultOwnCloudClientID, DefaultOwnCloudClientSecret) {
		t.Error("expected default desktop client secret to pass")
	}
	if !ValidateClientSecret(DefaultOwnCloudClientID, "") {
		t.Error("expected empty secret (PKCE public client) to pass")
	}
	if ValidateClientSecret(DefaultOwnCloudClientID, "wrong-secret") {
		t.Error("expected wrong desktop client secret to fail")
	}
	if ValidateClientSecret(AndroidOwnCloudClientID, "wrong-secret") {
		t.Error("expected wrong android client secret to fail")
	}
	if ValidateClientSecret(IOSOwnCloudClientID, "wrong-secret") {
		t.Error("expected wrong ios client secret to fail")
	}
}

func TestValidateCSRFInput(t *testing.T) {
	tests := []struct {
		name string
		in   CSRFInput
		want bool
	}{
		{
			name: "GET is always allowed",
			in:   CSRFInput{Method: http.MethodGet, SessionCookie: "tok", SecFetchSite: "cross-site"},
			want: true,
		},
		{
			name: "POST with cross-site Sec-Fetch-Site is rejected",
			in:   CSRFInput{Method: http.MethodPost, SessionCookie: "tok", SecFetchSite: "cross-site", Origin: "https://cloud.example.com", TargetHost: "cloud.example.com"},
			want: false,
		},
		{
			name: "POST with null origin is rejected",
			in:   CSRFInput{Method: http.MethodPost, SessionCookie: "tok", Origin: "null", TargetHost: "cloud.example.com"},
			want: false,
		},
		{
			name: "POST with mismatched origin is rejected",
			in:   CSRFInput{Method: http.MethodPost, SessionCookie: "tok", Origin: "https://evil.com", TargetHost: "cloud.example.com"},
			want: false,
		},
		{
			name: "POST with matching origin is allowed",
			in:   CSRFInput{Method: http.MethodPost, SessionCookie: "tok", Origin: "https://cloud.example.com", TargetHost: "cloud.example.com"},
			want: true,
		},
		{
			name: "POST with Bearer auth bypasses CSRF",
			in:   CSRFInput{Method: http.MethodPost, AuthHeader: "Bearer abc", SessionCookie: "tok", SecFetchSite: "cross-site"},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidateCSRFInput(tt.in); got != tt.want {
				t.Errorf("ValidateCSRFInput(%+v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestStoragePathContainment(t *testing.T) {
	if !IsPathContained("/data/alice", "/data/alice", "/") {
		t.Error("expected rootDir itself to be contained")
	}
	if !IsPathContained("/data/alice", "/data/alice/docs/a.txt", "/") {
		t.Error("expected nested path to be contained")
	}
	if IsPathContained("/data/alice", "/data/alice_evil/a.txt", "/") {
		t.Error("expected sibling prefix directory NOT to be contained")
	}
	if ValidateUsername(".") || ValidateUsername("..") || ValidateUsername("") || ValidateUsername("a/b") {
		t.Error("expected invalid usernames to be rejected")
	}
	if !ValidateUsername("alice") {
		t.Error("expected valid username to be accepted")
	}
}
