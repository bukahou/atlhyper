// Package account 本人的账号：账号密码登录、凭设定码设密码、改密码、确认是本人；与这几件事（含成员管理）出错时怎么回答
package account

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
)

var log = logger.Module("Account")

// 身份内核的错误码 → 状态码、原因代码与说明，只有这一处。
//
// ⛔ 不用内核自带的 HTTPStatus：它把「密码不对」「要先确认是本人」都给成 401，而页面把已登录接口的 401 当成登录失效，
// 会去续期甚至把人登出 —— 改密码时输错一次原密码就被踢下线。只有还没登录的那两个入口回 401

// Audience 出错的是哪一种接口
type Audience int

const (
	SigningIn Audience = iota // 还没登录：登录、凭设定码设密码
	SignedIn                  // 已登录：改密码、确认是本人、成员管理
)

type failureRule struct {
	status int
	code   handler.ViewErrorCode
	// message 给日志与不认原因代码的调用方看；页面按代码写自己的话
	message string
	// broken 不该出现（配置或数据不对）：记 ERROR
	broken bool
}

var failureRules = map[localaccount.Code]failureRule{
	localaccount.CodeInvalidCredentials:   {status: http.StatusUnauthorized, code: handler.CodeBadCredentials, message: "账号或密码不对"},
	localaccount.CodeThrottled:            {status: http.StatusTooManyRequests, code: handler.CodeRateLimited, message: "试得太多了，稍后再试"},
	localaccount.CodeAccountDisabled:      {status: http.StatusForbidden, code: handler.CodeAccountDisabled, message: "账号已停用"},
	localaccount.CodeLookupUnavailable:    {status: http.StatusServiceUnavailable, code: handler.CodeInternal, message: "暂时不可用，请稍后重试"},
	localaccount.CodeInvalidCode:          {status: http.StatusBadRequest, code: handler.CodeSetupCodeInvalid, message: "登录名或设定码不对，或码已经用过、已过期"},
	localaccount.CodeUsernameTaken:        {status: http.StatusConflict, code: handler.CodeUsernameTaken, message: "账号已被占用"},
	localaccount.CodeEmailTaken:           {status: http.StatusConflict, code: handler.CodeInvalidParams, message: "邮箱已被占用"},
	localaccount.CodePasswordRejected:     {status: http.StatusBadRequest, code: handler.CodeInvalidParams, message: "密码不合要求"},
	localaccount.CodeInvalidRequest:       {status: http.StatusBadRequest, code: handler.CodeInvalidParams, message: "请求不完整"},
	localaccount.CodeInvalidUsername:      {status: http.StatusBadRequest, code: handler.CodeInvalidParams, message: "账号不合规则"},
	localaccount.CodeInvalidEmail:         {status: http.StatusBadRequest, code: handler.CodeInvalidParams, message: "邮箱格式不对"},
	localaccount.CodeUserNotFound:         {status: http.StatusNotFound, code: handler.CodeNotFound, message: "用户不存在"},
	localaccount.CodeReauthRequired:       {status: http.StatusForbidden, code: handler.CodeReauthRequired, message: "要先确认是本人"},
	localaccount.CodeFlowExpired:          {status: http.StatusConflict, code: handler.CodeInvalidParams, message: "已过期，请重新来一次"},
	localaccount.CodeMethodNotAllowed:     {status: http.StatusConflict, code: handler.CodeInvalidParams, message: "这个账号不能这样做"},
	localaccount.CodeAdmissionDenied:      {status: http.StatusForbidden, code: handler.CodeInvalidParams, message: "不开放注册", broken: true},
	localaccount.CodeChallengeFailed:      {status: http.StatusBadRequest, code: handler.CodeInvalidParams, message: "人机验证没有通过", broken: true},
	localaccount.CodeActionRequired:       {status: http.StatusInternalServerError, code: handler.CodeInternal, message: "登录没有完成", broken: true},
	localaccount.CodeSecondFactorRequired: {status: http.StatusInternalServerError, code: handler.CodeInternal, message: "登录没有完成", broken: true},
	localaccount.CodeMisconfigured:        {status: http.StatusInternalServerError, code: handler.CodeInternal, message: "服务端出错", broken: true},
	localaccount.CodeDeliveryUnavailable:  {status: http.StatusInternalServerError, code: handler.CodeInternal, message: "服务端出错", broken: true},
	localaccount.CodeDeliveryFailed:       {status: http.StatusInternalServerError, code: handler.CodeInternal, message: "服务端出错", broken: true},
}

// LoginFailure 登录、设密码、再交一次密码没成：参数随响应下发，页面照着说
type LoginFailure struct {
	Error string                `json:"error"`
	Code  handler.ViewErrorCode `json:"code"`
	// LockThreshold 连续错几次起暂时锁住、MaxLockMinutes 最长锁多久（密码不对时给）
	LockThreshold  int `json:"lockThreshold,omitempty"`
	MaxLockMinutes int `json:"maxLockMinutes,omitempty"`
	// RetryAfterSeconds 还要等几秒（锁住、太忙时给，同 Retry-After 头）
	RetryAfterSeconds int `json:"retryAfterSeconds,omitempty"`
}

// ReauthFailure 要先确认是本人：怎么确认
type ReauthFailure struct {
	Error  string                `json:"error"`
	Code   handler.ViewErrorCode `json:"code"`
	Method model.ReauthMethod    `json:"method"`
	// Provider 去哪一个上游再登录一次（method = external 时）
	Provider string `json:"provider,omitempty"`
}

// ProtectedFailure 不许对这个成员这样做，为什么
type ProtectedFailure struct {
	Error  string                 `json:"error"`
	Code   handler.ViewErrorCode  `json:"code"`
	Reason model.MemberProtection `json:"reason"`
}

// PreapprovalFailure 没有加进预先批准的名单，为什么
type PreapprovalFailure struct {
	Error  string                   `json:"error"`
	Code   handler.ViewErrorCode    `json:"code"`
	Reason model.PreapprovalRefusal `json:"reason"`
	// Name 库里用这个邮箱的那个人（reason = member、rejected 时）
	Name string `json:"name,omitempty"`
}

// shortestRetryAfter 内核没说还要等多久的那一种（同时算密码的人太多，排队超时），让页面等这么久
const shortestRetryAfter = 5 * time.Second

// WriteFailure 本地账号与成员管理的错误 → 响应。rules 只在密码不对时用（告诉人连续错几次会锁）
func WriteFailure(ctx context.Context, w http.ResponseWriter, err error, audience Audience, rules Rules) {
	var (
		reauth    *model.ReauthRequired
		protected *model.MemberProtected
		kept      *model.SetupCodesKept
		programs  *model.ProgramsKept
		sessions  *model.SessionsKept
		listing   *model.PreapprovalRefused
		input     *model.InputProblem
	)
	protect := func(reason model.MemberProtection) {
		middleware.RecordAuditReason(ctx, string(handler.CodeMemberProtected))
		handler.WriteJSON(w, http.StatusConflict, ProtectedFailure{Error: "不能对这个成员这样做", Code: handler.CodeMemberProtected, Reason: reason})
	}
	fail := func(status int, code handler.ViewErrorCode, message string) {
		middleware.RecordAuditReason(ctx, string(code))
		handler.WriteViewError(w, status, code, message)
	}
	switch {
	case errors.As(err, &reauth):
		middleware.RecordAuditReason(ctx, string(handler.CodeReauthRequired))
		handler.WriteJSON(w, http.StatusForbidden, ReauthFailure{Error: reauth.Error(), Code: handler.CodeReauthRequired, Method: reauth.Method, Provider: reauth.Provider})
	case errors.As(err, &protected):
		protect(protected.Reason)
	case errors.Is(err, database.ErrNotAMember):
		protect(model.ProtectedApplicant)
	case errors.Is(err, database.ErrApplicantChanged):
		fail(http.StatusConflict, handler.CodeApplicantChanged, "这份申请刚被处理过，请刷新")
	case errors.As(err, &listing):
		middleware.RecordAuditReason(ctx, string(handler.CodePreapprovalRefused))
		handler.WriteJSON(w, http.StatusConflict, PreapprovalFailure{Error: listing.Error(), Code: handler.CodePreapprovalRefused, Reason: listing.Reason, Name: listing.Name})
	case errors.As(err, &input):
		handler.WriteInputProblem(w, http.StatusBadRequest, input)
	case errors.As(err, &kept):
		log.ErrorContext(ctx, "没用掉的设定码没作废成", "err", kept.Err)
		fail(http.StatusServiceUnavailable, handler.CodeSetupCodesKept, "他手里没用掉的设定码没作废成，请再做一次")
	case errors.As(err, &sessions):
		log.ErrorContext(ctx, "网页登录没退出成", "err", sessions.Err)
		fail(http.StatusServiceUnavailable, handler.CodeSessionsKept, "以前的登录没有退出成，可能还能用，请再做一次")
	case errors.As(err, &programs):
		log.ErrorContext(ctx, "外部程序没断干净", "err", programs.Err)
		fail(http.StatusServiceUnavailable, handler.CodeProgramsKept, "连着的外部程序可能没断干净，请再做一次")
	case errors.Is(err, database.ErrLastActiveAdmin):
		fail(http.StatusConflict, handler.CodeLastAdmin, "另外没有进得来的管理员了，不能删除、停用或降级")
	case errors.Is(err, database.ErrUserNotFound):
		fail(http.StatusNotFound, handler.CodeNotFound, "用户不存在")
	case errors.Is(err, database.ErrEmailNotPreapproved):
		fail(http.StatusNotFound, handler.CodeNotFound, "名单里已经没有这个邮箱了")
	case errors.Is(err, session.ErrSessionEnded): // 这条登录真的不算数了（做到一半时在别处退出、改了密码）
		fail(http.StatusUnauthorized, handler.CodeSessionExpired, "登录已失效，请重新登录")
	default:
		writeKernelFailure(ctx, w, err, audience, rules)
	}
}

func writeKernelFailure(ctx context.Context, w http.ResponseWriter, err error, audience Audience, rules Rules) {
	var kernel *localaccount.Error
	rule, known := failureRules[localaccount.CodeOf(err)]
	if !errors.As(err, &kernel) || !known {
		log.ErrorContext(ctx, "账号的操作失败", "err", err)
		handler.WriteViewError(w, http.StatusInternalServerError, handler.CodeInternal, "服务端出错，请稍后重试")
		return
	}
	if rule.broken {
		log.ErrorContext(ctx, "账号流程走到了不该出现的结果", "code", string(kernel.Code), "err", err)
	} else if rule.status >= http.StatusInternalServerError {
		log.ErrorContext(ctx, "账号的操作失败", "code", string(kernel.Code), "err", err)
	}
	if audience == SignedIn && rule.status == http.StatusUnauthorized {
		rule.status = http.StatusForbidden
	}
	middleware.RecordAuditReason(ctx, string(rule.code))
	switch kernel.Code {
	case localaccount.CodeThrottled:
		middleware.RecordAuditReason(ctx, string(writeThrottled(w, kernel)))
	case localaccount.CodeInvalidCredentials:
		handler.WriteJSON(w, rule.status, LoginFailure{Error: rule.message, Code: rule.code,
			LockThreshold: rules.LockThreshold, MaxLockMinutes: minutes(rules.MaxLockout)})
	case localaccount.CodePasswordRejected:
		writeRejectedPassword(w, kernel.Problems, rule.message)
	case localaccount.CodeInvalidUsername:
		handler.WriteFieldProblem(w, "username", "format", nil, rule.message)
	case localaccount.CodeInvalidEmail:
		handler.WriteFieldProblem(w, "email", "format", nil, rule.message)
	default:
		handler.WriteViewError(w, rule.status, rule.code, rule.message)
	}
}

// writeThrottled 429：锁住的是账号还是来的那个地址；都不是就是同时算密码的人太多。返回写出去的原因代码
func writeThrottled(w http.ResponseWriter, kernel *localaccount.Error) handler.ViewErrorCode {
	body := LoginFailure{Error: "现在太忙，请稍后再试", Code: handler.CodeRateLimited}
	switch kernel.Dimension {
	case localaccount.DimensionAccount:
		body.Error, body.Code = "账号暂时锁住了", handler.CodeAccountLocked
	case localaccount.DimensionSource:
		body.Error, body.Code = "从这个地址来的失败太多，暂时锁住了", handler.CodeSourceLocked
	}
	wait := kernel.RetryAfter
	if wait <= 0 {
		wait = shortestRetryAfter
	}
	body.RetryAfterSeconds = int(math.Ceil(wait.Seconds()))
	w.Header().Set("Retry-After", strconv.Itoa(body.RetryAfterSeconds))
	handler.WriteJSON(w, http.StatusTooManyRequests, body)
	return body.Code
}

// writeRejectedPassword 新密码不合要求：交第一个原因（内核按人先该改的排），页面照原因代码与参数说
func writeRejectedPassword(w http.ResponseWriter, problems []localaccount.PasswordProblem, message string) {
	if len(problems) == 0 {
		handler.WriteFieldError(w, "password", message)
		return
	}
	params := map[string]any{}
	for name, value := range problems[0].Params {
		params[name] = value
	}
	handler.WriteFieldProblem(w, "password", problems[0].Problem, params, message)
}

func minutes(d time.Duration) int { return int(math.Ceil(d.Minutes())) }
