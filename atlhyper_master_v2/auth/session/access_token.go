package session

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// accessClaims 访问令牌只带身份与会话；角色与账号状态每次请求从库里读，⛔ 不放进令牌
type accessClaims struct {
	UserID    int64  `json:"uid"`
	SessionID string `json:"sid"`
	jwt.RegisteredClaims
}

// signAccess 签一张访问令牌
func (m *Manager) signAccess(userID int64, sessionID string, issuedAt, expiresAt time.Time) (string, error) {
	claims := accessClaims{UserID: userID, SessionID: sessionID, RegisteredClaims: jwt.RegisteredClaims{
		IssuedAt:  jwt.NewNumericDate(issuedAt),
		ExpiresAt: jwt.NewNumericDate(expiresAt),
	}}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(m.cfg.Secret))
}

// parseAccess 验签并取出声明：只认 HS256、必须带到期时间；没有会话编号的（上线前签发的旧令牌）不认
func (m *Manager) parseAccess(raw string) (*accessClaims, error) {
	claims := &accessClaims{}
	parser := jwt.NewParser(jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired(), jwt.WithTimeFunc(m.now))
	token, err := parser.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) { return []byte(m.cfg.Secret), nil })
	if err != nil || !token.Valid || claims.SessionID == "" || claims.UserID <= 0 {
		return nil, ErrInvalidToken
	}
	return claims, nil
}
