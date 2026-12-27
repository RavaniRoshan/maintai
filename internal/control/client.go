package control

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/RavaniRoshan/maintai/internal/core"
	"github.com/google/uuid"
)

// SocketClient invokes the §25 local API over the owner-only Unix domain socket.
type SocketClient struct {
	socketPath string
	httpClient *http.Client
}

// NewSocketClient returns an HTTP-over-Unix-socket client targeting socketPath.
func NewSocketClient(socketPath string) *SocketClient {
	return &SocketClient{
		socketPath: socketPath,
		httpClient: &http.Client{
			Timeout: 120 * time.Second,
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					var d net.Dialer
					return d.DialContext(ctx, "unix", socketPath)
				},
			},
		},
	}
}

func resolveBindSocketPath(homeDir string) string {
	logical := filepath.Join(homeDir, "maintainer.sock")
	if len(logical) <= 96 {
		return logical
	}
	sum := sha256.Sum256([]byte(homeDir))
	return filepath.Join(os.TempDir(), fmt.Sprintf("maintai-%d-%s.sock", os.Geteuid(), hex.EncodeToString(sum[:6])))
}

// IsDaemonResponsive checks whether an active daemon answers /v1/health at homeDir/maintainer.sock.
func IsDaemonResponsive(ctx context.Context, homeDir string) (string, bool) {
	sock := filepath.Join(homeDir, "maintainer.sock")
	info, err := os.Lstat(sock)
	if err != nil {
		return "", false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, linkErr := os.Readlink(sock)
		if linkErr != nil || target == "" {
			return "", false
		}
		sock = target
	}
	c := NewSocketClient(sock)
	c.httpClient.Timeout = 2 * time.Second
	st, err := c.DoJSON(ctx, http.MethodGet, "/v1/health", "", nil, nil)
	return sock, err == nil && st == http.StatusOK
}

// DoJSON sends an API request over the Unix socket and decodes JSON into out (or converts HTTP error to *core.Error).
func (c *SocketClient) DoJSON(ctx context.Context, method, path, idemKey string, body any, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://unix"+path, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Request-Id", "req_"+uuid.NewString()[:8])
	if method == http.MethodPost {
		if idemKey == "" {
			idemKey = "idem_" + uuid.NewString()[:12]
		}
		req.Header.Set("Idempotency-Key", idemKey)
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(resp.Body)

	if resp.StatusCode >= 400 {
		var errPayload struct {
			Code     string `json:"code"`
			Message  string `json:"message"`
			ExitCode int    `json:"exitCode"`
		}
		if json.Unmarshal(respBytes, &errPayload) == nil && errPayload.Code != "" {
			return resp.StatusCode, &core.Error{
				Code:     errPayload.Code,
				Message:  errPayload.Message,
				ExitCode: nonZeroExit(errPayload.ExitCode),
			}
		}
		return resp.StatusCode, core.Blocked("daemon_http_error", fmt.Sprintf("HTTP %d: %s", resp.StatusCode, string(respBytes)))
	}

	if out != nil && len(bytes.TrimSpace(respBytes)) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

func nonZeroExit(code int) int {
	if code == 0 {
		return core.ExitBlocked
	}
	return code
}
