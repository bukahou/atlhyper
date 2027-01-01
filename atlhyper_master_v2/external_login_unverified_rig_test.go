package atlhyper_master_v2

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"AtlHyper/atlhyper_master/self/config"
)

// unverifiedUpstream 挡在内核的假上游前面：那个总说邮箱验证过，这个在 unverified 为真时改口说没有，用自己的密钥重新签
type unverifiedUpstream struct {
	unverified atomic.Bool
}

// newUnverifiedRig 上游可以说邮箱没验证过
func newUnverifiedRig(t *testing.T) (*externalLoginRig, *unverifiedUpstream) {
	t.Helper()
	u := &unverifiedUpstream{}
	return newExternalLoginRig(t, func(c *config.AppConfig) { c.OIDC.Issuer = u.serve(t, c.OIDC.Issuer) }), u
}

func (u *unverifiedUpstream) serve(t *testing.T, behind string) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var front *httptest.Server
	reply := func(w http.ResponseWriter, body any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"issuer": front.URL, "authorization_endpoint": behind + "/authorize", "token_endpoint": front.URL + "/token",
			"jwks_uri": front.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		text := base64.RawURLEncoding.EncodeToString
		reply(w, map[string]any{"keys": []any{map[string]string{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "front",
			"n": text(key.N.Bytes()), "e": text(big.NewInt(int64(key.E)).Bytes())}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, behind+"/token", r.Body)
		req.Header = r.Header.Clone()
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var tokens map[string]any
		_ = json.Unmarshal(raw, &tokens)
		signed, _ := tokens["id_token"].(string)
		claims := jwt.MapClaims{}
		if _, _, err := jwt.NewParser().ParseUnverified(signed, claims); err != nil {
			http.Error(w, string(raw), http.StatusBadGateway)
			return
		}
		claims["iss"], claims["email_verified"] = front.URL, !u.unverified.Load()
		again := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		again.Header["kid"] = "front"
		tokens["id_token"], _ = again.SignedString(key)
		reply(w, tokens)
	})
	front = httptest.NewServer(mux)
	t.Cleanup(front.Close)
	return front.URL
}
