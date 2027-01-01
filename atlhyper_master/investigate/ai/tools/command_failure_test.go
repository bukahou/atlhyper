package tools

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/model_v3/command"
)

// Agent 执行失败按结果的类型码归类（⛔ 不比对错误文字）：查不到对象、参数不合规是退回给模型的一步，超时按超时，
// 其余（没权限、连不上、内部错误、旧 Agent 不带类型码）是工具真的出错
func TestRunCommandClassifiesAgentFailure(t *testing.T) {
	cases := []struct {
		code                     string
		notFound, invalid, timed bool
	}{
		{command.CodeNotFound, true, false, false},
		{command.CodeInvalidParams, false, true, false},
		{command.CodeTimeout, false, false, true},
		{command.CodeForbidden, false, false, false},
		{command.CodeUnavailable, false, false, false},
		{command.CodeRejected, false, false, false},
		{command.CodeFailed, false, false, false},
		{"", false, false, false},              // 旧 Agent 不带类型码：认不出
		{"something_new", false, false, false}, // 认不出的类型码
	}
	for _, c := range cases {
		// 错误文字故意写成另一类的样子：分类只看类型码
		runner := &recordingRunner{result: &command.Result{Success: false, Code: c.code, Error: "not found timeout invalid"}}
		_, err := call(clusterRegistry(runner), allowAll, `{"action":"get","kind":"Pod","namespace":"shop","name":"gone"}`)
		if err == nil {
			t.Fatalf("%q：应失败", c.code)
		}
		if got := errors.Is(err, toolkit.ErrNotFound); got != c.notFound {
			t.Errorf("%q：ErrNotFound=%v", c.code, got)
		}
		if got := errors.Is(err, toolkit.ErrInvalidParams); got != c.invalid {
			t.Errorf("%q：ErrInvalidParams=%v", c.code, got)
		}
		if got := errors.Is(err, context.DeadlineExceeded); got != c.timed {
			t.Errorf("%q：超时=%v", c.code, got)
		}
	}
}
