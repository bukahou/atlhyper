package oauthtoken

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"

	"AtlHyper/common/buildinfo"
)

const (
	// keySetMaxAge 公钥集最多用多久就要重取：签发方拿掉的公钥（换钥、泄漏）最晚这么久之后不再认
	keySetMaxAge = time.Hour
	// refetchInterval 两次去取之间的最短间隔：不认识的 kid 与取失败后的重试都受它约束，挡住用乱写的 kid 刷签发方
	refetchInterval = 30 * time.Second
	// fetchTimeout 取一次公钥集的时限（不随某个请求取消：一个客户端断开不该让大家等下一个间隔）
	fetchTimeout = 10 * time.Second
	// maxKeySetBytes 公钥集响应的上限
	maxKeySetBytes = 1 << 20
	// minRSABits 认的 RSA 公钥最短长度
	minRSABits = 2048
)

var (
	// errKeysUnavailable 取不到可用的公钥集（暂时无法校验，⛔ 不当成令牌无效）
	errKeysUnavailable = errors.New("取不到签发方的公钥")
	// errUnknownKeyID 公钥集里没有这个 kid（重取过或在限频之内）
	errUnknownKeyID = errors.New("签发方的公钥集里没有这个 kid")
)

// keySet 签发方的公钥：按 kid 查，缓存不超过 keySetMaxAge，不认识的 kid 限频重取
type keySet struct {
	url    string
	client *http.Client
	now    func() time.Time

	mu        sync.Mutex
	keys      map[string]*rsa.PublicKey
	fetchedAt time.Time // 上一次取成功
	triedAt   time.Time // 上一次去取（成败都算）
}

func newKeySet(url string, client *http.Client, now func() time.Time) *keySet {
	return &keySet{url: url, client: client, now: now}
}

// key 按 kid 取公钥。公钥集取不到 → errKeysUnavailable；没有这个 kid → errUnknownKeyID。
// 取公钥集时持锁：并发的请求等同一次结果，不各自去取
func (s *keySet) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.keys == nil || now.Sub(s.fetchedAt) >= keySetMaxAge {
		if err := s.refresh(ctx, now); err != nil {
			return nil, err
		}
	}
	if key, ok := s.keys[kid]; ok {
		return key, nil
	}
	// 不认识的 kid：签发方可能刚换了密钥，重取一次（限频）
	if now.Sub(s.triedAt) < refetchInterval {
		return nil, errUnknownKeyID
	}
	if err := s.refresh(ctx, now); err != nil {
		return nil, err
	}
	if key, ok := s.keys[kid]; ok {
		return key, nil
	}
	return nil, errUnknownKeyID
}

// refresh 重取公钥集；上一次去取在间隔之内时不取（取失败后不反复打签发方）
func (s *keySet) refresh(ctx context.Context, now time.Time) error {
	if !s.triedAt.IsZero() && now.Sub(s.triedAt) < refetchInterval {
		return fmt.Errorf("%w：上一次去取在 %s 之内", errKeysUnavailable, refetchInterval)
	}
	s.triedAt = now
	keys, err := s.fetch(ctx)
	if err != nil {
		return fmt.Errorf("%w：%w", errKeysUnavailable, err)
	}
	s.keys, s.fetchedAt = keys, now
	return nil
}

// fetch 取公钥集，留下能用来验 RS256 签名的公钥（kid → 公钥）。
// 认不得的条目（别的类型、加密用、别的算法、太短、没有 kid）跳过，不让一条坏条目废掉整个公钥集（RFC 7517 §5）
func (s *keySet) fetch(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "AtlHyper/"+buildinfo.Version())
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("公钥集地址回 %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxKeySetBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxKeySetBytes {
		return nil, fmt.Errorf("公钥集超过 %d 字节", maxKeySetBytes)
	}
	var document struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		return nil, fmt.Errorf("公钥集不是 JWKS: %w", err)
	}
	keys := make(map[string]*rsa.PublicKey, len(document.Keys))
	for _, raw := range document.Keys {
		var jwk jose.JSONWebKey
		if err := jwk.UnmarshalJSON(raw); err != nil {
			continue
		}
		if key, ok := usableKey(jwk); ok {
			if _, dup := keys[jwk.KeyID]; !dup {
				keys[jwk.KeyID] = key
			}
		}
	}
	if len(keys) == 0 {
		return nil, errors.New("公钥集里没有可用来验 RS256 签名的公钥")
	}
	return keys, nil
}

// usableKey 能用来验 RS256 签名的 RSA 公钥：有 kid，用途没写或是签名，算法没写或是 RS256，不短于 minRSABits
func usableKey(jwk jose.JSONWebKey) (*rsa.PublicKey, bool) {
	key, ok := jwk.Key.(*rsa.PublicKey)
	switch {
	case !ok, jwk.KeyID == "":
		return nil, false
	case jwk.Use != "" && jwk.Use != "sig":
		return nil, false
	case jwk.Algorithm != "" && jwk.Algorithm != string(jose.RS256):
		return nil, false
	case key.N.BitLen() < minRSABits:
		return nil, false
	}
	return key, true
}
