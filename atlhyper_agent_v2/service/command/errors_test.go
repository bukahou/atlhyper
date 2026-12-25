package command

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/command"
)

func TestResultCode(t *testing.T) {
	forbidden := apierrors.NewForbidden(schema.GroupResource{Group: "apps", Resource: "deployments"}, "web", errors.New("rbac"))
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"K8s 拒绝（没有权限）", forbidden, command.CodeForbidden},
		{"包了一层的 K8s 拒绝", fmt.Errorf("patch deployment: %w", forbidden), command.CodeForbidden},
		{"参数不合法", fmt.Errorf("decode: %w", errInvalidParams), command.CodeInvalidParams},
		{"超时", context.DeadlineExceeded, command.CodeTimeout},
		{"连不上", syscall.ECONNREFUSED, command.CodeUnavailable},
		{"没有这条链路", fmt.Errorf("%w: abc", repository.ErrTraceNotFound), command.CodeNotFound},
		{"其他", errors.New("boom"), command.CodeFailed},
	}
	for _, c := range cases {
		if got := resultCode(c.err); got != c.want {
			t.Errorf("%s：%s，应为 %s", c.name, got, c.want)
		}
	}
	if !command.IsKnownResultCode(command.CodeForbidden) {
		t.Error("forbidden 是已定义的类别")
	}
}
