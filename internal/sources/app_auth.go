package sources

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
)

// GitHubAppFileConfig configures short-lived GitHub App installation token minting (§22).
type GitHubAppFileConfig struct {
	AppID          string
	InstallationID int64
	PrivateKeyPath string
	BaseURL        string
	RepoSlug       string
}

// AppTokenProvider signs GitHub App RS256 JWTs and caches repo-scoped installation tokens.
type AppTokenProvider struct {
	appID          string
	repoSlug       string
	baseURL        string
	key            *rsa.PrivateKey
	clock          core.Clock
	httpClient     *http.Client
	mu             sync.Mutex
	installationID int64
	cachedToken    string
	expiresAt      time.Time
}

// NewAppTokenProviderFromFile loads an RSA private key from a regular non-symlink PEM file.
func NewAppTokenProviderFromFile(cfg GitHubAppFileConfig, clk core.Clock, client *http.Client) (*AppTokenProvider, error) {
	if strings.TrimSpace(cfg.AppID) == "" {
		return nil, core.AuthDenied("github_app_id_missing", "GitHub App ID is required")
	}
	if strings.TrimSpace(cfg.PrivateKeyPath) == "" {
		return nil, core.AuthDenied("github_app_key_missing", "GitHub App private key path is required")
	}
	info, err := os.Lstat(cfg.PrivateKeyPath)
	if err != nil {
		return nil, core.AuthDenied("github_app_key_unreadable", fmt.Sprintf("cannot stat GitHub App key %q", cfg.PrivateKeyPath))
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, core.AuthDenied("github_app_key_unsafe", "GitHub App private key must be a regular non-symlink file")
	}
	pemBytes, err := os.ReadFile(cfg.PrivateKeyPath)
	if err != nil {
		return nil, core.AuthDenied("github_app_key_unreadable", fmt.Sprintf("failed reading GitHub App key %q", cfg.PrivateKeyPath))
	}
	key, err := parseRSAPrivateKeyPEM(pemBytes)
	if err != nil {
		return nil, core.AuthDenied("github_app_key_invalid", err.Error())
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.github.com"
	}
	if clk == nil {
		clk = core.RealClock{}
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &AppTokenProvider{
		appID:          strings.TrimSpace(cfg.AppID),
		installationID: cfg.InstallationID,
		repoSlug:       strings.TrimSpace(cfg.RepoSlug),
		baseURL:        baseURL,
		key:            key,
		clock:          clk,
		httpClient:     client,
	}, nil
}

func parseRSAPrivateKeyPEM(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, fmt.Errorf("invalid PEM private key")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("unsupported RSA private key format")
	}
	rsaKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("private key is not RSA")
	}
	return rsaKey, nil
}

// MintAppJWT signs a short-lived RS256 GitHub App JWT (maximum 9 minutes).
func (p *AppTokenProvider) MintAppJWT() (string, error) {
	now := p.clock.Now().UTC()
	hdrJSON := `{"alg":"RS256","typ":"JWT"}`
	claimsJSON, err := json.Marshal(struct {
		IAT int64  `json:"iat"`
		EXP int64  `json:"exp"`
		ISS string `json:"iss"`
	}{
		IAT: now.Add(-60 * time.Second).Unix(),
		EXP: now.Add(9 * time.Minute).Unix(),
		ISS: p.appID,
	})
	if err != nil {
		return "", err
	}
	signingInput := base64.RawURLEncoding.EncodeToString([]byte(hdrJSON)) + "." +
		base64.RawURLEncoding.EncodeToString(claimsJSON)
	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// InstallationToken returns a cached short-lived GitHub App installation access token or mints a fresh one.
func (p *AppTokenProvider) InstallationToken(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.clock.Now().UTC()
	if p.cachedToken != "" && p.expiresAt.After(now.Add(2*time.Minute)) {
		return p.cachedToken, nil
	}

	jwtToken, err := p.MintAppJWT()
	if err != nil {
		return "", core.AuthDenied("github_app_jwt_failed", core.Redact(err.Error()))
	}

	instID := p.installationID
	if instID <= 0 {
		if p.repoSlug == "" {
			return "", core.AuthDenied("github_installation_missing", "GitHub App installation ID or repository slug is required")
		}
		resolved, err := p.lookupInstallationID(ctx, jwtToken, p.repoSlug)
		if err != nil {
			return "", err
		}
		instID = resolved
		p.installationID = instID
	}

	bodyMap := map[string]any{}
	if _, repoName, ok := strings.Cut(p.repoSlug, "/"); ok && repoName != "" {
		bodyMap["repositories"] = []string{repoName}
	}
	payload, _ := json.Marshal(bodyMap)
	endpoint := fmt.Sprintf("%s/app/installations/%d/access_tokens", p.baseURL, instID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+jwtToken)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", core.MissingCapability("github_app_endpoint_unavailable", core.Redact(err.Error()))
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", core.AuthDenied("github_app_denied", fmt.Sprintf("github installation token denied (HTTP %d)", resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("github installation token returned HTTP %d", resp.StatusCode)
	}
	var out struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", core.AuthDenied("github_app_token_empty", "github installation token response omitted token")
	}
	exp := now.Add(30 * time.Minute)
	if parsed, pErr := time.Parse(time.RFC3339, out.ExpiresAt); pErr == nil {
		exp = parsed.UTC()
	}
	p.cachedToken = out.Token
	p.expiresAt = exp
	return p.cachedToken, nil
}

func (p *AppTokenProvider) lookupInstallationID(ctx context.Context, jwtToken, repoSlug string) (int64, error) {
	endpoint := fmt.Sprintf("%s/repos/%s/installation", p.baseURL, repoSlug)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+jwtToken)
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return 0, core.MissingCapability("github_app_endpoint_unavailable", core.Redact(err.Error()))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound {
		return 0, core.AuthDenied("github_app_not_installed", fmt.Sprintf("GitHub App installation unavailable for %s (HTTP %d)", repoSlug, resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("github installation lookup returned HTTP %d", resp.StatusCode)
	}
	var out struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return 0, err
	}
	if out.ID <= 0 {
		return 0, core.AuthDenied("github_app_installation_invalid", "invalid GitHub App installation ID")
	}
	return out.ID, nil
}
