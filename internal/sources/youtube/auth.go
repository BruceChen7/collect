package youtube

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultAuthEndpoint  = "https://accounts.google.com/o/oauth2/v2/auth"
	DefaultTokenEndpoint = "https://oauth2.googleapis.com/token"
	ReadOnlyScope        = "https://www.googleapis.com/auth/youtube.readonly"
)

var (
	AuthEndpoint  = DefaultAuthEndpoint
	TokenEndpoint = DefaultTokenEndpoint
)

var ErrAuthExpired = errors.New("youtube: authorization expired or revoked")

type PKCE struct {
	Verifier  string
	Challenge string
	State     string
}

func NewPKCE() (PKCE, error) {
	verifier, err := randomToken(32)
	if err != nil {
		return PKCE{}, err
	}
	sum := sha256.Sum256([]byte(verifier))
	state, err := randomToken(16)
	if err != nil {
		return PKCE{}, err
	}
	return PKCE{
		Verifier:  verifier,
		Challenge: base64.RawURLEncoding.EncodeToString(sum[:]),
		State:     state,
	}, nil
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("youtube: random: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func BuildAuthURL(clientID, redirectURI string, p PKCE) string {
	q := url.Values{}
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", ReadOnlyScope)
	q.Set("access_type", "offline")
	q.Set("prompt", "consent")
	q.Set("code_challenge", p.Challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("state", p.State)
	return AuthEndpoint + "?" + q.Encode()
}

type Token struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

type tokenResponse struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresIn        int    `json:"expires_in"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func ExchangeCode(ctx context.Context, httpClient *http.Client, clientID, clientSecret, redirectURI, code, verifier string) (Token, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("redirect_uri", redirectURI)
	form.Set("code_verifier", verifier)
	return requestToken(ctx, httpClient, form)
}

func RefreshToken(ctx context.Context, httpClient *http.Client, clientID, clientSecret, refreshToken string) (Token, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	return requestToken(ctx, httpClient, form)
}

func requestToken(ctx context.Context, httpClient *http.Client, form url.Values) (Token, error) {
	client := httpClient
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return Token{}, fmt.Errorf("youtube oauth: %w", err)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if err != nil {
		return Token{}, fmt.Errorf("youtube oauth: %w", err)
	}
	var tr tokenResponse
	_ = json.Unmarshal(body, &tr)
	if resp.StatusCode != http.StatusOK || tr.Error != "" {
		detail := strings.TrimSpace(tr.ErrorDescription)
		if detail == "" {
			detail = strings.TrimSpace(tr.Error)
		}
		if detail == "" {
			detail = strings.TrimSpace(string(body))
		}
		if tr.Error == "invalid_grant" {
			return Token{}, fmt.Errorf("%w: %s", ErrAuthExpired, detail)
		}
		return Token{}, fmt.Errorf("youtube oauth %s: %s", resp.Status, detail)
	}
	if tr.AccessToken == "" {
		return Token{}, fmt.Errorf("youtube oauth: empty access token")
	}
	tok := Token{AccessToken: tr.AccessToken, RefreshToken: tr.RefreshToken}
	if tr.ExpiresIn > 0 {
		tok.ExpiresAt = time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second)
	}
	return tok, nil
}
