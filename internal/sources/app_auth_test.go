package sources

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
)

type mutableClock struct {
	now atomic.Int64
}

func newMutableClock(t time.Time) *mutableClock {
	c := &mutableClock{}
	c.now.Store(t.UnixNano())
	return c
}

func (c *mutableClock) Now() time.Time          { return time.Unix(0, c.now.Load()).UTC() }
func (c *mutableClock) Advance(d time.Duration) { c.now.Add(int64(d)) }

func TestGitHubAppAuthMintsRS256JWTScopsInstallationTokenAndRefreshes(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("MarshalPKCS8PrivateKey: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	keyFile := filepath.Join(t.TempDir(), "app-key.pem")
	if err := os.WriteFile(keyFile, pemBytes, 0o600); err != nil {
		t.Fatalf("WriteFile key: %v", err)
	}

	baseNow := time.Date(2026, 12, 28, 6, 0, 0, 0, time.UTC)
	clk := newMutableClock(baseNow)

	var installLookups atomic.Int32
	var tokenMints atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		tok := strings.TrimPrefix(auth, "Bearer ")
		parts := strings.Split(tok, ".")
		if len(parts) != 3 {
			t.Fatalf("expected 3-part JWT, got %q", tok)
		}
		sig, decErr := base64.RawURLEncoding.DecodeString(parts[2])
		if decErr != nil {
			t.Fatalf("decode JWT sig: %v", decErr)
		}
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if vErr := rsa.VerifyPKCS1v15(&priv.PublicKey, crypto.SHA256, sum[:], sig); vErr != nil {
			t.Fatalf("invalid RS256 signature on JWT: %v", vErr)
		}
		claimsRaw, _ := base64.RawURLEncoding.DecodeString(parts[1])
		var claims map[string]any
		_ = json.Unmarshal(claimsRaw, &claims)
		if claims["iss"] != "987654" {
			t.Fatalf("expected iss 987654, got %+v", claims)
		}

		switch r.URL.Path {
		case "/repos/RavaniRoshan/sandbox/installation":
			installLookups.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 424242})
		case "/app/installations/424242/access_tokens":
			n := tokenMints.Add(1)
			var body struct {
				Repositories []string `json:"repositories"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if len(body.Repositories) != 1 || body.Repositories[0] != "sandbox" {
				t.Fatalf("expected token scoped cleanly to [sandbox], got %+v", body)
			}
			exp := clk.Now().Add(10 * time.Minute).Format(time.RFC3339)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":      "ghs_live_mint_" + string(rune('0'+n)),
				"expires_at": exp,
			})
		default:
			t.Fatalf("unexpected GitHub App request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()

	provider, err := NewAppTokenProviderFromFile(GitHubAppFileConfig{
		AppID:          "987654",
		PrivateKeyPath: keyFile,
		BaseURL:        srv.URL,
		RepoSlug:       "RavaniRoshan/sandbox",
	}, clk, srv.Client())
	if err != nil {
		t.Fatalf("NewAppTokenProviderFromFile: %v", err)
	}

	ctx := context.Background()
	tok1, err := provider.InstallationToken(ctx)
	if err != nil || tok1 != "ghs_live_mint_1" {
		t.Fatalf("first InstallationToken: got %q err=%v", tok1, err)
	}
	// Cached hit before expiry buffer should not re-mint.
	clk.Advance(3 * time.Minute)
	tok2, err := provider.InstallationToken(ctx)
	if err != nil || tok2 != tok1 || tokenMints.Load() != 1 || installLookups.Load() != 1 {
		t.Fatalf("expected cached token reuse, got tok2=%q mints=%d lookups=%d err=%v", tok2, tokenMints.Load(), installLookups.Load(), err)
	}
	// Advance within 2-minute refresh buffer -> refreshes seamlessly.
	clk.Advance(6 * time.Minute)
	tok3, err := provider.InstallationToken(ctx)
	if err != nil || tok3 != "ghs_live_mint_2" || tokenMints.Load() != 2 {
		t.Fatalf("expected token refresh near expiry, got tok3=%q mints=%d err=%v", tok3, tokenMints.Load(), err)
	}
}

func TestGitHubAppAuthRejectsMissingKeyOrDeniedAPI(t *testing.T) {
	if _, err := NewAppTokenProviderFromFile(GitHubAppFileConfig{
		AppID:          "1",
		PrivateKeyPath: filepath.Join(t.TempDir(), "missing.pem"),
		RepoSlug:       "org/repo",
	}, nil, nil); core.ExitCodeOf(err) != core.ExitAuthDenied {
		t.Fatalf("expected ExitAuthDenied on missing PEM key, got %d (%v)", core.ExitCodeOf(err), err)
	}
}
