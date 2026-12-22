package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// SupplierOAuthStart is an authorization-code-with-PKCE session. Sessions are
// stored in memory with a short TTL, bound to the initiating supplier, and
// consumed on the first successful completion (OWASP OAuth2 Cheat Sheet 2, 6-9).
type SupplierOAuthStart struct {
	State       string `json:"state"`
	RedirectURI string `json:"redirect_uri"`
	AuthURL     string `json:"auth_url"`
	ExpiresAt   int64  `json:"expires_at"`
}

type SupplierOAuthCompleteResult struct {
	AccountID int    `json:"account_id"`
	Vendor    string `json:"vendor"`
	Tier      string `json:"tier"`
}

type supplierOAuthFinishFields struct {
	codeVerifier string
	proxyURL     string
	name         string
	group        string
	models       string
}

type SupplierOAuthFinish struct {
	OwnerID      int
	CodeVerifier string
	ProxyURL     string
	Name         string
	Group        string
	Models       string
}

func TakeSupplierOAuthSession(ownerID int, state string) (*SupplierOAuthFinish, error) {
	supplierOAuthSessions.mu.Lock()
	session, ok := supplierOAuthSessions.sessions[state]
	delete(supplierOAuthSessions.sessions, state)
	supplierOAuthSessions.mu.Unlock()
	if !ok || session.ownerID != ownerID || time.Now().After(session.expiresAt) {
		return nil, errSupplierOAuthInvalid
	}
	return &SupplierOAuthFinish{
		OwnerID:      session.ownerID,
		CodeVerifier: session.codeVerifier,
		ProxyURL:     session.proxyURL,
		Name:         session.name,
		Group:        session.group,
		Models:       session.models,
	}, nil
}

const (
	supplierOAuthClientID   = "9d1c250a-e61b-44d9-88ed-5944d1962f5e"
	supplierOAuthAuthURL    = "https://platform.claude.com/oauth/authorize"
	supplierOAuthTokenURL   = "https://platform.claude.com/oauth/token"
	supplierOAuthProfileURL = "https://api.anthropic.com/api/oauth/profile"
	supplierOAuthRedirect   = "http://localhost/callback"
	supplierOAuthTTL        = 5 * time.Minute
)

type supplierOAuthSession struct {
	ownerID      int
	codeVerifier string
	proxyURL     string
	name         string
	group        string
	models       string
	expiresAt    time.Time
}

var supplierOAuthSessions = struct {
	mu       sync.Mutex
	sessions map[string]supplierOAuthSession
}{sessions: make(map[string]supplierOAuthSession)}

var errSupplierOAuthInvalid = errors.New("invalid or expired supplier OAuth session")

func StartSupplierOAuth(ownerID int, proxyURL, name, group string, models []string) (*SupplierOAuthStart, error) {
	state, err := common.GenerateRandomCharsKey(32)
	if err != nil {
		return nil, err
	}
	verifier, err := common.GenerateRandomCharsKey(64)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	now := time.Now()
	supplierOAuthSessions.mu.Lock()
	for key, session := range supplierOAuthSessions.sessions {
		if session.expiresAt.Before(now) {
			delete(supplierOAuthSessions.sessions, key)
		}
	}
	supplierOAuthSessions.sessions[state] = supplierOAuthSession{
		ownerID:      ownerID,
		codeVerifier: verifier,
		proxyURL:     strings.TrimSpace(proxyURL),
		name:         strings.TrimSpace(name),
		group:        strings.TrimSpace(group),
		models:       strings.Join(models, ","),
		expiresAt:    now.Add(supplierOAuthTTL),
	}
	supplierOAuthSessions.mu.Unlock()

	query := url.Values{}
	query.Set("client_id", supplierOAuthClientID)
	query.Set("response_type", "code")
	query.Set("redirect_uri", supplierOAuthRedirect)
	query.Set("scope", "user:profile user:inference")
	query.Set("state", state)
	query.Set("code_challenge", challenge)
	query.Set("code_challenge_method", "S256")
	return &SupplierOAuthStart{
		State:       state,
		RedirectURI: supplierOAuthRedirect,
		AuthURL:     supplierOAuthAuthURL + "?" + query.Encode(),
		ExpiresAt:   now.Add(supplierOAuthTTL).Unix(),
	}, nil
}

type supplierOAuthTokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

func CompleteSupplierOAuth(ownerID int, state, callback string) (*SupplierOAuthCompleteResult, error) {
	return completeSupplierOAuth(ownerID, state, callback, "", "", "", "", nil)
}

func CompleteSupplierOAuthPKCE(ownerID int, state, callback, codeVerifier, proxyURL, name, group string, models []string) (*SupplierOAuthCompleteResult, error) {
	return completeSupplierOAuth(ownerID, state, callback, codeVerifier, proxyURL, name, group, models)
}

func completeSupplierOAuth(ownerID int, state, callback, codeVerifier, proxyURL, name, group string, models []string) (*SupplierOAuthCompleteResult, error) {
	session := supplierOAuthFinishFields{
		codeVerifier: codeVerifier,
		proxyURL:     strings.TrimSpace(proxyURL),
		name:         strings.TrimSpace(name),
		group:        strings.TrimSpace(group),
		models:       strings.Join(models, ","),
	}
	if session.codeVerifier == "" {
		stored, err := TakeSupplierOAuthSession(ownerID, state)
		if err != nil {
			return nil, err
		}
		session.codeVerifier = stored.CodeVerifier
		session.proxyURL = stored.ProxyURL
		if session.name == "" {
			session.name = stored.Name
		}
		if session.group == "" {
			session.group = stored.Group
		}
		if session.models == "" {
			session.models = stored.Models
		}
	} else if _, err := TakeSupplierOAuthSession(ownerID, state); err != nil {
		return nil, err
	}
	code, callbackState, err := parseSupplierOAuthCallback(callback, state)
	if err != nil {
		return nil, err
	}
	client, err := GetHttpClientWithProxySettings(session.proxyURL, dto.ChannelSettings{})
	if err != nil {
		return nil, fmt.Errorf("configure supplier proxy: %w", err)
	}
	form := url.Values{}
	form.Set("code", code)
	form.Set("grant_type", "authorization_code")
	form.Set("client_id", supplierOAuthClientID)
	form.Set("redirect_uri", supplierOAuthRedirect)
	form.Set("code_verifier", session.codeVerifier)
	form.Set("state", callbackState)
	request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, supplierOAuthTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("exchange supplier OAuth code: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("supplier OAuth token exchange failed: status %d", response.StatusCode)
	}
	var tokens supplierOAuthTokenResponse
	if err := common.Unmarshal(body, &tokens); err != nil {
		return nil, err
	}
	if tokens.AccessToken == "" {
		return nil, errors.New("supplier OAuth token exchange returned no access token")
	}
	tier, email := supplierOAuthProfile(client, tokens.AccessToken)
	accountName := session.name
	if accountName == "" {
		accountName = email
	}
	if accountName == "" {
		accountName = "claude-oauth"
	}
	accountGroup := session.group
	if accountGroup == "" {
		accountGroup = "default"
	}
	identity := "claude-oauth:" + strings.ToLower(email)
	if email == "" {
		identity = "claude-oauth-token:" + model.HashSupplierToken(tokens.AccessToken)
	}
	proxyCipher, err := model.EncryptSupplierSecret(session.proxyURL)
	if err != nil {
		return nil, err
	}
	credential, err := model.EncryptSupplierSecret(tokens.RefreshToken)
	if err != nil {
		return nil, err
	}
	account := model.SupplierAccount{
		OwnerUserId:      ownerID,
		CredentialType:   model.SupplierCredentialTypeOAuth,
		Vendor:           "anthropic",
		Name:             accountName,
		IdentityKey:      identity,
		SubscriptionTier: tier,
		Status:           model.SupplierAccountStatusPending,
		ReviewStatus:     model.SupplierReviewStatusPending,
		Models:           session.models,
		Group:            accountGroup,
		ProxyURL:         proxyCipher,
		CredentialCipher: credential,
		CreatedAt:        common.GetTimestamp(),
		UpdatedAt:        common.GetTimestamp(),
	}
	if err := model.CreateSupplierAccount(&account); err != nil {
		return nil, err
	}
	return &SupplierOAuthCompleteResult{AccountID: account.Id, Vendor: account.Vendor, Tier: tier}, nil
}

func parseSupplierOAuthCallback(callback, expectedState string) (string, string, error) {
	callback = strings.TrimSpace(callback)
	if callback == "" {
		return "", "", errors.New("callback URL is required")
	}
	parsed, err := url.Parse(callback)
	if err != nil {
		return "", "", err
	}
	values := parsed.Query()
	if parsed.Fragment != "" && values.Get("code") == "" {
		fragmentValues, err := url.ParseQuery(parsed.Fragment)
		if err == nil {
			values = fragmentValues
		}
	}
	if values.Get("error") != "" {
		return "", "", fmt.Errorf("supplier OAuth authorization failed: %s", values.Get("error"))
	}
	state := values.Get("state")
	if state == "" || state != expectedState {
		return "", "", errSupplierOAuthInvalid
	}
	code := values.Get("code")
	if code == "" {
		return "", "", errors.New("authorization code is required")
	}
	return code, state, nil
}

func supplierOAuthProfile(client *http.Client, accessToken string) (string, string) {
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, supplierOAuthProfileURL, nil)
	if err != nil {
		return "", ""
	}
	request.Header.Set("Authorization", "Bearer "+accessToken)
	request.Header.Set("anthropic-beta", "oauth-2025-04-20")
	response, err := client.Do(request)
	if err != nil {
		return "", ""
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", ""
	}
	var profile struct {
		Account struct {
			Email string `json:"email"`
		} `json:"account"`
		Organization struct {
			Type string `json:"organization_type"`
			Tier string `json:"rate_limit_tier"`
		} `json:"organization"`
	}
	if err := common.DecodeJson(io.LimitReader(response.Body, 1<<20), &profile); err != nil {
		return "", ""
	}
	return mapSupplierTier(profile.Organization.Type, profile.Organization.Tier), profile.Account.Email
}

func mapSupplierTier(orgType, rateTier string) string {
	switch strings.ToLower(orgType) {
	case "claude_pro":
		return "pro"
	case "claude_max":
		if strings.Contains(strings.ToLower(rateTier), "20x") {
			return "max20x"
		}
		return "max"
	case "claude_team":
		return "team"
	case "claude_enterprise":
		return "enterprise"
	default:
		return "unknown"
	}
}
