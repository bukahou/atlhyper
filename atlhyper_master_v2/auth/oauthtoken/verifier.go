package oauthtoken

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// maxTokenBytes 令牌原文的上限（RFC 9068 的访问令牌通常一两千字节）：先限量再解析
const maxTokenBytes = 8 << 10

// accessTokenTypes 头部 typ 认的两种写法（RFC 9068 §4；媒体类型不分大小写）
var accessTokenTypes = []string{"at+jwt", "application/at+jwt"}

var (
	errWrongType = errors.New("头部 typ 不是 at+jwt")
	errNoKeyID   = errors.New("头部缺 kid")
)

// accessClaims RFC 9068 §2.2 的声明：iss、exp、aud、sub、client_id、iat 必填（iss / exp / aud 由解析器核对，其余在 Validate）
type accessClaims struct {
	jwt.RegisteredClaims
	Scope    string `json:"scope,omitempty"`
	ClientID string `json:"client_id,omitempty"`
}

// Validate 解析器核对完标准声明后再调：受众只能有一个（签给多个资源的令牌不收），sub / client_id / iat 必填
func (c *accessClaims) Validate() error {
	switch {
	case len(c.Audience) != 1:
		return fmt.Errorf("aud 须只有一个，实际 %d 个", len(c.Audience))
	case c.Subject == "":
		return errors.New("缺 sub")
	case c.ClientID == "":
		return errors.New("缺 client_id")
	case c.IssuedAt == nil:
		return errors.New("缺 iat")
	}
	return nil
}

// verifiedToken 校验通过的令牌里用得到的部分
type verifiedToken struct {
	Subject   string
	ClientID  string
	Scopes    []string
	ExpiresAt time.Time
}

// verifier 签名与声明的核对
type verifier struct {
	parser        *jwt.Parser
	keys          *keySet
	requiredScope string
}

func newVerifier(cfg Config, keys *keySet) *verifier {
	return &verifier{
		parser: jwt.NewParser(
			jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
			jwt.WithIssuer(cfg.Issuer),
			jwt.WithAudience(cfg.Resource),
			jwt.WithExpirationRequired(),
			jwt.WithIssuedAt(),
			jwt.WithLeeway(ClockSkew),
			jwt.WithTimeFunc(cfg.Now),
		),
		keys:          keys,
		requiredScope: cfg.RequiredScope,
	}
}

// verify 核对签名与声明，再看范围。
// 无效 → ErrInvalidToken；范围不够 → ErrInsufficientScope；取不到公钥 → 其他错误（暂时无法校验）
func (v *verifier) verify(ctx context.Context, raw string) (verifiedToken, error) {
	if raw == "" || len(raw) > maxTokenBytes {
		return verifiedToken{}, fmt.Errorf("%w：长度不对", ErrInvalidToken)
	}
	claims := &accessClaims{}
	_, err := v.parser.ParseWithClaims(raw, claims, func(token *jwt.Token) (any, error) {
		typ, _ := token.Header["typ"].(string)
		if !slices.ContainsFunc(accessTokenTypes, func(t string) bool { return strings.EqualFold(t, typ) }) {
			return nil, errWrongType
		}
		kid, _ := token.Header["kid"].(string)
		if kid == "" {
			return nil, errNoKeyID
		}
		return v.keys.key(ctx, kid)
	})
	switch {
	case errors.Is(err, errKeysUnavailable):
		return verifiedToken{}, err
	case err != nil:
		return verifiedToken{}, fmt.Errorf("%w：%w", ErrInvalidToken, err)
	}
	scopes := strings.Fields(claims.Scope)
	if !slices.Contains(scopes, v.requiredScope) {
		return verifiedToken{}, fmt.Errorf("%w：要 %q，令牌带的是 %q", ErrInsufficientScope, v.requiredScope, claims.Scope)
	}
	return verifiedToken{Subject: claims.Subject, ClientID: claims.ClientID, Scopes: scopes, ExpiresAt: claims.ExpiresAt.Time}, nil
}
