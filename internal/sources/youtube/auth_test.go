package youtube

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestNewPKCEChallengeMatchesVerifier(t *testing.T) {
	p, err := NewPKCE()
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(p.Verifier))
	want := base64.RawURLEncoding.EncodeToString(sum[:])
	if p.Challenge != want {
		t.Fatalf("challenge = %q, want %q", p.Challenge, want)
	}
	if p.Verifier == "" || p.State == "" {
		t.Fatal("empty verifier or state")
	}
	q, err := NewPKCE()
	if err != nil {
		t.Fatal(err)
	}
	if q.Verifier == p.Verifier || q.State == p.State {
		t.Fatal("PKCE values should be random")
	}
}

func TestBuildAuthURLParams(t *testing.T) {
	old := AuthEndpoint
	AuthEndpoint = "https://accounts.example.test/o/oauth2/v2/auth"
	defer func() { AuthEndpoint = old }()
	p := PKCE{Verifier: "v", Challenge: "chal", State: "st"}
	raw := BuildAuthURL("cid", "http://127.0.0.1:9999/callback", p)
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	checks := map[string]string{
		"client_id":             "cid",
		"redirect_uri":          "http://127.0.0.1:9999/callback",
		"response_type":         "code",
		"scope":                 ReadOnlyScope,
		"access_type":           "offline",
		"prompt":                "consent",
		"code_challenge":        "chal",
		"code_challenge_method": "S256",
		"state":                 "st",
	}
	for k, want := range checks {
		if got := q.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if q.Get("scope") != "https://www.googleapis.com/auth/youtube.readonly" {
		t.Fatalf("scope = %q", q.Get("scope"))
	}
}

func withTokenEndpoint(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	old := TokenEndpoint
	TokenEndpoint = srv.URL
	t.Cleanup(func() {
		TokenEndpoint = old
		srv.Close()
	})
}

func TestExchangeCodePostsFormAndParsesToken(t *testing.T) {
	withTokenEndpoint(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{
			"grant_type":    "authorization_code",
			"code":          "the-code",
			"client_id":     "cid",
			"client_secret": "csecret",
			"redirect_uri":  "http://127.0.0.1:1234/callback",
			"code_verifier": "verifier",
		}
		for k, v := range want {
			if got := r.PostForm.Get(k); got != v {
				t.Errorf("%s = %q, want %q", k, got, v)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "at-1", "refresh_token": "rt-1", "expires_in": 3600, "token_type": "Bearer",
		})
	})
	before := time.Now()
	tok, err := ExchangeCode(context.Background(), http.DefaultClient, "cid", "csecret", "http://127.0.0.1:1234/callback", "the-code", "verifier")
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "at-1" || tok.RefreshToken != "rt-1" {
		t.Fatalf("token = %+v", tok)
	}
	if tok.ExpiresAt.Before(before.Add(50*time.Minute)) || tok.ExpiresAt.After(before.Add(70*time.Minute)) {
		t.Fatalf("expires at = %v", tok.ExpiresAt)
	}
}

func TestRefreshTokenInvalidGrantIsAuthExpired(t *testing.T) {
	withTokenEndpoint(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.PostForm.Get("grant_type") != "refresh_token" || r.PostForm.Get("refresh_token") != "rt-old" {
			t.Errorf("form = %v", r.PostForm)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`))
	})
	_, err := RefreshToken(context.Background(), http.DefaultClient, "cid", "csecret", "rt-old")
	if !errors.Is(err, ErrAuthExpired) {
		t.Fatalf("err = %v, want ErrAuthExpired", err)
	}
}

func TestRefreshTokenOtherErrorIsNotAuthExpired(t *testing.T) {
	withTokenEndpoint(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"server_error","error_description":"try later"}`))
	})
	_, err := RefreshToken(context.Background(), http.DefaultClient, "cid", "csecret", "rt-old")
	if err == nil || errors.Is(err, ErrAuthExpired) {
		t.Fatalf("err = %v, want non-auth error", err)
	}
}

func TestRefreshTokenNetworkErrorIsNotAuthExpired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	old := TokenEndpoint
	TokenEndpoint = url
	t.Cleanup(func() { TokenEndpoint = old })
	_, err := RefreshToken(context.Background(), http.DefaultClient, "cid", "csecret", "rt-old")
	if err == nil || errors.Is(err, ErrAuthExpired) {
		t.Fatalf("err = %v, want network error", err)
	}
}

func TestExchangeCodeFailureMapping(t *testing.T) {
	withTokenEndpoint(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Bad Request"}`))
	})
	_, err := ExchangeCode(context.Background(), http.DefaultClient, "cid", "csecret", "http://127.0.0.1:1234/callback", "bad-code", "verifier")
	if !errors.Is(err, ErrAuthExpired) {
		t.Fatalf("err = %v, want ErrAuthExpired", err)
	}
	withTokenEndpoint(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_request","error_description":"Missing code"}`))
	})
	_, err = ExchangeCode(context.Background(), http.DefaultClient, "cid", "csecret", "http://127.0.0.1:1234/callback", "", "verifier")
	if err == nil || errors.Is(err, ErrAuthExpired) {
		t.Fatalf("err = %v, want generic oauth error", err)
	}
}
