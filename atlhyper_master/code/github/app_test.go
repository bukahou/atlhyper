package github

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// 安装令牌：以 App JWT 换一次、缓存到到期前 5 分钟；安装范围里的仓库带上安装令牌；交给 codehost 的客户端也带它
func TestClient_InstallationTokenAndRepos(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "app.key")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0o600); err != nil {
		t.Fatal(err)
	}
	var tokens atomic.Int32
	var badAuth atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/app/installations/7/access_tokens":
			if r.Method != http.MethodPost || len(r.Header.Get("Authorization")) < 100 { // App JWT
				badAuth.Add(1)
			}
			tokens.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "inst-token-1", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
		case "/installation/repositories", "/repos/example-org/example-repo":
			if r.Header.Get("Authorization") != "Bearer inst-token-1" {
				badAuth.Add(1)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"total_count": 1, "repositories": []map[string]any{{"full_name": "example-org/example-repo", "default_branch": "main", "private": true}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c, err := newClient(Config{AppID: 1, PrivateKeyPath: keyPath}, http.DefaultTransport, srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	c.SetInstallationID(7)
	for range 2 {
		repos, err := c.ListRepos(context.Background(), 7)
		if err != nil || len(repos) != 1 || repos[0].FullName != "example-org/example-repo" || !repos[0].Private {
			t.Fatalf("仓库：%+v %v", repos, err)
		}
	}
	resp, err := c.InstallationHTTPClient().Get(srv.URL + "/repos/example-org/example-repo")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if tokens.Load() != 1 || badAuth.Load() != 0 {
		t.Errorf("换令牌 %d 次（应 1 次），认证不对 %d 次", tokens.Load(), badAuth.Load())
	}
}
