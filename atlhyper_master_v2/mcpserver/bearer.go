package mcpserver

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/auth/apitoken"
	"AtlHyper/atlhyper_master_v2/auth/oauthtoken"
	"AtlHyper/common/logger"
)

// 拒绝时交给客户端的说明（原因只进日志）
const (
	messageMissingToken      = "缺少访问令牌"
	messageInvalidToken      = "访问令牌无效"
	messageInsufficientScope = "访问令牌的范围不够，需要 " + ScopeRead
	messageNoMember          = "这个身份在 AtlHyper 里没有可用的成员账号：请先用同一身份登录一次 AtlHyper 网页，账号停用时请联系管理员"
)

// caller 入口认出的调用者：服务账号（凭服务账号的访问令牌）或成员（凭授权服务器签的访问令牌）
type caller struct {
	actor   toolbase.Actor
	via     string // 审计与下发者里的「经由」
	rateKey string // 按调用者限流的键
}

// verifiedKey 校验过的令牌信息在请求上下文里的键（只在 authenticate 与交接之间用）
type verifiedKey struct{}

// authenticate 令牌校验：没带 / 无效 → 401，范围不够 / 没有成员 → 403，暂时无法校验 → 500；
// 配了 OAuth 时 401 与范围不够的 403 带 WWW-Authenticate 质询（RFC 6750 §3、RFC 9728 §5.1）。
// 校验通过后经 SDK 的中间件把令牌信息交给协议处理（它放令牌信息的上下文键不导出，只能经它交接）
func (s *Server) authenticate(next http.Handler) http.Handler {
	handOver := auth.RequireBearerToken(func(ctx context.Context, _ string, _ *http.Request) (*auth.TokenInfo, error) {
		if info, ok := ctx.Value(verifiedKey{}).(*auth.TokenInfo); ok {
			return info, nil
		}
		return nil, auth.ErrInvalidToken // 不经 authenticate 走不到这里
	}, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true, ClockSkew: oauthtoken.ClockSkew})(next)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r)
		if !ok {
			s.reject(w, http.StatusUnauthorized, "", messageMissingToken)
			return
		}
		info, err := s.verifyToken(r.Context(), token, r)
		switch {
		case err == nil:
			handOver.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), verifiedKey{}, info)))
		case errors.Is(err, apitoken.ErrInvalidToken), errors.Is(err, oauthtoken.ErrInvalidToken):
			s.reject(w, http.StatusUnauthorized, challengeInvalidToken, messageInvalidToken)
		case errors.Is(err, oauthtoken.ErrInsufficientScope):
			s.reject(w, http.StatusForbidden, challengeInsufficientScope, messageInsufficientScope)
		case errors.Is(err, oauthtoken.ErrNoMember):
			// 令牌本身没问题、换一张也一样：不带质询，免得客户端反复重新授权
			s.reject(w, http.StatusForbidden, "", messageNoMember)
		default:
			log.Error("校验访问令牌失败", "err", err)
			http.Error(w, errVerifierUnavailable.Error(), http.StatusInternalServerError)
		}
	})
}

// reject 回拒绝。配了 OAuth 时 401 与带错误码的 403 带质询；没配时与只认服务账号令牌时一样，不带
func (s *Server) reject(w http.ResponseWriter, status int, errorCode, message string) {
	if s.oauth != nil && (status == http.StatusUnauthorized || errorCode != "") {
		w.Header().Set("WWW-Authenticate", s.oauth.challenge(errorCode))
	}
	http.Error(w, message, status)
}

// bearerToken Authorization 头里的 Bearer 令牌（RFC 6750 §2.1；方案名不分大小写）
func bearerToken(r *http.Request) (string, bool) {
	fields := strings.Fields(r.Header.Get("Authorization"))
	if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") {
		return "", false
	}
	return fields[1], true
}

// verifyToken 令牌 → 调用者。服务账号令牌（固定开头）交给服务账号的校验；配了 OAuth 时其余的交给授权服务器签的令牌的校验
func (s *Server) verifyToken(ctx context.Context, token string, r *http.Request) (*auth.TokenInfo, error) {
	if s.oauth == nil || apitoken.HasPlaintextFormat(token) {
		return s.verifyServiceAccountToken(ctx, token, r)
	}
	return s.verifyMemberToken(ctx, token, r)
}

func (s *Server) verifyServiceAccountToken(ctx context.Context, token string, r *http.Request) (*auth.TokenInfo, error) {
	account, err := s.cfg.Authenticator.Authenticate(ctx, token)
	if err != nil {
		return nil, err
	}
	c := caller{
		actor:   toolbase.Actor{Kind: toolbase.ActorServiceAccount, UserID: account.UserID, Name: account.Username, Level: account.Level},
		via:     toolbase.ViaToken(account.TokenID),
		rateKey: "token:" + strconv.FormatInt(account.TokenID, 10) + ":" + strconv.FormatInt(account.UserID, 10),
	}
	return tokenInfoOf(c, account.ExpiresAt, nil, r), nil
}

func (s *Server) verifyMemberToken(ctx context.Context, token string, r *http.Request) (*auth.TokenInfo, error) {
	member, err := s.oauth.authenticator.Authenticate(ctx, token)
	if err != nil {
		if errors.Is(err, oauthtoken.ErrInvalidToken) || errors.Is(err, oauthtoken.ErrInsufficientScope) || errors.Is(err, oauthtoken.ErrNoMember) {
			log.Warn("授权服务器签的访问令牌被拒", "reason", err, logger.KeyClientAddress, remoteHost(r))
		}
		return nil, err
	}
	c := caller{
		actor:   toolbase.UserActor(member.UserID, member.Username, member.Level),
		via:     toolbase.ViaOAuthClient(member.ClientID),
		rateKey: "member:" + strconv.FormatInt(member.UserID, 10),
	}
	return tokenInfoOf(c, member.ExpiresAt, member.Scopes, r), nil
}

// tokenInfoOf 交给协议处理的令牌信息：调用者与对端地址放在附加字段里（工具处理函数拿不到 *http.Request）。
// expiresAt 零值 = 不过期（服务账号令牌可以不设期限）
func tokenInfoOf(c caller, expiresAt time.Time, scopes []string, r *http.Request) *auth.TokenInfo {
	return &auth.TokenInfo{
		UserID:     strconv.FormatInt(c.actor.UserID, 10),
		Scopes:     scopes,
		Expiration: expiresAt,
		Extra:      map[string]any{callerExtraKey: c, remoteAddrExtraKey: remoteHost(r)},
	}
}

func callerFromTokenInfo(info *auth.TokenInfo) (caller, bool) {
	if info == nil {
		return caller{}, false
	}
	c, ok := info.Extra[callerExtraKey].(caller)
	return c, ok
}
