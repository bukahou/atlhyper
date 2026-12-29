package programaccess

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bukahou/akasha/pkg/idp/mcpaccess"
	"github.com/bukahou/akasha/pkg/idp/op"

	"AtlHyper/atlhyper_master_v2/auth/apitoken"
	"AtlHyper/common/logger"
)

type sourceKey struct{}

// WithSource 这次请求从哪个地址来：取程序的说明文件按它限量，令牌被拒时写进本机日志
func WithSource(ctx context.Context, address string) context.Context {
	return context.WithValue(ctx, sourceKey{}, address)
}

func sourceFrom(ctx context.Context) string {
	source, _ := ctx.Value(sourceKey{}).(string)
	return source
}

// Protect 包在 MCP 服务外面：令牌、账号都核对过才交给 next，是谁由 CallerFrom 给；没过的由内核回答（没带令牌、令牌无效时带着
// 去哪里授权的质询）。maxBodyBytes 请求体上限。交给 next 的请求里没有令牌
func (a *ProgramAccess) Protect(next http.Handler, maxBodyBytes int64) http.Handler {
	guarded := asCall(a.kernel.Protect(next, mcpaccess.ProtectOptions{MaxBodyBytes: maxBodyBytes}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen := &statusWriter{ResponseWriter: w}
		guarded.ServeHTTP(seen, r)
		if seen.status == http.StatusUnauthorized && r.Header.Get("Authorization") != "" {
			a.logRefused(r)
		}
	})
}

// CallerFrom 这次调用是谁，等级是现在的。工具动手之前也要调它：权限与账号再看一次，不靠外面拦过
func (a *ProgramAccess) CallerFrom(ctx context.Context) (*Caller, error) {
	caller := mcpaccess.CallerFrom(ctx)
	if !caller.HasScope(ScopeRead) {
		return nil, ErrNoCaller
	}
	user, err := a.cfg.Users.GetByID(ctx, accountID(caller.UserID))
	if err != nil {
		return nil, fmt.Errorf("读账号: %w", err)
	}
	if !usable(user) {
		return nil, ErrNoCaller
	}
	return &Caller{User: user, ProgramID: caller.Program.ID}, nil
}

// 令牌被拒的原因（只写日志）
const (
	refusedServiceToken = "service_account_token" // 服务账号的令牌：吊销了、过期了、账号停用了，或没有这一枚
	refusedMalformed    = "malformed"             // 不是这里签的样子
	refusedUnknown      = "unknown"               // 样子对，库里没有（清理掉了、注销了、不是这里签的）
	refusedDisconnected = "disconnected"          // 断开了、改了口令、停用过
	refusedExpired      = "expired"               // 到期了，正常每小时一次，程序会自己续
	refusedNotTrusted   = "program_not_trusted"   // 程序不在信任的名单里了
	refusedOther        = "other"
	refusedUnclear      = "unclear" // 查原因时库出错
)

// logRefused 对方只知道「令牌无效」，原因只在这里。⛔ 不写令牌
func (a *ProgramAccess) logRefused(r *http.Request) {
	ctx := context.WithoutCancel(r.Context())
	reason, program, user := a.whyRefused(ctx, r.Header.Get("Authorization"))
	attrs := []any{"reason", reason, logger.KeyClientAddress, sourceFrom(ctx)}
	if program != "" {
		attrs = append(attrs, "client_id", program, "user_id", user)
	}
	log.InfoContext(ctx, "访问令牌被拒", attrs...)
}

func (a *ProgramAccess) whyRefused(ctx context.Context, authorization string) (reason, program, user string) {
	_, token, _ := strings.Cut(authorization, " ")
	token = strings.TrimSpace(token)
	switch {
	case apitoken.HasPlaintextFormat(token):
		return refusedServiceToken, "", ""
	case !op.IsOpaqueToken(token):
		return refusedMalformed, "", ""
	}
	issued, err := a.records.FindAccessToken(ctx, op.HashOpaque(token))
	switch {
	case err != nil:
		return refusedUnclear, "", ""
	case issued == nil:
		return refusedUnknown, "", ""
	}
	program, user = issued.Refresh.ClientID, string(issued.Refresh.UserID)
	switch {
	case !issued.ExpiresAt.After(op.EndedAt):
		return refusedDisconnected, program, user
	case !issued.ExpiresAt.After(time.Now()):
		return refusedExpired, program, user
	case !a.trusted.Covers(program):
		return refusedNotTrusted, program, user
	}
	return refusedOther, program, user
}

// statusWriter 记下状态码
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Unwrap 让 http.ResponseController 拿得到底层连接
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
