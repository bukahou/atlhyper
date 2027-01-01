package ai

import (
	"errors"
	"slices"
	"testing"
)

// 每个错误码给模型都有自己的说法（不落到兜底的「调用模型失败」，上游出错那个除外）；ErrorCode 只给清单里的码
func TestErrorCodes_EachHasSummaryAndIsListed(t *testing.T) {
	fallback := errorSummary("")
	for _, code := range ErrorCodes {
		if code != CodeUpstream && ErrorSummary(code) == fallback {
			t.Errorf("%s 没有自己的说法", code)
		}
	}
	for _, err := range []error{ErrRoleNotAssigned, ErrBudgetExhausted, ErrNoReport, &ReportRejectedError{}, ErrCooldown, ErrBackgroundBusy,
		ErrOutputTruncated, ErrContentFiltered, ErrInputBudget, errors.New("其他")} {
		if code := ErrorCode(err); !slices.Contains(ErrorCodes, code) {
			t.Errorf("%v → %q 不在清单里", err, code)
		}
	}
}

// 以前存下的失败原因（时间线里的错误码）给模型的说法照旧（阳性对照：这一批只加码、不改旧码的说法）
func TestErrorSummary_OldCodesUnchanged(t *testing.T) {
	for code, want := range map[string]string{
		CodeNoReport: "模型没有交报告", CodeReportRejected: "交的报告都被退回", CodeTimeout: "请求超时",
		CodeRefused: "模型拒绝回答这个请求", CodeBudgetExhausted: "AI 角色预算已用尽", CodeUpstream: "调用模型失败",
	} {
		if got := ErrorSummary(code); got != want {
			t.Errorf("%s：%q，原来是 %q", code, got, want)
		}
	}
}
