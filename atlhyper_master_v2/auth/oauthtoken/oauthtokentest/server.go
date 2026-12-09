// Package oauthtokentest 测试用的授权服务器替身：本地起一个公钥集（JWKS）地址，用测试私钥签访问令牌（RFC 9068 的形状）。
// ⛔ 只供测试；地址、主体、客户端都是占位值。
package oauthtokentest

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
)

// 占位值（⛔ 不是真实的签发方、资源与主体）
const (
	Issuer   = "https://issuer.example.com"
	Resource = "https://mcp.example.com/mcp"
	Subject  = "sub-placeholder-0001"
	ClientID = "example-client"
	Scope    = "read"
	// DefaultKeyID 启动时就列在公钥集里的那把
	DefaultKeyID = "key-1"
)

// keyCache 同一个 kid 在整个测试进程里用同一把私钥（生成 RSA 密钥慢）
var keyCache = struct {
	sync.Mutex
	keys map[string]*rsa.PrivateKey
}{keys: map[string]*rsa.PrivateKey{}}

// WeakKeyID 这个 kid 的私钥只有 1024 位（验「太短的公钥不认」）
const WeakKeyID = "key-weak"

func privateKey(t testing.TB, kid string) *rsa.PrivateKey {
	t.Helper()
	keyCache.Lock()
	defer keyCache.Unlock()
	if key, ok := keyCache.keys[kid]; ok {
		return key
	}
	bits := 2048
	if kid == WeakKeyID {
		bits = 1024
	}
	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	keyCache.keys[kid] = key
	return key
}

// AuthorizationServer 授权服务器替身
type AuthorizationServer struct {
	JWKSURL string
	// Now 签令牌时的「现在」（与被测的校验器共用同一个时钟）；默认 time.Now
	Now func() time.Time

	t         testing.TB
	mu        sync.Mutex
	published []string          // 公钥集里依次列出的 kid
	extra     []json.RawMessage // 公钥集里另加的原样条目（不认识的类型等）
	failing   bool
	fetches   int
}

// Start 起一个公钥集地址，里面列着 DefaultKeyID 那把
func Start(t testing.TB) *AuthorizationServer {
	t.Helper()
	a := &AuthorizationServer{Now: time.Now, t: t, published: []string{DefaultKeyID}}
	server := httptest.NewServer(http.HandlerFunc(a.serveJWKS))
	t.Cleanup(server.Close)
	a.JWKSURL = server.URL + "/jwks"
	return a
}

func (a *AuthorizationServer) serveJWKS(w http.ResponseWriter, _ *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.fetches++
	if a.failing {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	keys := make([]json.RawMessage, 0, len(a.published)+len(a.extra))
	for _, kid := range a.published {
		raw, err := json.Marshal(jose.JSONWebKey{Key: &privateKey(a.t, kid).PublicKey, KeyID: kid, Algorithm: "RS256", Use: "sig"})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		keys = append(keys, raw)
	}
	keys = append(keys, a.extra...)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
}

// Publish 把这个 kid 的公钥列进公钥集
func (a *AuthorizationServer) Publish(kid string) {
	privateKey(a.t, kid)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.published = append(a.published, kid)
}

// Unpublish 从公钥集里拿掉这个 kid
func (a *AuthorizationServer) Unpublish(kid string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	kept := a.published[:0]
	for _, k := range a.published {
		if k != kid {
			kept = append(kept, k)
		}
	}
	a.published = kept
}

// AddRawKey 公钥集里另加一条原样的条目
func (a *AuthorizationServer) AddRawKey(raw string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.extra = append(a.extra, json.RawMessage(raw))
}

// SetFailing 公钥集地址回 503
func (a *AuthorizationServer) SetFailing(failing bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.failing = failing
}

// Fetches 公钥集被取了几次
func (a *AuthorizationServer) Fetches() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.fetches
}

// Draft 一张待签的令牌：默认是签给 Resource、带 read、1 小时有效的访问令牌，各测试按需改
type Draft struct {
	Header map[string]any // typ、kid（alg 由 Method 决定）
	Claims map[string]any
	Method jwt.SigningMethod
	// SignWith 用哪个 kid 的私钥签（默认 DefaultKeyID）；Method 是 HMAC 时改用 HMACKey
	SignWith string
	HMACKey  []byte
}

// Token 签一张令牌
func (a *AuthorizationServer) Token(edits ...func(*Draft)) string {
	a.t.Helper()
	now := a.Now()
	d := &Draft{
		Header: map[string]any{"typ": "at+jwt", "kid": DefaultKeyID},
		Claims: map[string]any{
			"iss": Issuer, "sub": Subject, "aud": Resource,
			"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
			"scope": Scope, "client_id": ClientID, "azp": ClientID, "jti": "jti-placeholder",
		},
		Method:   jwt.SigningMethodRS256,
		SignWith: DefaultKeyID,
	}
	for _, edit := range edits {
		edit(d)
	}
	token := jwt.NewWithClaims(d.Method, jwt.MapClaims(d.Claims))
	for k, v := range d.Header {
		token.Header[k] = v
	}
	var key any
	switch d.Method {
	case jwt.SigningMethodNone:
		key = jwt.UnsafeAllowNoneSignatureType
	case jwt.SigningMethodHS256, jwt.SigningMethodHS384, jwt.SigningMethodHS512:
		key = d.HMACKey
	default:
		key = privateKey(a.t, d.SignWith)
	}
	signed, err := token.SignedString(key)
	if err != nil {
		a.t.Fatalf("签令牌: %v", err)
	}
	return signed
}

// PublicKeyJSON 某个 kid 的公钥（公钥集里的那一条；拿来当 HMAC 密钥，模拟把公开的公钥当共享密钥的伪造）
func (a *AuthorizationServer) PublicKeyJSON(kid string) []byte {
	a.t.Helper()
	raw, err := json.Marshal(jose.JSONWebKey{Key: &privateKey(a.t, kid).PublicKey, KeyID: kid})
	if err != nil {
		a.t.Fatal(err)
	}
	return raw
}
