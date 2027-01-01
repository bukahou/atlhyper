package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

func write(err error, audience Audience) (int, map[string]any, http.Header) {
	rec := httptest.NewRecorder()
	WriteFailure(context.Background(), rec, err, audience, Rules{LockThreshold: 10, MaxLockout: 55 * time.Minute})
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body, rec.Header()
}

// 内核的每一个错误码都有状态码、原因代码与说明；已登录的接口⛔ 一律不回 401（页面会当成登录失效，把人登出）
func TestWriteFailure_CoversEveryKernelCode(t *testing.T) {
	for _, code := range localaccount.AllCodes() {
		if _, ok := failureRules[code]; !ok {
			t.Errorf("%s 没有对应的回答", code)
			continue
		}
		wrapped := fmt.Errorf("外面包了一层: %w", localaccount.NewError(code, "db: secret detail"))
		for _, audience := range []Audience{SigningIn, SignedIn} {
			status, body, _ := write(wrapped, audience)
			if status < 400 || body["code"] == nil || body["error"] == "" {
				t.Errorf("%s：%d %v", code, status, body)
			}
			if message, _ := body["error"].(string); message == "db: secret detail" {
				t.Errorf("%s 把内部的说明交了出去", code)
			}
			if audience == SignedIn && status == http.StatusUnauthorized {
				t.Errorf("%s：已登录的接口回了 401", code)
			}
		}
	}
	if len(failureRules) != len(localaccount.AllCodes()) {
		t.Errorf("有 %d 条规则，内核有 %d 个码", len(failureRules), len(localaccount.AllCodes()))
	}
}

func TestWriteFailure_Shapes(t *testing.T) {
	// 密码不对：告诉人连续错几次会锁、最长多久
	status, body, _ := write(localaccount.NewError(localaccount.CodeInvalidCredentials, ""), SigningIn)
	if status != 401 || body["code"] != "bad_credentials" || body["lockThreshold"] != 10.0 || body["maxLockMinutes"] != 55.0 {
		t.Errorf("%d %v", status, body)
	}
	// 锁住的是账号、是来的地址、还是只是太忙
	for dimension, code := range map[localaccount.Dimension]string{localaccount.DimensionAccount: "account_locked", localaccount.DimensionSource: "source_locked", "": "rate_limited"} {
		wait := 7 * time.Minute
		if dimension == "" {
			wait = 0 // 内核没说还要等多久
		}
		status, body, header := write(&localaccount.Error{Code: localaccount.CodeThrottled, Dimension: dimension, RetryAfter: wait}, SigningIn)
		if status != 429 || body["code"] != code || body["retryAfterSeconds"].(float64) < 1 || header.Get("Retry-After") == "" {
			t.Errorf("%q：%d %v", dimension, status, body)
		}
	}
	// 新密码不合要求：标在 password 那一格，带原因与参数
	for _, problem := range localaccount.AllProblems() {
		status, body, _ := write(&localaccount.Error{Code: localaccount.CodePasswordRejected,
			Problems: []localaccount.PasswordProblem{{Field: "password", Problem: problem, Params: map[string]int{"min": 12}}}}, SignedIn)
		if status != 400 || body["field"] != "password" || body["problem"] != problem || body["params"].(map[string]any)["min"] != 12.0 {
			t.Errorf("%s：%d %v", problem, status, body)
		}
	}
	for name, c := range map[string]struct {
		err    error
		status int
		code   handler.ViewErrorCode
	}{
		"要先确认是本人": {&model.ReauthRequired{Method: model.ReauthPassword}, 403, handler.CodeReauthRequired},
		"不许对他这样做": {&model.MemberProtected{Reason: model.ProtectedAdmin}, 409, handler.CodeMemberProtected},
		"设定码没作废成": {&model.SetupCodesKept{Err: errors.New("x")}, 503, handler.CodeSetupCodesKept},
		"最后一个管理员": {fmt.Errorf("删除: %w", database.ErrLastActiveAdmin), 409, handler.CodeLastAdmin},
		"没有这个用户":  {database.ErrUserNotFound, 404, handler.CodeNotFound},
		"不认识的错误":  {errors.New("db: secret detail"), 500, handler.CodeInternal},
	} {
		if status, body, _ := write(c.err, SignedIn); status != c.status || body["code"] != string(c.code) {
			t.Errorf("%s：%d %v", name, status, body)
		}
	}
}
